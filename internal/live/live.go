// Package live integrates Open-Meteo without mixing model output with demo observations.
package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"globalweather/internal/geography"
	"globalweather/internal/model"
)

type cached struct {
	body    []byte
	fetched time.Time
	expires time.Time
}
type Client struct {
	http  *http.Client
	mu    sync.Mutex
	cache map[string]cached
	slots chan struct{}
}

func New() *Client {
	return &Client{http: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(r *http.Request, v []*http.Request) error { return http.ErrUseLastResponse }}, cache: map[string]cached{}, slots: make(chan struct{}, 4)}
}

func (c *Client) getRecord(ctx context.Context, endpoint string) (cached, error) {
	c.mu.Lock()
	v, ok := c.cache[endpoint]
	c.mu.Unlock()
	if ok && time.Now().Before(v.expires) {
		return v, nil
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return cached{}, ctx.Err()
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if e != nil {
		return cached{}, e
	}
	req.Header.Set("User-Agent", "GlobalWeatherDatabase-StudentProject/3.0")
	resp, e := c.http.Do(req)
	if e != nil {
		return cached{}, fmt.Errorf("live weather service could not be reached; check internet access: %w", e)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return cached{}, fmt.Errorf("live provider returned HTTP %d; please try again later", resp.StatusCode)
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if e != nil {
		return cached{}, e
	}
	if len(b) > 2<<20 {
		return cached{}, errors.New("live response exceeded size limit")
	}
	if !json.Valid(b) {
		return cached{}, errors.New("live provider returned invalid JSON")
	}
	c.mu.Lock()
	if len(c.cache) >= 128 {
		for k := range c.cache {
			delete(c.cache, k)
			break
		}
	}
	now := time.Now().UTC()
	record := cached{body: b, fetched: now, expires: now.Add(15 * time.Minute)}
	c.cache[endpoint] = record
	c.mu.Unlock()
	return record, nil
}

func (c *Client) get(ctx context.Context, endpoint string) ([]byte, error) {
	record, err := c.getRecord(ctx, endpoint)
	return record.body, err
}

type Location struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Country     string  `json:"country"`
	CountryCode string  `json:"country_code"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	Admin1      string  `json:"admin1,omitempty"`
	Timezone    string  `json:"timezone,omitempty"`
	Population  int64   `json:"population,omitempty"`
}

func (c *Client) Search(ctx context.Context, query string) ([]Location, error) {
	return c.SearchFiltered(ctx, query, "", 10)
}

// SearchFiltered queries the provider's worldwide location index. It does not
// pretend that a capped name search is an enumeration of every city in a country.
func (c *Client) SearchFiltered(ctx context.Context, query, country string, count int) ([]Location, error) {
	query = strings.TrimSpace(query)
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) < 2 || utf8.RuneCountInString(query) > 160 {
		return nil, errors.New("enter a city name of 2 to 160 characters")
	}
	if count < 1 || count > 100 {
		return nil, errors.New("search count must be between 1 and 100")
	}
	country = strings.ToUpper(strings.TrimSpace(country))
	if country != "" {
		if _, ok := geography.Lookup(country); !ok {
			return nil, errors.New("select a supported country or territory code")
		}
	}
	values := url.Values{"name": {query}, "count": {strconv.Itoa(count)}, "language": {"en"}, "format": {"json"}}
	if country != "" {
		values.Set("countryCode", country)
	}
	u := "https://geocoding-api.open-meteo.com/v1/search?" + values.Encode()
	b, e := c.get(ctx, u)
	if e != nil {
		return nil, e
	}
	r := struct {
		Results []json.RawMessage `json:"results"`
	}{Results: []json.RawMessage{}}
	if e = json.Unmarshal(b, &r); e != nil {
		return nil, e
	}
	locations := []Location{}
	for _, raw := range r.Results {
		loc, err := decodeLocation(raw)
		if err != nil || (country != "" && loc.CountryCode != country) {
			continue
		}
		locations = append(locations, loc)
		if len(locations) == count {
			break
		}
	}
	return locations, nil
}

func decodeLocation(raw []byte) (Location, error) {
	var wire struct {
		ID          int64    `json:"id"`
		Name        string   `json:"name"`
		Country     string   `json:"country"`
		CountryCode string   `json:"country_code"`
		Latitude    *float64 `json:"latitude"`
		Longitude   *float64 `json:"longitude"`
		Admin1      string   `json:"admin1"`
		Timezone    string   `json:"timezone"`
		Population  int64    `json:"population"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return Location{}, err
	}
	if wire.ID <= 0 || strings.TrimSpace(wire.Name) == "" || wire.Latitude == nil || wire.Longitude == nil || !validCoordinates(*wire.Latitude, *wire.Longitude) {
		return Location{}, errors.New("location provider returned incomplete location metadata")
	}
	wire.CountryCode = strings.ToUpper(strings.TrimSpace(wire.CountryCode))
	if country, ok := geography.Lookup(wire.CountryCode); ok {
		// Keep names used by the routing registry consistent with stored rows.
		wire.Country = country.Name
	} else if wire.Country == "" {
		wire.Country = wire.CountryCode
	}
	return Location{ID: wire.ID, Name: wire.Name, Country: wire.Country, CountryCode: wire.CountryCode, Latitude: *wire.Latitude, Longitude: *wire.Longitude, Admin1: wire.Admin1, Timezone: wire.Timezone, Population: wire.Population}, nil
}

