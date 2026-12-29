package live

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockClient(t *testing.T, fn func(*http.Request) string) *Client {
	t.Helper()
	c := New()
	c.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(fn(r))), Request: r}, nil
	})
	return c
}

func TestWorldwideSearchFilterLookupAndValidation(t *testing.T) {
	calls := 0
	location := `{"id":3369157,"name":"Cape Town","country":"South Africa","country_code":"ZA","latitude":-33.92584,"longitude":18.42322,"admin1":"Western Cape","timezone":"Africa/Johannesburg","population":433688}`
	c := mockClient(t, func(r *http.Request) string {
		calls++
		if r.URL.Path == "/v1/get" {
			if r.URL.Query().Get("id") != "3369157" {
				t.Fatal("wrong lookup id")
			}
			return location
		}
		if r.URL.Query().Get("countryCode") != "ZA" || r.URL.Query().Get("count") != "25" || r.URL.Query().Get("name") != "Cape" {
			t.Fatal("geocoder did not receive world search filters", r.URL)
		}
		return `{"results":[` + location + `,{"id":1,"name":"Cape","country_code":"US","latitude":1,"longitude":1}]}`
	})
	ctx := context.Background()
	locations, err := c.SearchFiltered(ctx, "Cape", " za ", 25)
	if err != nil || len(locations) != 1 || locations[0].CountryCode != "ZA" || locations[0].Timezone != "Africa/Johannesburg" {
		t.Fatalf("world search failed: %+v, %v", locations, err)
	}
	got, err := c.Lookup(ctx, locations[0].ID)
	if err != nil || got.ID != locations[0].ID || got.Population == 0 {
		t.Fatalf("lookup failed: %+v, %v", got, err)
	}
	before := calls
	for _, pair := range []struct {
		country string
		count   int
	}{{"ZZ", 25}, {"ET", 101}, {"ET", 0}} {
		if _, err := c.SearchFiltered(ctx, "Somewhere", pair.country, pair.count); err == nil {
			t.Fatal("invalid search accepted")
		}
	}
	if _, err := c.Lookup(ctx, 0); err == nil {
		t.Fatal("nonpositive location accepted")
	}
	if calls != before {
		t.Fatal("invalid requests reached provider")
	}
}

func TestForecastEnrichmentAndActualCacheTimestamp(t *testing.T) {
	calls := 0
	c := mockClient(t, func(r *http.Request) string {
		calls++
		v := r.URL.Query()
		if !strings.Contains(v.Get("current"), "relative_humidity_2m") || !strings.Contains(v.Get("daily"), "temperature_2m_min") || v.Get("timezone") != "GMT" {
			t.Fatal("current/daily weather or UTC not requested")
		}
		return `{"hourly":{"time":["2026-12-04T00:00"],"temperature_2m":[17]},"current":{"temperature_2m":17},"daily":{"time":["2026-12-04"],"temperature_2m_max":[23]}}`
	})
	one, err := c.Forecast(context.Background(), 9.6009, 41.8501)
	if err != nil {
		t.Fatal(err)
	}
	two, err := c.Forecast(context.Background(), 9.6009, 41.8501)
	if err != nil {
		t.Fatal(err)
	}
	fetched, ok := one["fetched_at"].(time.Time)
	if !ok || fetched.IsZero() || two["fetched_at"] != fetched || calls != 1 {
		t.Fatal("cache reads must retain original actual fetch timestamp")
	}
	if one["requested_latitude"] != 9.6009 || one["kind"] != "live" || one["current"] == nil || one["daily"] == nil {
		t.Fatal("forecast contract lost enrichment")
	}
	if !one["cache_expires_at"].(time.Time).Equal(fetched.Add(15 * time.Minute)) {
		t.Fatal("unexpected cache expiry")
	}
}

func TestHistoryPastOnlyNullHandlingOriginAndLimits(t *testing.T) {
	anchor := time.Now().UTC().Truncate(time.Hour)
	times := []string{}
	temps, humidity, wind, rain := []any{}, []any{}, []any{}, []any{}
	for i := -95; i <= 6; i++ {
		times = append(times, anchor.Add(time.Duration(i)*time.Hour).Format("2006-01-02T15:04"))
		temps = append(temps, 19.0)
		humidity = append(humidity, 40.0)
		wind = append(wind, 5.0)
		rain = append(rain, 0.0)
	}
	// A missing value is not interpreted as 0 °C; this creates a visible gap.
	temps[85] = nil
	encoded, _ := json.Marshal(map[string]any{"hourly": map[string]any{"time": times, "temperature_2m": temps, "relative_humidity_2m": humidity, "wind_speed_10m": wind, "precipitation": rain}})
	c := mockClient(t, func(r *http.Request) string {
		q := r.URL.Query()
		if q.Get("past_days") != "3" || q.Get("forecast_days") != "1" || q.Get("precipitation_unit") != "mm" {
			t.Fatal("wrong history request", q)
		}
		return string(encoded)
	})
	loc := Location{ID: 223817, Name: "Djibouti", Country: "arbitrary caller label", CountryCode: "DJ", Latitude: 11.58901, Longitude: 43.14503}
	rows, err := c.History(context.Background(), loc)
	if err != nil || len(rows) != 72 {
		t.Fatalf("history failed: %d rows, %v", len(rows), err)
	}
	for _, row := range rows {
		if row.CityID != "geo-223817" || row.Country != "Djibouti" || row.CountryCode != "DJ" || row.Continent != "Africa" || row.SourceID != "africa" || row.IsSynthetic {
			t.Fatal("history origin/routing metadata incorrect", row)
		}
		if !row.ObservedAt.Before(anchor) || row.ObservedAt.Equal(anchor.Add(-10*time.Hour)) {
			t.Fatal("future/current or null record was saved", row.ObservedAt)
		}
		if !strings.Contains(row.Provenance, "model history") || !strings.Contains(row.Provenance, "not station measurements") {
			t.Fatal("model provenance lost")
		}
	}
	if rows[0].ObservedAt.After(rows[len(rows)-1].ObservedAt) {
		t.Fatal("history not chronologically sorted")
	}
}

func TestHistoryMalformedProviderResponses(t *testing.T) {
	loc := Location{ID: 1, Name: "Test", CountryCode: "ET", Latitude: 9, Longitude: 41}
	stamp := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour).Format("2006-01-02T15:04")
	for _, body := range []string{
		`{"hourly":{"time":["bad"],"temperature_2m":[1],"relative_humidity_2m":[1],"wind_speed_10m":[1],"precipitation":[0]}}`,
		`{"hourly":{"time":["2026-01-01T00:00"],"temperature_2m":[],"relative_humidity_2m":[1],"wind_speed_10m":[1],"precipitation":[0]}}`,
		fmt.Sprintf(`{"hourly":{"time":[%q],"temperature_2m":[null],"relative_humidity_2m":[1],"wind_speed_10m":[1],"precipitation":[0]}}`, stamp),
	} {
		c := mockClient(t, func(*http.Request) string { return body })
		if _, err := c.History(context.Background(), loc); err == nil {
			t.Fatal("invalid/null-only provider history accepted")
		}
	}
	if _, err := decodeLocation([]byte(`{"id":1,"name":"No coordinates"}`)); err == nil {
		t.Fatal("missing coordinates treated as0,0")
	}
}
