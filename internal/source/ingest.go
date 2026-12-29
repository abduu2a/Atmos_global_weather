package source

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"globalweather/internal/geography"
	"globalweather/internal/model"
)

// ExternalBatch registers one provider-resolved city and its canonical model
// history. geo-* identifiers deliberately cannot overwrite seeded station IDs.
type ExternalBatch struct {
	City model.City          `json:"city"`
	Rows []model.Observation `json:"rows"`
}

type IngestResult struct {
	SourceID         string     `json:"source_id"`
	City             model.City `json:"city"`
	RowsReceived     int        `json:"rows_received"`
	RowsInserted     int        `json:"rows_inserted"`
	RowsUpdated      int        `json:"rows_updated"`
	CityRows         int        `json:"city_rows"`
	TotalRows        int        `json:"total_rows"`
	LatestObservedAt time.Time  `json:"latest_observed_at"`
}

type ingestValidationError struct{ message string }

func (e ingestValidationError) Error() string { return e.message }

var errCityConflict = errors.New("existing city identity does not match this provider location")

func invalidIngest(format string, args ...any) error {
	return ingestValidationError{fmt.Sprintf(format, args...)}
}

func oneLine(s string, max int) bool {
	if strings.TrimSpace(s) == "" || !utf8.ValidString(s) || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validateExternalBatch(sourceID string, batch ExternalBatch, now time.Time) error {
	c := batch.City
	number := strings.TrimPrefix(c.ID, "geo-")
	id, err := strconv.ParseInt(number, 10, 64)
	if err != nil || id <= 0 || c.ID != "geo-"+strconv.FormatInt(id, 10) {
		return invalidIngest("city.id must be geo- followed by a positive GeoNames identifier")
	}
	if !oneLine(c.Name, 100) || c.Name != strings.TrimSpace(c.Name) {
		return invalidIngest("city.name must be a nonempty single line of at most 100 characters")
	}
	country, ok := geography.Lookup(c.CountryCode)
	if !ok || c.CountryCode != country.Code || c.Country != country.Name || c.Continent != country.Continent {
		return invalidIngest("city country code, country name and continent must match the world country catalog")
	}
	route, ok := geography.SourceForCountry(c.CountryCode)
	if !ok || route != sourceID {
		return invalidIngest("country %s is not assigned to source %s", c.CountryCode, sourceID)
	}
	if math.IsNaN(c.Latitude) || math.IsNaN(c.Longitude) || math.IsInf(c.Latitude, 0) || math.IsInf(c.Longitude, 0) || c.Latitude < -90 || c.Latitude > 90 || c.Longitude < -180 || c.Longitude > 180 {
		return invalidIngest("city coordinates must be finite and in the supported latitude/longitude range")
	}
	if len(batch.Rows) < 1 || len(batch.Rows) > 168 {
		return invalidIngest("an ingest batch needs between 1 and 168 observations for one city")
	}
	seen := map[int64]bool{}
	for i, o := range batch.Rows {
		if o.CityID != c.ID || o.City != c.Name || o.CountryCode != c.CountryCode || o.Country != c.Country || o.Continent != c.Continent || o.Latitude != c.Latitude || o.Longitude != c.Longitude {
			return invalidIngest("row %d does not match the batch city metadata", i+1)
		}
		if o.IsSynthetic || (o.SourceID != "" && o.SourceID != sourceID) || !valid(o) {
			return invalidIngest("row %d must contain valid external canonical weather values for this source", i+1)
		}
		if o.ObservedAt.Nanosecond() != 0 || o.ObservedAt.Year() < 1900 || o.ObservedAt.After(now) {
			return invalidIngest("row %d needs a whole-second historical timestamp, not a future forecast", i+1)
		}
		if !oneLine(o.Provenance, 500) {
			return invalidIngest("row %d needs one-line provider provenance of at most 500 characters", i+1)
		}
		key := o.ObservedAt.Unix()
		if seen[key] {
			return invalidIngest("row %d duplicates a timestamp in this batch", i+1)
		}
		seen[key] = true
	}
	return nil
}

// UpsertExternal saves one provider city's model history in its owning native
// legacy schema. Native units are preserved, and a refresh updates existing
// city/time records instead of creating duplicates. Other cities are untouched.
// Unlike whole-source CSV imports, this operation may add distinct geo-* cities
// to a teaching source; provenance and origin remain per observation, and the
// forecast layer rejects mixed-origin training histories.
func (s *Service) UpsertExternal(ctx context.Context, batch ExternalBatch) (IngestResult, error) {
	if err := validateExternalBatch(s.config.ID, batch, time.Now().UTC()); err != nil {
		return IngestResult{}, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if s.failure.Load() {
		return IngestResult{}, errors.New("source is unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return IngestResult{}, err
	}
	defer tx.Rollback()
	c, sc := batch.City, s.schema
	var old model.City
	lookup := "SELECT " + sc.id + "," + sc.city + "," + sc.country + "," + sc.code + "," + sc.continent + "," + sc.lat + "," + sc.lon + " FROM " + sc.locations + " WHERE " + sc.id + "=" + s.placeholder(1)
	err = tx.QueryRowContext(ctx, lookup, c.ID).Scan(&old.ID, &old.Name, &old.Country, &old.CountryCode, &old.Continent, &old.Latitude, &old.Longitude)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		statement := fmt.Sprintf("INSERT INTO %s (%s,%s,%s,%s,%s,%s,%s) VALUES (%s)", sc.locations, sc.id, sc.city, sc.country, sc.code, sc.continent, sc.lat, sc.lon, s.placeholders(7))
		if _, err := tx.ExecContext(ctx, statement, c.ID, c.Name, c.Country, c.CountryCode, c.Continent, c.Latitude, c.Longitude); err != nil {
			return IngestResult{}, err
		}
	case err != nil:
		return IngestResult{}, err
	default:
		// Small provider precision changes are allowed, but an existing GeoNames
		// ID cannot be moved to a different country or materially different place.
		if old.CountryCode != c.CountryCode || old.Continent != c.Continent || math.Abs(old.Latitude-c.Latitude) > 0.0001 || math.Abs(old.Longitude-c.Longitude) > 0.0001 {
			return IngestResult{}, errCityConflict
		}
		var synthetic int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+sc.observations+" WHERE "+sc.id+"="+s.placeholder(1)+" AND "+sc.synthetic+"<>0", c.ID).Scan(&synthetic); err != nil {
			return IngestResult{}, err
		}
		if synthetic != 0 {
			return IngestResult{}, invalidIngest("existing geo city contains synthetic records; external ingestion cannot overwrite them")
		}
		// Keep previously stored coordinates stable so historical records and
		// later refreshes retain a consistent location; display labels may evolve.
		c.Latitude, c.Longitude = old.Latitude, old.Longitude
		statement := "UPDATE " + sc.locations + " SET " + sc.city + "=" + s.placeholder(1) + "," + sc.country + "=" + s.placeholder(2) + " WHERE " + sc.id + "=" + s.placeholder(3)
		if _, err := tx.ExecContext(ctx, statement, c.Name, c.Country, c.ID); err != nil {
			return IngestResult{}, err
		}
	}
	// Count existing city/time keys before upserting, so idempotent refreshes
	// report insert/update counts consistently across SQLite, PostgreSQL and MySQL.
	keys := map[int64]bool{}
	first, last := batch.Rows[0].ObservedAt, batch.Rows[0].ObservedAt
	for _, o := range batch.Rows {
		if o.ObservedAt.Before(first) {
			first = o.ObservedAt
		}
		if o.ObservedAt.After(last) {
			last = o.ObservedAt
		}
	}
	var lower, upper any = first.UTC().Format(time.RFC3339), last.UTC().Format(time.RFC3339)
	if sc.epoch {
		lower, upper = first.Unix(), last.Unix()
	}
	statement := "SELECT " + sc.observed + " FROM " + sc.observations + " WHERE " + sc.id + "=" + s.placeholder(1) + " AND " + sc.observed + ">=" + s.placeholder(2) + " AND " + sc.observed + "<=" + s.placeholder(3)
	existing, err := tx.QueryContext(ctx, statement, c.ID, lower, upper)
	if err != nil {
		return IngestResult{}, err
	}
	for existing.Next() {
		var raw string
		if err := existing.Scan(&raw); err != nil {
			existing.Close()
			return IngestResult{}, err
		}
		stamp, err := parseTime(raw, sc.epoch)
		if err != nil {
			existing.Close()
			return IngestResult{}, err
		}
		keys[stamp.Unix()] = true
	}
	if err := existing.Err(); err != nil {
		existing.Close()
		return IngestResult{}, err
	}
	existing.Close()
	columns := []string{sc.id, sc.observed, sc.temp, sc.humidity, sc.wind, sc.rain, sc.quality, sc.synthetic, "data_provenance"}
	statement = "INSERT INTO " + sc.observations + " (" + strings.Join(columns, ",") + ") VALUES (" + s.placeholders(len(columns)) + ")"
	updates := []string{}
	for _, col := range columns[2:] {
		if s.config.Engine == "mysql" {
			updates = append(updates, col+"=VALUES("+col+")")
		} else {
			updates = append(updates, col+"=excluded."+col)
		}
	}
	if s.config.Engine == "mysql" {
		statement += " ON DUPLICATE KEY UPDATE "
	} else {
		statement += " ON CONFLICT (" + sc.id + "," + sc.observed + ") DO UPDATE SET "
	}
	statement += strings.Join(updates, ",")
	prepared, err := tx.PrepareContext(ctx, statement)
	if err != nil {
		return IngestResult{}, err
	}
	defer prepared.Close()
	result := IngestResult{SourceID: s.config.ID, City: c, RowsReceived: len(batch.Rows)}
	for _, o := range batch.Rows {
		var observed any = o.ObservedAt.UTC().Format(time.RFC3339)
		if sc.epoch {
			observed = o.ObservedAt.Unix()
		}
		temp, humidity, wind, rain := denormalize(s.config.ID, o.TemperatureC, o.HumidityPct, o.WindKmh, o.PrecipMM)
		if _, err := prepared.ExecContext(ctx, c.ID, observed, temp, humidity, wind, rain, o.Quality, 0, o.Provenance); err != nil {
			return IngestResult{}, err
		}
		if keys[o.ObservedAt.Unix()] {
			result.RowsUpdated++
		} else {
			result.RowsInserted++
		}
	}
	metadata, err := s.readMetadata(ctx, tx)
	if err != nil {
		return IngestResult{}, err
	}
	if len(metadata.cities) > 10000 {
		return IngestResult{}, invalidIngest("source catalog supports up to 10,000 saved cities; use another source/archive for more")
	}
	result.CityRows = metadata.cityCounts[c.ID]
	result.TotalRows = metadata.records
	result.LatestObservedAt = metadata.latestByCity[c.ID]
	if err := tx.Commit(); err != nil {
		return IngestResult{}, err
	}
	s.publishMetadata(metadata)
	return result, nil
}

func strictJSON(raw []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("one JSON object is required")
	}
	return nil
}

