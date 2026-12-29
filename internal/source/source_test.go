package source

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"globalweather/internal/model"
)

func newTestService(t *testing.T, id string) *Service {
	t.Helper()
	service, err := New(Config{ID: id, Engine: "sqlite", DSN: filepath.Join(t.TempDir(), id+".db"), ReferenceTime: time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC), AllowFailure: true, AdminToken: "unit-test-token"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { service.Close() })
	return service
}

func TestUnitConversions(t *testing.T) {
	tests := []struct {
		id                                string
		temperature, humidity, wind, rain float64
	}{
		{"africa", 20, 50, 10, 2},
		{"eurasia", 293.15, 0.5, 36 / 1.852, 2},
		{"americas", 68, 50, 36 / 1.609344, 2 / 25.4},
	}
	for _, tc := range tests {
		temp, humidity, wind, rain := normalize(tc.id, tc.temperature, tc.humidity, tc.wind, tc.rain)
		for i, got := range []float64{temp, humidity, wind, rain} {
			want := []float64{20, 50, 36, 2}[i]
			if math.Abs(got-want) > 1e-9 {
				t.Errorf("%s field %d: got %v want %v", tc.id, i, got, want)
			}
		}
	}
}

func TestSQLiteLegacySchemasAndPushdown(t *testing.T) {
	for _, id := range []string{"africa", "eurasia", "americas"} {
		t.Run(id, func(t *testing.T) {
			s := newTestService(t, id)
			all, err := s.Query(context.Background(), model.Query{}, false)
			if err != nil {
				t.Fatal(err)
			}
			if all.Rejected != 1 {
				t.Fatalf("expected invalid fixture rejected; got %d", all.Rejected)
			}
			if all.Scanned != len(all.Rows)+1 {
				t.Fatal("rows-read count did not include rejected record")
			}
			q := model.Query{City: "London", Since: time.Date(2026, 1, 2, 6, 0, 0, 0, time.UTC)}
			filtered, err := s.Query(context.Background(), q, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(filtered.Rows) != 7 {
				t.Fatalf("got %d London rows; want 7", len(filtered.Rows))
			}
			if filtered.Scanned >= all.Scanned {
				t.Fatal("pushdown did not reduce transferred rows")
			}
			if !strings.Contains(filtered.SQL, "WHERE") || strings.Contains(filtered.SQL, "London") {
				t.Fatal("query is not parameterized")
			}
			for _, o := range filtered.Rows {
				if o.CityID != "london" || o.ObservedAt.Before(q.Since) || !o.IsSynthetic || o.SourceID != id {
					t.Fatalf("bad canonical observation: %+v", o)
				}
			}
		})
	}
}

func TestFilterInjectionAndCountryName(t *testing.T) {
	s := newTestService(t, "africa")
	bad, err := s.Query(context.Background(), model.Query{City: "' OR 1=1 --"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(bad.Rows) != 0 {
		t.Fatal("malicious city filter matched observations")
	}
	et, err := s.Query(context.Background(), model.Query{Country: "ethiopia"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(et.Rows) != 144 {
		t.Fatalf("Ethiopia has %d rows, want 144", len(et.Rows))
	}
}

func TestSeedPersistsAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "persistent.db")
	ref := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
	a, err := New(Config{ID: "africa", Engine: "sqlite", DSN: path, ReferenceTime: ref})
	if err != nil {
		t.Fatal(err)
	}
	count := a.recordCount
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := New(Config{ID: "africa", Engine: "sqlite", DSN: path, ReferenceTime: ref.Add(24 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if b.recordCount != count || !b.latest.Equal(ref) {
		t.Fatal("restart changed persistent fixture timestamps or count")
	}
}

func TestFailureControlAndRecovery(t *testing.T) {
	s := newTestService(t, "eurasia")
	handler := s.Handler()
	post := func(token, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/admin/failure", strings.NewReader(body))
		req.Header.Set("X-Admin-Token", token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w.Code
	}
	if got := post("wrong", `{"enabled":true}`); got != 403 {
		t.Fatalf("unauthorized control returned %d", got)
	}
	if got := post("unit-test-token", `{"enabled":true}`); got != 200 {
		t.Fatal(got)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/query", nil))
	if w.Code != 503 {
		t.Fatal("down source query succeeded")
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	var health map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health["failure_enabled"] != true {
		t.Fatal("health did not expose simulated state")
	}
	if got := post("unit-test-token", `{"enabled":false}`); got != 200 {
		t.Fatal(got)
	}
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/query?city=Tokyo", nil))
	if w.Code != 200 {
		t.Fatal("source did not recover")
	}
}

func TestHTTPRejectsBadWindow(t *testing.T) {
	s := newTestService(t, "americas")
	for _, path := range []string{"/query?mode=broken", "/query?since=yesterday", "/query?since=2026-01-02T00:00:00Z&until=2026-01-01T00:00:00Z"} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 400 {
			t.Fatalf("%s got %d", path, w.Code)
		}
	}
}
