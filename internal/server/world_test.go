package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"globalweather/internal/federation"
	"globalweather/internal/geography"
	"globalweather/internal/live"
	"globalweather/internal/model"
	"globalweather/internal/source"
)

type fakeWorld struct {
	lookupCalls   int
	searchCountry string
	searchCount   int
}

func (p *fakeWorld) SearchFiltered(_ context.Context, q, country string, count int) ([]live.Location, error) {
	p.searchCountry = country
	p.searchCount = count
	return []live.Location{}, nil
}
func (p *fakeWorld) Forecast(context.Context, float64, float64) (map[string]any, error) {
	return map[string]any{"kind": "live"}, nil
}
func (p *fakeWorld) Lookup(_ context.Context, id int64) (live.Location, error) {
	p.lookupCalls++
	return live.Location{ID: id, Name: "Dar es Salaam", CountryCode: "TZ", Latitude: -6.8, Longitude: 39.28}, nil
}
func (p *fakeWorld) History(_ context.Context, loc live.Location) ([]model.Observation, error) {
	country, _ := geography.Lookup(loc.CountryCode)
	end := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	rows := []model.Observation{}
	for i := 0; i < 72; i++ {
		rows = append(rows, model.Observation{CityID: fmt.Sprintf("geo-%d", loc.ID), City: loc.Name, Country: country.Name, CountryCode: country.Code, Continent: country.Continent, Latitude: loc.Latitude, Longitude: loc.Longitude, ObservedAt: end.Add(time.Duration(i-71) * time.Hour), TemperatureC: 20 + float64(i%24)/3, HumidityPct: 60, WindKmh: 12, PrecipMM: 0, Quality: 0.8, IsSynthetic: false, Provenance: "Automated synthetic test values exercising the external-provider ingestion path; not actual weather"})
	}
	return rows, nil
}

func setupWorld(t *testing.T) (*Server, *httptest.Server, Config, *fakeWorld) {
	t.Helper()
	cfg := Config{Mode: "demo", AdminEnabled: true, AdminToken: "world-test"}
	for _, id := range []string{"africa", "eurasia", "americas"} {
		src, err := source.New(source.Config{ID: id, Engine: "sqlite", DSN: filepath.Join(t.TempDir(), id+".db"), AdminToken: cfg.AdminToken, AllowFailure: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { src.Close() })
		h := httptest.NewServer(src.Handler())
		t.Cleanup(h.Close)
		cfg.Sources = append(cfg.Sources, federation.Source{ID: id, URL: h.URL, Engine: "sqlite", Name: id})
	}
	s, err := New(cfg, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeWorld{}
	s.Live = p
	h := httptest.NewServer(s.Handler())
	t.Cleanup(h.Close)
	return s, h, cfg, p
}

func postWorld(t *testing.T, h *httptest.Server, path, body, origin string, status int) map[string]any {
	t.Helper()
	req, err := http.NewRequest("POST", h.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != status {
		t.Fatalf("%s got%d want%d: %s", path, resp.StatusCode, status, data)
	}
	var out map[string]any
	if err = json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWorldwideCountryFilterAndSaveValidation(t *testing.T) {
	_, h, _, provider := setupWorld(t)
	c := fetch(t, h, "/api/countries", 200)
	if c["iso_assigned_count"] != float64(249) || len(c["countries"].([]any)) != 250 {
		t.Fatal("country selector lost worldwide coverage")
	}
	fetch(t, h, "/api/live/search?q=Dar&country=tz&count=37", 200)
	if provider.searchCountry != "TZ" || provider.searchCount != 37 {
		t.Fatal("country filter or count not sent to provider")
	}
	for _, route := range []string{"/api/live/search?q=Dar&country=ZZ", "/api/live/search?q=Dar&count=101", "/api/live/search?q=Dar&count=no"} {
		fetch(t, h, route, 400)
	}
	for _, body := range []string{`{}`, `{"location_id":-1}`, `{"location_id":123,"latitude":12}`, `{"location_id":123} {}`} {
		postWorld(t, h, "/api/world/save", body, "", 400)
	}
	postWorld(t, h, "/api/world/save", `{"location_id":123}`, "https://unrelated.example", 403)
	if provider.lookupCalls != 0 {
		t.Fatal("invalid save reached provider")
	}
}

func TestWorldwideSavedCityQueriesForecastAndRestart(t *testing.T) {
	_, h, cfg, _ := setupWorld(t)
	// Prime responses to prove successful ingestion clears old source caches.
	fetch(t, h, "/api/query?hours=72", 200)
	r := postWorld(t, h, "/api/world/save", `{"location_id":999001}`, "", 200)
	if r["source_id"] != "africa" || r["inserted"] != float64(72) || r["updated"] != float64(0) {
		t.Fatalf("incorrect save receipt: %+v", r)
	}
	end := r["latest_observed_at"].(string)
	q := fetch(t, h, "/api/query?country=TZ&city=geo-999001&hours=72&until="+end, 200)
	if len(q["rows"].([]any)) != 72 || q["stats"].(map[string]any)["sources_queried"] != float64(1) {
		t.Fatal("new country/city was pruned or not routed to its owning source")
	}
	for _, raw := range q["rows"].([]any) {
		row := raw.(map[string]any)
		if row["is_synthetic"] != false || row["source_id"] != "africa" {
			t.Fatal("saved provider data lost origin")
		}
	}
	n := fetch(t, h, "/api/query?country=TZ&city=geo-999001&hours=72&until="+end+"&strategy=naive", 200)
	a, _ := json.Marshal(q["rows"])
	b, _ := json.Marshal(n["rows"])
	if string(a) != string(b) {
		t.Fatal("new worldwide location broke strategy equivalence")
	}
	meta := fetch(t, h, "/api/meta", 200)
	if len(meta["cities"].([]any)) != 47 {
		t.Fatal("saved city missing from dynamic catalog")
	}
	f := fetch(t, h, "/api/forecast?city=geo-999001&hours=24", 200)
	if f["data_origin"] != "external" || len(f["points"].([]any)) != 24 || f["data_end"] != end {
		t.Fatal("saved city cannot use the integrated forecasting pipeline")
	}
	r = postWorld(t, h, "/api/world/save", `{"location_id":999001}`, "", 200)
	if r["inserted"] != float64(0) || r["updated"] != float64(72) || r["city_rows"] != float64(72) {
		t.Fatal("repeated save duplicated city/hour keys")
	}
	// A new coordinator learns geo-* metadata from independent source catalogs.
	restarted, err := New(cfg, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	if err != nil {
		t.Fatal(err)
	}
	h2 := httptest.NewServer(restarted.Handler())
	defer h2.Close()
	q = fetch(t, h2, "/api/query?city=geo-999001&hours=72&until="+end, 200)
	if len(q["rows"].([]any)) != 72 {
		t.Fatal("coordinator restart forgot saved worldwide city")
	}
	fetch(t, h2, "/api/forecast?city=geo-999001", 200)
	postWorld(t, h, "/api/sources/africa/failure", `{"enabled":true}`, "", 200)
	postWorld(t, h, "/api/world/save", `{"location_id":999001}`, "", 502)
	postWorld(t, h, "/api/sources/africa/failure", `{"enabled":false}`, "", 200)
}
