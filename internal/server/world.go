package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"globalweather/internal/geography"
	"globalweather/internal/live"
	"globalweather/internal/model"
	"globalweather/internal/source"
)

type WeatherProvider interface {
	SearchFiltered(context.Context, string, string, int) ([]live.Location, error)
	Forecast(context.Context, float64, float64) (map[string]any, error)
	Lookup(context.Context, int64) (live.Location, error)
	History(context.Context, live.Location) ([]model.Observation, error)
}

func validCountry(code string) bool { _, ok := geography.Lookup(code); return ok }

func (s *Server) countries(w http.ResponseWriter, r *http.Request) {
	countries := geography.Countries()
	writeJSON(w, 200, map[string]any{"countries": countries, "count": len(countries), "iso_assigned_count": geography.ISOAssignedCount, "snapshot_date": geography.SnapshotDate, "coverage_note": "Worldwide country/territory selector: assigned ISO codes plus a documented GeoNames provider extension. Weather is retrieved on demand by city name or coordinates, not downloaded for every city at startup."})
}

func sameOriginJSON(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeError(w, 403, "cross-site changes are not permitted")
		return false
	}
	if raw := r.Header.Get("Origin"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Host != r.Host {
			writeError(w, 403, "request origin must match this dashboard")
			return false
		}
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeError(w, 415, "Content-Type must be application/json")
		return false
	}
	return true
}

// saveWorldHistory validates the selected geocoding identity on the server,
// downloads recent provider model history, then commits it to one regional
// source. Coordinates are never taken from an unverified browser save payload.
func (s *Server) saveWorldHistory(w http.ResponseWriter, r *http.Request) {
	if !s.Config.AdminEnabled || s.Config.AdminToken == "" {
		writeError(w, 403, "saving weather history is disabled in this configuration")
		return
	}
	if !sameOriginJSON(w, r) {
		return
	}
	var input struct {
		LocationID int64 `json:"location_id"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || input.LocationID <= 0 {
		writeError(w, 400, "send one positive location_id from city search")
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeError(w, 400, "body must contain exactly one JSON object")
		return
	}
	select {
	case s.saves <- struct{}{}:
		defer func() { <-s.saves }()
	default:
		writeError(w, 429, "two weather saves are already running; retry shortly")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	location, err := s.Live.Lookup(ctx, input.LocationID)
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	if location.ID != input.LocationID {
		writeError(w, 502, "provider returned a different location identity")
		return
	}
	country, ok := geography.Lookup(location.CountryCode)
	if !ok {
		writeError(w, 422, "this provider location has no supported country code; coordinate weather remains available")
		return
	}
	sourceID, ok := geography.SourceForCountry(country.Code)
	if !ok {
		writeError(w, 422, "no regional source is configured for this country")
		return
	}
	var sourceURL string
	for _, configured := range s.Config.Sources {
		if configured.ID == sourceID {
			sourceURL = configured.URL
			break
		}
	}
	if sourceURL == "" {
		writeError(w, 503, "the required regional source is not configured")
		return
	}
	city := model.City{ID: "geo-" + strconv.FormatInt(location.ID, 10), Name: location.Name, Country: country.Name, CountryCode: country.Code, Continent: country.Continent, Latitude: location.Latitude, Longitude: location.Longitude}
	rows, err := s.Live.History(ctx, location)
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	if len(rows) == 0 {
		writeError(w, 502, "the provider returned no complete recent historical records")
		return
	}
	// Normalize identity to the verified geocoder result and country registry;
	// source-side validation independently verifies values, dates, and routing.
	for i := range rows {
		rows[i].CityID = city.ID
		rows[i].City = city.Name
		rows[i].Country = city.Country
		rows[i].CountryCode = city.CountryCode
		rows[i].Continent = city.Continent
		rows[i].Latitude = city.Latitude
		rows[i].Longitude = city.Longitude
		rows[i].SourceID = sourceID
		if rows[i].IsSynthetic {
			writeError(w, 502, "provider history was incorrectly marked synthetic")
			return
		}
	}
	body, err := json.Marshal(source.ExternalBatch{City: city, Rows: rows})
	if err != nil {
		writeError(w, 502, "provider history contains non-finite numeric data")
		return
	}
	receipt, err := s.commitWorldHistory(ctx, sourceURL, body)
	if err != nil {
		writeError(w, 502, err.Error())
		return
	}
	if receipt.SourceID != sourceID || receipt.City.ID != city.ID || receipt.City.CountryCode != city.CountryCode || receipt.RowsReceived != len(rows) || receipt.RowsInserted+receipt.RowsUpdated != receipt.RowsReceived {
		writeError(w, 502, "the regional save receipt did not match this city and batch; check the source before retrying")
		return
	}
	// The source preserves its canonical coordinates across minor geocoder
	// precision changes. Publish the metadata that was actually committed.
	city = receipt.City
	s.Engine.RegisterCity(sourceID, city)
	s.anchorMu.Lock()
	if receipt.LatestObservedAt.After(s.anchor) || !s.anchorKnown {
		s.anchor = receipt.LatestObservedAt
		s.anchorKnown = true
	}
	s.anchorMu.Unlock()
	writeJSON(w, 200, map[string]any{"source_id": sourceID, "city": city, "rows_saved": receipt.RowsReceived, "inserted": receipt.RowsInserted, "updated": receipt.RowsUpdated, "city_rows": receipt.CityRows, "latest_observed_at": receipt.LatestObservedAt, "note": "Saved Open-Meteo weather model history in the regional legacy database. This is external model data, not station measurements. Repeat saves update the same city/hour keys. Query this geo-ID to keep it distinct from synthetic sample cities."})
}

func (s *Server) commitWorldHistory(ctx context.Context, sourceURL string, body []byte) (source.IngestResult, error) {
	var result source.IngestResult
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sourceURL+"/ingest", bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Admin-Token", s.Config.AdminToken)
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return result, fmt.Errorf("regional database could not be reached: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil {
		return result, err
	}
	if len(data) > 65536 {
		return result, errors.New("regional ingestion response exceeded limit")
	}
	if resp.StatusCode != 200 {
		var detail struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &detail)
		if detail.Error != "" {
			return result, fmt.Errorf("regional save failed: %s", detail.Error)
		}
		return result, fmt.Errorf("regional save failed with HTTP %d", resp.StatusCode)
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("invalid regional save receipt: %w", err)
	}
	if result.RowsReceived == 0 || result.LatestObservedAt.IsZero() {
		return result, errors.New("regional source did not confirm saved records")
	}
	return result, nil
}
