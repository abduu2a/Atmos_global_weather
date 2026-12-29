package server

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"globalweather/internal/federation"
	"globalweather/internal/source"
)

func setup(t *testing.T) *httptest.Server {
	t.Helper()
	cfg := Config{Mode: "demo", AdminEnabled: true, AdminToken: "test-token"}
	for _, id := range []string{"africa", "eurasia", "americas"} {
		s, e := source.New(source.Config{ID: id, Engine: "sqlite", DSN: filepath.Join(t.TempDir(), id+".db"), ReferenceTime: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), AllowFailure: true, AdminToken: "test-token"})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { s.Close() })
		h := httptest.NewServer(s.Handler())
		t.Cleanup(h.Close)
		cfg.Sources = append(cfg.Sources, federation.Source{ID: id, URL: h.URL, Engine: "sqlite", Name: id})
	}
	s, e := New(cfg, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test dashboard")}})
	if e != nil {
		t.Fatal(e)
	}
	h := httptest.NewServer(s.Handler())
	t.Cleanup(h.Close)
	return h
}

func fetch(t *testing.T, h *httptest.Server, path string, status int) map[string]any {
	t.Helper()
	r, e := http.Get(h.URL + path)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Body.Close()
	b, e := io.ReadAll(r.Body)
	if e != nil {
		t.Fatal(e)
	}
	if r.StatusCode != status {
		t.Fatalf("%s got %d: %s", path, r.StatusCode, b)
	}
	var v map[string]any
	if e = json.Unmarshal(b, &v); e != nil {
		t.Fatal(e)
	}
	return v
}

func TestAPIAnchoringValidationAndForecast(t *testing.T) {
	h := setup(t)
	meta := fetch(t, h, "/api/meta", 200)
	if len(meta["cities"].([]any)) != 46 {
		t.Fatal("wrong global coverage")
	}
	if meta["dataset_end"] != "2026-01-01T12:00:00Z" {
		t.Fatal("must query stored fixture time after restart")
	}
	q := fetch(t, h, "/api/query?city=tokyo&hours=24", 200)
	if len(q["rows"].([]any)) != 24 {
		t.Fatal("query lost old stored data")
	}
	for _, route := range []string{"/api/query?hours=bad", "/api/query?strategy=drop", "/api/query?since=oops", "/api/query?since=2027-01-01T00:00:00Z", "/api/forecast?city=unknown", "/api/forecast?city=tokyo&hours=100", "/api/live/forecast?latitude=NaN&longitude=0", "/api/live/search?q=a"} {
		fetch(t, h, route, 400)
	}
	f := fetch(t, h, "/api/forecast?city=tokyo&hours=48", 200)
	if len(f["points"].([]any)) != 48 || f["kind"] != "educational" {
		t.Fatal("wrong forecast contract")
	}
	p := fetch(t, h, "/api/patterns", 200)
	regions := p["regions"].([]any)
	if len(regions) != 6 {
		t.Fatal("missing continent")
	}
	for _, raw := range regions {
		r := raw.(map[string]any)
		if r["predicted_mean_temperature_c"] == nil || r["forecast_cities"] != r["cities"] {
			t.Fatal("regional educational projection missing")
		}
	}
	b := fetch(t, h, "/api/benchmark?city=dire-dawa", 200)
	if b["same_results"] != true || b["trials"] != float64(3) {
		t.Fatal("benchmark equivalence failed")
	}
}