// Lookup resolves a provider ID again before persisting a location; the browser
// does not get to supply arbitrary country/coordinate ownership metadata.
func (c *Client) Lookup(ctx context.Context, id int64) (Location, error) {
	if id <= 0 {
		return Location{}, errors.New("location ID must be a positive integer")
	}
	u := "https://geocoding-api.open-meteo.com/v1/get?" + url.Values{"id": {strconv.FormatInt(id, 10)}}.Encode()
	b, err := c.get(ctx, u)
	if err != nil {
		return Location{}, err
	}
	loc, err := decodeLocation(b)
	if err != nil {
		return Location{}, err
	}
	if loc.ID != id {
		return Location{}, errors.New("location provider returned a different ID")
	}
	return loc, nil
}

func validCoordinates(lat, lon float64) bool {
	return !math.IsNaN(lat) && !math.IsNaN(lon) && !math.IsInf(lat, 0) && !math.IsInf(lon, 0) && lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180
}

func (c *Client) Forecast(ctx context.Context, lat, lon float64) (map[string]any, error) {
	if !validCoordinates(lat, lon) {
		return nil, errors.New("latitude must be -90..90 and longitude -180..180")
	}
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 5, 64) }
	u := "https://api.open-meteo.com/v1/forecast?" + url.Values{
		"latitude": {f(lat)}, "longitude": {f(lon)},
		"current":       {"temperature_2m,relative_humidity_2m,apparent_temperature,weather_code,precipitation,wind_speed_10m"},
		"hourly":        {"temperature_2m,precipitation_probability,wind_speed_10m,relative_humidity_2m,weather_code"},
		"daily":         {"weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,precipitation_sum,wind_speed_10m_max"},
		"forecast_days": {"7"}, "timezone": {"GMT"}, "temperature_unit": {"celsius"}, "wind_speed_unit": {"kmh"}, "precipitation_unit": {"mm"},
	}.Encode()
	record, e := c.getRecord(ctx, u)
	if e != nil {
		return nil, e
	}
	r := map[string]any{}
	if e = json.Unmarshal(record.body, &r); e != nil {
		return nil, e
	}
	if _, ok := r["hourly"]; !ok {
		return nil, errors.New("live provider returned no hourly forecast")
	}
	r["provider"] = "Open-Meteo"
	r["kind"] = "live"
	r["attribution"] = "Weather data by Open-Meteo.com; geocoding data from GeoNames via Open-Meteo."
	r["attribution_url"] = "https://open-meteo.com/"
	r["requested_latitude"] = lat
	r["requested_longitude"] = lon
	fetched, expires := record.fetched, record.expires
	if !fetched.IsZero() {
		r["fetched_at"] = fetched
		r["cache_expires_at"] = expires
	}
	r["note"] = "External weather model forecast, not direct station observations. Times are UTC. Cached for up to 15 minutes."
	return r, nil
}

