package source

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"globalweather/internal/model"
)

func csvFile(t *testing.T, id string, records ...string) string {
	t.Helper()
	header, err := CSVHeader(id)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(header, ",") + "\n" + strings.Join(records, "\n") + "\n"
}

func importOptions() ImportOptions {
	return ImportOptions{DataKind: "external", Provenance: "User-authorized test dataset, synthetic values used only for automated tests"}
}

func TestCSVImportNativeSchemasAndProvenance(t *testing.T) {
	for _, tc := range []struct {
		id, city, row string
	}{
		{"africa", "dire-dawa", "dire-dawa,2026-01-02T15:00:00+03:00,20,50,10,2,0.95"},
		{"eurasia", "tokyo", "tokyo,1767355200,293.15,0.5,19.43844492440605,2,0.95"},
		{"americas", "new-york", "new-york,2026-01-02T12:00:00Z,68,50,22.36936292054402,0.07874015748031496,0.95"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			c := Config{ID: tc.id, Engine: "sqlite", DSN: filepath.Join(t.TempDir(), "imported.db")}
			opts := importOptions()
			result, err := ImportCSV(c, strings.NewReader(csvFile(t, tc.id, tc.row)), opts)
			if err != nil {
				t.Fatal(err)
			}
			if result.RowsImported != 1 || result.TotalRows != 1 || result.RowsRemoved != 0 || result.Mode != "append" || result.DataKind != "external" {
				t.Fatalf("wrong import report: %+v", result)
			}
			// The ordinary serving constructor must preserve the imported dataset
			// without adding any sample observations or moving its timestamps.
			s, err := New(c)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			q, err := s.Query(context.Background(), model.Query{City: tc.city}, true)
			if err != nil || len(q.Rows) != 1 {
				t.Fatalf("query: rows=%d error=%v", len(q.Rows), err)
			}
			o := q.Rows[0]
			for i, value := range []float64{o.TemperatureC, o.HumidityPct, o.WindKmh, o.PrecipMM} {
				if math.Abs(value-[]float64{20, 50, 36, 2}[i]) > 1e-8 {
					t.Fatalf("conversion field %d: %v", i, value)
				}
			}
			if o.IsSynthetic || o.Provenance != opts.Provenance || !o.ObservedAt.Equal(time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)) || s.recordCount != 1 {
				t.Fatalf("origin/date/seed changed: %+v count=%d", o, s.recordCount)
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
			var health struct {
				DataKind     string               `json:"data_kind"`
				Synthetic    bool                 `json:"synthetic"`
				LatestByCity map[string]time.Time `json:"latest_by_city"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &health); err != nil {
				t.Fatal(err)
			}
			if health.DataKind != "external" || health.Synthetic || !health.LatestByCity[tc.city].Equal(o.ObservedAt) {
				t.Fatalf("incorrect source health after import: %+v", health)
			}
		})
	}
}

func TestCSVAppendConflictRollsBackEveryRow(t *testing.T) {
	c := Config{ID: "africa", DSN: filepath.Join(t.TempDir(), "db.sqlite")}
	oldRow := "dire-dawa,2026-01-02T12:00:00Z,20,50,10,2,0.95"
	if _, err := ImportCSV(c, strings.NewReader(csvFile(t, c.ID, oldRow)), importOptions()); err != nil {
		t.Fatal(err)
	}
	newRow := "dire-dawa,2026-01-02T13:00:00Z,22,50,10,2,0.95"
	if _, err := ImportCSV(c, strings.NewReader(csvFile(t, c.ID, newRow, oldRow)), importOptions()); err == nil {
		t.Fatal("append overwrote an existing key")
	}
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q, err := s.Query(context.Background(), model.Query{}, true)
	if err != nil || len(q.Rows) != 1 || q.Rows[0].TemperatureC != 20 {
		t.Fatalf("failed append committed partial data: %+v, %v", q.Rows, err)
	}
}

func TestCSVRefusesMixingAndExplicitReplacementPersists(t *testing.T) {
	c := Config{ID: "africa", DSN: filepath.Join(t.TempDir(), "db.sqlite"), ReferenceTime: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)}
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	oldCount := s.recordCount
	s.Close()
	input := csvFile(t, c.ID, "dire-dawa,2025-06-01T01:00:00Z,20,50,10,2,0.95")
	if _, err := ImportCSV(c, strings.NewReader(input), importOptions()); err == nil || !strings.Contains(err.Error(), "data kind") {
		t.Fatalf("mixed origin append was not refused: %v", err)
	}
	s, err = New(c)
	if err != nil {
		t.Fatal(err)
	}
	if s.recordCount != oldCount {
		t.Fatal("mixing rejection changed old observations")
	}
	s.Close()
	opts := importOptions()
	opts.Mode = "replace-source"
	result, err := ImportCSV(c, strings.NewReader(input), opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.RowsRemoved != oldCount || result.TotalRows != 1 {
		t.Fatalf("replacement report wrong: %+v", result)
	}
	s, err = New(c)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.recordCount != 1 || s.syntheticCount != 0 || !s.latest.Equal(time.Date(2025, 6, 1, 1, 0, 0, 0, time.UTC)) {
		t.Fatalf("reopen changed imported history or used old seed date: count=%d latest=%s", s.recordCount, s.latest)
	}
}

func TestCSVValidationPrecedesAnyDatabaseCreation(t *testing.T) {
	validRow := "dire-dawa,2026-01-02T12:00:00Z,20,50,10,2,0.95"
	tests := map[string]string{
		"wrong units header":   "station_id,observed_utc,temperature_k,humidity_pct,wind_ms,rain_mm,quality_score\n" + validRow + "\n",
		"unknown station":      csvFile(t, "africa", "unknown,2026-01-02T12:00:00Z,20,50,10,2,0.95"),
		"wrong routed source":  csvFile(t, "africa", "tokyo,2026-01-02T12:00:00Z,20,50,10,2,0.95"),
		"nonfinite":            csvFile(t, "africa", "dire-dawa,2026-01-02T12:00:00Z,NaN,50,10,2,0.95"),
		"out of range":         csvFile(t, "africa", validRow, "dire-dawa,2026-01-02T13:00:00Z,293.15,50,10,2,0.95"),
		"duplicate input key":  csvFile(t, "africa", validRow, validRow),
		"fractional timestamp": csvFile(t, "africa", "dire-dawa,2026-01-02T12:00:00.1Z,20,50,10,2,0.95"),
		"empty import":         csvFile(t, "africa"),
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "must-not-exist.db")
			_, err := ImportCSV(Config{ID: "africa", DSN: path}, strings.NewReader(input), importOptions())
			if err == nil {
				t.Fatal("invalid CSV accepted")
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("database touched before CSV validation completed")
			}
		})
	}
}

func TestCSVReplaceTransactionRollsBackDelete(t *testing.T) {
	c := Config{ID: "africa", DSN: filepath.Join(t.TempDir(), "db.sqlite")}
	old := csvFile(t, c.ID, "dire-dawa,2026-01-02T12:00:00Z,20,50,10,2,0.95")
	if _, err := ImportCSV(c, strings.NewReader(old), importOptions()); err != nil {
		t.Fatal(err)
	}
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`CREATE TRIGGER test_reject BEFORE INSERT ON met_observation WHEN NEW.air_c=24 BEGIN SELECT RAISE(ABORT, 'test rejection'); END`)
	s.Close()
	if err != nil {
		t.Fatal(err)
	}
	opts := importOptions()
	opts.Mode = "replace-source"
	input := csvFile(t, c.ID,
		"dire-dawa,2026-01-02T13:00:00Z,22,50,10,2,0.95",
		"dire-dawa,2026-01-02T14:00:00Z,24,50,10,2,0.95")
	if _, err := ImportCSV(c, strings.NewReader(input), opts); err == nil {
		t.Fatal("expected injected storage failure")
	}
	s, err = New(c)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q, err := s.Query(context.Background(), model.Query{}, true)
	if err != nil || len(q.Rows) != 1 || q.Rows[0].TemperatureC != 20 {
		t.Fatalf("replacement did not restore original dataset after failure: %+v %v", q.Rows, err)
	}
}

func TestLegacyDatabaseProvenanceMigration(t *testing.T) {
	c := Config{ID: "africa", DSN: filepath.Join(t.TempDir(), "old.db")}
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	count, latest := s.recordCount, s.latest
	_, err = s.db.Exec("ALTER TABLE met_observation DROP COLUMN data_provenance")
	s.Close()
	if err != nil {
		t.Fatal(err)
	}
	s, err = New(c)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q, err := s.Query(context.Background(), model.Query{City: "dire-dawa"}, true)
	if err != nil || len(q.Rows) != 72 || q.Rows[0].Provenance == "" || s.recordCount != count || !s.latest.Equal(latest) {
		t.Fatalf("migration changed existing data or lost fallback provenance: %v", err)
	}
}

func TestCSVOriginRequiredAndReorderedHeader(t *testing.T) {
	c := Config{ID: "africa", DSN: filepath.Join(t.TempDir(), "db.sqlite")}
	input := "rain_mm,wind_ms,humidity_pct,air_c,observed_utc,quality_score,station_id\n2,10,50,20,2026-01-02T12:00:00Z,0.95,dire-dawa\n"
	for i, opts := range []ImportOptions{{}, {DataKind: "external"}, {Provenance: "provider"}, {Mode: "overwrite", DataKind: "synthetic", Provenance: "example"}} {
		if _, err := ImportCSV(c, strings.NewReader(input), opts); err == nil {
			t.Fatal(fmt.Sprintf("unsafe origin options case %d accepted", i))
		}
	}
	result, err := ImportCSV(c, strings.NewReader(input), ImportOptions{DataKind: "synthetic", Provenance: "Synthetic CSV lesson"})
	if err != nil || result.DataKind != "synthetic" || result.RowsImported != 1 {
		t.Fatalf("valid reordered header failed: %+v %v", result, err)
	}
}