func TestFailureCSRFAndCSVIntegrity(t *testing.T) {
	h := setup(t)
	send := func(body, origin string) int {
		req, e := http.NewRequest("POST", h.URL+"/api/sources/africa/failure", strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		r, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		io.Copy(io.Discard, r.Body)
		return r.StatusCode
	}
	if send(`{"enabled":true}`, "https://unrelated.example") != 403 {
		t.Fatal("cross-site mutation accepted")
	}
	if send(`{}`, "") != 400 {
		t.Fatal("missing enabled accepted")
	}
	if send(`{"enabled":true} {}`, "") != 400 {
		t.Fatal("multiple JSON values accepted")
	}
	if send(`{"enabled":true}`, "") != 200 {
		t.Fatal("failure control failed")
	}
	q := fetch(t, h, "/api/query?city=dire-dawa", 200)
	if q["stats"].(map[string]any)["partial"] != true || len(q["rows"].([]any)) != 0 {
		t.Fatal("total outage must be explicit and empty")
	}
	fetch(t, h, "/api/export.csv?city=dire-dawa", 503)
	if send(`{"enabled":false}`, "") != 200 {
		t.Fatal("restore failed")
	}
	r, e := http.Get(h.URL + "/api/export.csv?city=dire-dawa")
	if e != nil {
		t.Fatal(e)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	if r.StatusCode != 200 || !strings.Contains(string(b), "is_synthetic") || !strings.Contains(string(b), "Dire Dawa") {
		t.Fatal("CSV lacks valid labeled observations")
	}
}

func TestPersistedDateRediscoveredAfterUnavailableStartup(t *testing.T) {
	ref := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	src, e := source.New(source.Config{ID: "africa", Engine: "sqlite", DSN: filepath.Join(t.TempDir(), "late.db"), ReferenceTime: ref})
	if e != nil {
		t.Fatal(e)
	}
	defer src.Close()
	var available atomic.Bool
	wrapper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !available.Load() {
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"error":"offline"}`))
			return
		}
		src.Handler().ServeHTTP(w, r)
	}))
	defer wrapper.Close()
	s, e := New(Config{Mode: "demo", Sources: []federation.Source{{ID: "africa", URL: wrapper.URL}}}, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	if e != nil {
		t.Fatal(e)
	}
	available.Store(true)
	h := httptest.NewServer(s.Handler())
	defer h.Close()
	r := fetch(t, h, "/api/query?city=dire-dawa&hours=24", 200)
	if len(r["rows"].([]any)) != 24 {
		t.Fatal("recovered archive must use its persisted date, not startup clock")
	}
	meta := fetch(t, h, "/api/meta", 200)
	if meta["dataset_end"] != ref.Format(time.RFC3339) {
		t.Fatal("dataset end did not recover")
	}
}

func TestImportedCityForecastUsesOwnArchiveDate(t *testing.T) {
	// This is explicitly generated test data exercising the external-origin path;
	// it is not packaged or represented as genuine weather observations.
	ref := time.Date(2024, 6, 3, 23, 30, 0, 0, time.UTC)
	var csvText strings.Builder
	cw := csv.NewWriter(&csvText)
	header, err := source.CSVHeader("africa")
	if err != nil {
		t.Fatal(err)
	}
	_ = cw.Write(header)
	for i := 0; i < 72; i++ {
		stamp := ref.Add(time.Duration(i-71) * time.Hour)
		_ = cw.Write([]string{"dire-dawa", stamp.Format(time.RFC3339), fmt.Sprint(20 + i%24), "50", "2", "0", "0.8"})
	}
	cw.Flush()
	path := filepath.Join(t.TempDir(), "archive.db")
	_, err = source.ImportCSV(source.Config{ID: "africa", Engine: "sqlite", DSN: path}, strings.NewReader(csvText.String()), source.ImportOptions{DataKind: "external", Provenance: "Automated external-import test fixture; not actual observations"})
	if err != nil {
		t.Fatal(err)
	}
	var cfg Config
	for _, id := range []string{"africa", "eurasia"} {
		dsn := path
		if id != "africa" {
			dsn = filepath.Join(t.TempDir(), id+".db")
		}
		src, err := source.New(source.Config{ID: id, Engine: "sqlite", DSN: dsn, ReferenceTime: ref.Add(365 * 24 * time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = src.Close() })
		h := httptest.NewServer(src.Handler())
		t.Cleanup(h.Close)
		cfg.Sources = append(cfg.Sources, federation.Source{ID: id, URL: h.URL, Engine: "sqlite"})
	}
	s, err := New(cfg, fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte("test")}})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(s.Handler())
	defer h.Close()
	f := fetch(t, h, "/api/forecast?city=dire-dawa&hours=24", 200)
	if f["data_end"] != ref.Format(time.RFC3339) || f["data_origin"] != "external" || f["is_synthetic"] != false {
		t.Fatalf("forecast must follow selected imported city's archived data: %+v", f)
	}
	until := ref.Add(-12 * time.Hour)
	f = fetch(t, h, "/api/forecast?city=dire-dawa&hours=24&until="+until.Format(time.RFC3339), 200)
	if f["data_end"] != until.Format(time.RFC3339) {
		t.Fatal("explicit archive cutoff changed accepted sub-hour timestamps")
	}
	fetch(t, h, "/api/forecast?city=dire-dawa&until=bad", 400)
}
