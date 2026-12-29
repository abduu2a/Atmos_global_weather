package source

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"globalweather/internal/geography"
	"globalweather/internal/model"
)

func exampleBatch(t *testing.T, code, id, name string, latitude, longitude float64) ExternalBatch {
	t.Helper()
	country, ok := geography.Lookup(code)
	if !ok {
		t.Fatal("missing test country", code)
	}
	c := model.City{ID: id, Name: name, Country: country.Name, CountryCode: country.Code, Continent: country.Continent, Latitude: latitude, Longitude: longitude}
	b := ExternalBatch{City: c, Rows: []model.Observation{}}
	end := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	for i := -1; i <= 0; i++ {
		b.Rows = append(b.Rows, model.Observation{CityID: c.ID, City: c.Name, Country: c.Country, CountryCode: c.CountryCode, Continent: c.Continent, Latitude: c.Latitude, Longitude: c.Longitude, ObservedAt: end.Add(time.Duration(i) * time.Hour), TemperatureC: 20, HumidityPct: 50, WindKmh: 36, PrecipMM: 2, Quality: 0.8, Provenance: "Generated values for automated external-ingest testing; not measured weather"})
	}
	return b
}

func TestWorldwideIngestAllLegacySchemasAndIdempotence(t *testing.T) {
	for _, tc := range []struct {
		source, country, id, name string
		lat, lon                  float64
	}{
		{"africa", "UG", "geo-232422", "Kampala", 0.31628, 32.58219},
		{"eurasia", "NP", "geo-1283240", "Kathmandu", 27.70169, 85.3206},
		{"americas", "JM", "geo-3489854", "Kingston", 17.99702, -76.79358},
	} {
		t.Run(tc.source, func(t *testing.T) {
			s := newTestService(t, tc.source)
			before := s.recordCount
			batch := exampleBatch(t, tc.country, tc.id, tc.name, tc.lat, tc.lon)
			result, err := s.UpsertExternal(context.Background(), batch)
			if err != nil {
				t.Fatal(err)
			}
			if result.RowsInserted != 2 || result.RowsUpdated != 0 || result.TotalRows != before+2 || result.CityRows != 2 {
				t.Fatalf("wrong first save: %+v", result)
			}
			batch.Rows[0].TemperatureC = 21
			result, err = s.UpsertExternal(context.Background(), batch)
			if err != nil {
				t.Fatal(err)
			}
			if result.RowsInserted != 0 || result.RowsUpdated != 2 || result.TotalRows != before+2 || result.CityRows != 2 {
				t.Fatalf("refresh created duplicate observations: %+v", result)
			}
			for _, query := range []model.Query{{City: tc.id}, {City: strings.ToUpper(tc.name)}, {Country: strings.ToLower(batch.City.Country)}, {Country: tc.country}} {
				got, err := s.Query(context.Background(), query, true)
				if err != nil || len(got.Rows) != 2 {
					t.Fatalf("dynamic query %+v: count=%d error=%v", query, len(got.Rows), err)
				}
				for i, row := range got.Rows {
					if row.IsSynthetic || row.Provenance != batch.Rows[i].Provenance || math.Abs(row.TemperatureC-batch.Rows[i].TemperatureC) > 1e-8 || math.Abs(row.WindKmh-36) > 1e-8 || math.Abs(row.PrecipMM-2) > 1e-8 {
						t.Fatalf("native conversion/origin changed: %+v", row)
					}
				}
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
			var health map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &health); err != nil {
				t.Fatal(err)
			}
			if health["data_kind"] != "mixed" || health["external_record_count"] != float64(2) {
				t.Fatalf("health did not refresh: %+v", health)
			}
			w = httptest.NewRecorder()
			s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/cities", nil))
			if w.Code != 200 || !strings.Contains(w.Body.String(), tc.id) {
				t.Fatal("saved city missing from dynamic catalog")
			}
			// The preexisting teaching dataset remains queryable and unchanged.
			all, err := s.Query(context.Background(), model.Query{}, false)
			if err != nil || len(all.Rows) != before-1+2 || all.Rejected != 1 {
				t.Fatal("ingest replaced unrelated source records", err)
			}
		})
	}
}

func TestIngestRetainsDynamicMetadataAcrossRestart(t *testing.T) {
	cfg := Config{ID: "africa", DSN: filepath.Join(t.TempDir(), "saved.db"), NoSeed: true}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	batch := exampleBatch(t, "UG", "geo-232422", "Kampala", .31628, 32.58219)
	if _, err := s.UpsertExternal(context.Background(), batch); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if len(s.Cities()) != 1 || s.Cities()[0].ID != batch.City.ID || s.recordCount != 2 || s.syntheticCount != 0 || !s.latestByCity[batch.City.ID].Equal(batch.Rows[1].ObservedAt) {
		t.Fatal("saved city/catalog/time did not persist")
	}
	q, err := s.Query(context.Background(), model.Query{Country: "Uganda"}, true)
	if err != nil || len(q.Rows) != 2 {
		t.Fatal("restarted source cannot query new country", err)
	}
}