// History retrieves hourly model history for a selected provider location. The
// latest 72 complete, past hourly records are returned; missing values are never
// replaced with invented weather. A subsequent local forecast can reject gaps.
func (c *Client) History(ctx context.Context, loc Location) ([]model.Observation, error) {
	if loc.ID <= 0 || strings.TrimSpace(loc.Name) == "" || !validCoordinates(loc.Latitude, loc.Longitude) {
		return nil, errors.New("select a valid provider location before saving weather")
	}
	country, ok := geography.Lookup(loc.CountryCode)
	if !ok {
		return nil, errors.New("this location's country code is not in the routing registry")
	}
	sourceID, _ := geography.SourceForCountry(country.Code)
	f := func(v float64) string { return strconv.FormatFloat(v, 'f', 5, 64) }
	u := "https://api.open-meteo.com/v1/forecast?" + url.Values{
		"latitude": {f(loc.Latitude)}, "longitude": {f(loc.Longitude)},
		"hourly":    {"temperature_2m,relative_humidity_2m,wind_speed_10m,precipitation"},
		"past_days": {"3"}, "forecast_days": {"1"}, "timezone": {"GMT"},
		"temperature_unit": {"celsius"}, "wind_speed_unit": {"kmh"}, "precipitation_unit": {"mm"},
	}.Encode()
	record, err := c.getRecord(ctx, u)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Hourly struct {
			Time          []string   `json:"time"`
			Temperature   []*float64 `json:"temperature_2m"`
			Humidity      []*float64 `json:"relative_humidity_2m"`
			Wind          []*float64 `json:"wind_speed_10m"`
			Precipitation []*float64 `json:"precipitation"`
		} `json:"hourly"`
	}
	if err := json.Unmarshal(record.body, &payload); err != nil {
		return nil, err
	}
	h := payload.Hourly
	n := len(h.Time)
	if n == 0 || len(h.Temperature) != n || len(h.Humidity) != n || len(h.Wind) != n || len(h.Precipitation) != n {
		return nil, errors.New("weather provider returned incomplete hourly history arrays")
	}
	fetched := record.fetched
	if fetched.IsZero() {
		return nil, errors.New("weather retrieval metadata is unavailable; retry the request")
	}
	// Use the actual fetch time, not a later cache read, so originally future
	// predictions cannot silently become observed history while cached.
	lastCompletedHour := fetched.UTC().Truncate(time.Hour).Add(-time.Hour)
	cityID := "geo-" + strconv.FormatInt(loc.ID, 10)
	provenance := "Open-Meteo weather model history (not station measurements); https://open-meteo.com/; fetched " + fetched.Format(time.RFC3339) + "; quality=0.8 is an import convention, not scientific confidence"
	inRange := func(p *float64, low, high float64) bool {
		return p != nil && !math.IsNaN(*p) && !math.IsInf(*p, 0) && *p >= low && *p <= high
	}
	rows := []model.Observation{}
	seen := map[time.Time]bool{}
	for i, rawTime := range h.Time {
		stamp, err := time.Parse("2006-01-02T15:04", rawTime)
		if err != nil {
			stamp, err = time.Parse(time.RFC3339, rawTime)
		}
		if err != nil {
			return nil, errors.New("weather provider returned an invalid hourly timestamp")
		}
		stamp = stamp.UTC()
		if stamp.After(lastCompletedHour) {
			continue
		}
		if stamp.Nanosecond() != 0 || stamp.Minute() != 0 || stamp.Second() != 0 || seen[stamp] {
			return nil, errors.New("weather provider returned duplicate or non-hourly history")
		}
		seen[stamp] = true
		if !inRange(h.Temperature[i], -90, 65) || !inRange(h.Humidity[i], 0, 100) || !inRange(h.Wind[i], 0, 500) || !inRange(h.Precipitation[i], 0, 500) {
			continue
		}
		rows = append(rows, model.Observation{CityID: cityID, City: loc.Name, Country: country.Name, CountryCode: country.Code, Continent: country.Continent, Latitude: loc.Latitude, Longitude: loc.Longitude, ObservedAt: stamp, TemperatureC: *h.Temperature[i], HumidityPct: *h.Humidity[i], WindKmh: *h.Wind[i], PrecipMM: *h.Precipitation[i], SourceID: sourceID, Quality: 0.8, IsSynthetic: false, Provenance: provenance})
	}
	if len(rows) == 0 {
		return nil, errors.New("weather provider returned no complete past hourly records")
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ObservedAt.Before(rows[j].ObservedAt) })
	if len(rows) > 72 {
		rows = rows[len(rows)-72:]
	}
	return rows, nil
}