// JSON null/missing numerical values must not silently become legitimate zero
// weather measurements when decoding into Go float64 fields.
func requireNumbers(raw []byte, names ...string) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, name := range names {
		value, ok := fields[name]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return fmt.Errorf("%s must be a non-null number", name)
		}
		var n float64
		if err := json.Unmarshal(value, &n); err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return fmt.Errorf("%s must be a finite number", name)
		}
	}
	return nil
}

func decodeExternalBatch(raw []byte) (ExternalBatch, error) {
	var envelope struct {
		City json.RawMessage   `json:"city"`
		Rows []json.RawMessage `json:"rows"`
	}
	var result ExternalBatch
	if err := strictJSON(raw, &envelope); err != nil {
		return result, err
	}
	if err := requireNumbers(envelope.City, "latitude", "longitude"); err != nil {
		return result, err
	}
	if err := strictJSON(envelope.City, &result.City); err != nil {
		return result, err
	}
	if len(envelope.Rows) == 0 || len(envelope.Rows) > 168 {
		return result, errors.New("rows must contain 1..168 records")
	}
	for i, raw := range envelope.Rows {
		if err := requireNumbers(raw, "latitude", "longitude", "temperature_c", "humidity_pct", "wind_kmh", "precip_mm", "quality"); err != nil {
			return result, fmt.Errorf("row %d: %w", i+1, err)
		}
		var flags struct {
			Synthetic *bool `json:"is_synthetic"`
		}
		if err := json.Unmarshal(raw, &flags); err != nil || flags.Synthetic == nil {
			return result, fmt.Errorf("row %d: is_synthetic must be explicitly false", i+1)
		}
		var row model.Observation
		if err := strictJSON(raw, &row); err != nil {
			return result, err
		}
		result.Rows = append(result.Rows, row)
	}
	return result, nil
}

func (s *Service) ingestHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "POST required"})
		return
	}
	token := r.Header.Get("X-Admin-Token")
	if s.config.AdminToken == "" || token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.config.AdminToken)) != 1 {
		writeJSON(w, 403, map[string]string{"error": "valid source admin token required"})
		return
	}
	if s.failure.Load() {
		writeJSON(w, 503, map[string]string{"error": "source unavailable: simulated failure"})
		return
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeJSON(w, 415, map[string]string{"error": "Content-Type must be application/json"})
		return
	}
	const maxBody = 1 << 20
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeJSON(w, 413, map[string]string{"error": "ingest body must fit within 1 MiB"})
		return
	}
	batch, err := decodeExternalBatch(raw)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	result, err := s.UpsertExternal(ctx, batch)
	if err != nil {
		var validation ingestValidationError
		switch {
		case errors.As(err, &validation):
			writeJSON(w, 400, map[string]string{"error": err.Error()})
		case errors.Is(err, errCityConflict):
			writeJSON(w, 409, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, 503, map[string]string{"error": "source could not commit the weather batch; retry or inspect source health"})
		}
		return
	}
	writeJSON(w, 200, result)
}