func TestIngestHTTPValidationAuthAndNoPartialWrites(t *testing.T) {
	s := newTestService(t, "africa")
	batch := exampleBatch(t, "UG", "geo-232422", "Kampala", .31628, 32.58219)
	send := func(raw []byte, token, contentType string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/ingest", bytes.NewReader(raw))
		r.Header.Set("X-Admin-Token", token)
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w
	}
	encoded, _ := json.Marshal(batch)
	if got := send(encoded, "wrong", "application/json"); got.Code != 403 {
		t.Fatal("unauthorized ingest accepted")
	}
	if got := send(encoded, "unit-test-token", "text/plain"); got.Code != 415 {
		t.Fatal("wrong body type accepted")
	}
	before := s.recordCount
	for name, mutate := range map[string]func(map[string]any){
		"null temperature": func(v map[string]any) { v["rows"].([]any)[1].(map[string]any)["temperature_c"] = nil },
		"missing humidity": func(v map[string]any) { delete(v["rows"].([]any)[1].(map[string]any), "humidity_pct") },
		"missing origin":   func(v map[string]any) { delete(v["rows"].([]any)[1].(map[string]any), "is_synthetic") },
		"synthetic origin": func(v map[string]any) { v["rows"].([]any)[1].(map[string]any)["is_synthetic"] = true },
		"bad coordinates":  func(v map[string]any) { v["city"].(map[string]any)["latitude"] = 91 },
		"future timestamp": func(v map[string]any) {
			v["rows"].([]any)[1].(map[string]any)["observed_at"] = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
		},
		"fixture identifier": func(v map[string]any) { v["city"].(map[string]any)["id"] = "dire-dawa" },
		"unknown field":      func(v map[string]any) { v["force"] = true },
	} {
		t.Run(name, func(t *testing.T) {
			var value map[string]any
			_ = json.Unmarshal(encoded, &value)
			mutate(value)
			raw, _ := json.Marshal(value)
			w := send(raw, "unit-test-token", "application/json")
			if w.Code != 400 {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
			if s.recordCount != before || strings.Contains(w.Body.String(), "unit-test-token") {
				t.Fatal("invalid request changed data or exposed credentials")
			}
		})
	}
	w := send(encoded, "unit-test-token", "application/json")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	// Changing a saved location's identity cannot relocate its previous history.
	batch.City.Latitude += 1
	for i := range batch.Rows {
		batch.Rows[i].Latitude = batch.City.Latitude
	}
	raw, _ := json.Marshal(batch)
	w = send(raw, "unit-test-token", "application/json")
	if w.Code != 409 || s.recordCount != before+2 {
		t.Fatalf("saved place identity was overwritten: %d %s", w.Code, w.Body.String())
	}
}

func TestIngestStorageFailureRollsBackCityAndObservations(t *testing.T) {
	s := newTestService(t, "africa")
	before := s.recordCount
	_, err := s.db.Exec(`CREATE TRIGGER refuse_ingest BEFORE INSERT ON met_observation WHEN NEW.air_c=29 BEGIN SELECT RAISE(ABORT, 'test storage failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	b := exampleBatch(t, "UG", "geo-232422", "Kampala", .31628, 32.58219)
	b.Rows[1].TemperatureC = 29
	if _, err := s.UpsertExternal(context.Background(), b); err == nil {
		t.Fatal("expected storage error")
	}
	if s.recordCount != before {
		t.Fatal("cached counts changed on rollback")
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM station WHERE station_id=?", b.City.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed transaction left a registered city", err)
	}
	q, err := s.Query(context.Background(), model.Query{City: b.City.ID}, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range q.Rows {
		if row.CityID == b.City.ID {
			t.Fatal("failed transaction left an observation")
		}
	}
}

func TestConcurrentIngestHealthAndQueries(t *testing.T) {
	s := newTestService(t, "africa")
	b := exampleBatch(t, "UG", "geo-232422", "Kampala", .31628, 32.58219)
	var wg sync.WaitGroup
	errors := make(chan error, 32)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 3; j++ {
				if i%2 == 0 {
					if _, err := s.UpsertExternal(context.Background(), b); err != nil {
						errors <- err
					}
				} else {
					w := httptest.NewRecorder()
					s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
					if w.Code != 200 {
						errors <- fmt.Errorf("health returned %d", w.Code)
					}
					_ = s.Cities()
					if _, err := s.Query(context.Background(), model.Query{City: b.City.ID}, true); err != nil {
						errors <- err
					}
				}
			}
		}(i)
	}
	wg.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
	q, err := s.Query(context.Background(), model.Query{City: b.City.ID}, true)
	if err != nil || len(q.Rows) != 2 {
		t.Fatal("concurrent refresh lost or duplicated rows", err)
	}
}
