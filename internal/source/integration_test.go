package source

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"globalweather/internal/catalog"
	"globalweather/internal/model"
)

// TestExternalDatabases is opt-in. It uses randomly named table namespaces and
// drops only the tables that it creates; existing application tables stay intact.
// Accounts need CREATE/DROP TABLE, CREATE INDEX, SELECT and INSERT permissions.
func TestExternalDatabases(t *testing.T) {
	tests := []struct{ name, engine, id, environment string }{
		{"PostgreSQL", "postgres", "eurasia", "WEATHER_TEST_POSTGRES_DSN"},
		{"MySQL", "mysql", "americas", "WEATHER_TEST_MYSQL_DSN"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dsn := os.Getenv(tc.environment)
			if dsn == "" {
				t.Skip(tc.environment + " is not set; external database integration not exercised")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			control, err := sql.Open(tc.engine, dsn)
			if err != nil {
				t.Fatal(err)
			}
			if err := control.PingContext(ctx); err != nil {
				control.Close()
				t.Fatalf("external engine unavailable: %v", err)
			}
			prefix := "gwtest_" + strconv.FormatInt(time.Now().UnixNano(), 36) + "_"
			sc, err := schemaFor(tc.id)
			if err != nil {
				control.Close()
				t.Fatal(err)
			}
			var service *Service
			t.Cleanup(func() {
				if service != nil {
					_ = service.Close()
				}
				cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cleanupCancel()
				for _, table := range []string{prefix + sc.observations, prefix + sc.locations, prefix + "source_metadata"} {
					if _, err := control.ExecContext(cleanupCtx, "DROP TABLE IF EXISTS "+table); err != nil {
						t.Errorf("cleanup own fixture table %s: %v", table, err)
					}
				}
				_ = control.Close()
			})
			var version string
			if err := control.QueryRowContext(ctx, "SELECT version()").Scan(&version); err != nil {
				t.Fatal(err)
			}
			t.Logf("Engine version: %s", version)
			ref := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
			config := Config{ID: tc.id, Engine: tc.engine, DSN: dsn, ReferenceTime: ref}
			service, err = newService(config, prefix)
			if err != nil {
				t.Fatal(err)
			}
			full, err := service.Query(ctx, model.Query{}, false)
			if err != nil {
				t.Fatal(err)
			}
			if full.Rejected != 1 || len(full.Rows) != len(catalog.ForSource(tc.id))*72 {
				t.Fatalf("unexpected fixture validation: rows=%d rejected=%d", len(full.Rows), full.Rejected)
			}
			city := "Tokyo"
			if tc.id == "americas" {
				city = "Sydney"
			}
			q := model.Query{City: city, Since: ref.Add(-6 * time.Hour), Until: ref}
			optimized, err := service.Query(ctx, q, true)
			if err != nil {
				t.Fatal(err)
			}
			expected := 0
			for _, o := range full.Rows {
				if catalog.Match(model.City{ID: o.CityID, Name: o.City, Country: o.Country, CountryCode: o.CountryCode, Continent: o.Continent}, q) && !o.ObservedAt.Before(q.Since) && !o.ObservedAt.After(q.Until) {
					expected++
				}
			}
			if len(optimized.Rows) != 7 || len(optimized.Rows) != expected || optimized.Scanned >= full.Scanned {
				t.Fatalf("predicate pushdown mismatch: optimized=%d expected=%d rows-read=%d/%d", len(optimized.Rows), expected, optimized.Scanned, full.Scanned)
			}
			fraction, err := service.Query(ctx, model.Query{City: city, Since: ref.Add(time.Nanosecond)}, true)
			if err != nil {
				t.Fatal(err)
			}
			if len(fraction.Rows) != 0 {
				t.Fatal("fractional lower bound admitted an earlier whole-second observation")
			}
			count := service.recordCount
			if err := service.Close(); err != nil {
				t.Fatal(err)
			}
			service = nil
			config.ReferenceTime = ref.Add(48 * time.Hour)
			service, err = newService(config, prefix)
			if err != nil {
				t.Fatal(err)
			}
			if service.recordCount != count || !service.latest.Equal(ref) {
				t.Fatal("restart did not preserve existing fixture")
			}
			// Exercise authenticated worldwide storage against the actual engine's
			// upsert dialect rather than assuming its SQLite behavior is identical.
			var batch ExternalBatch
			if tc.id == "eurasia" {
				batch = exampleBatch(t, "NP", "geo-1283240", "Kathmandu", 27.70169, 85.3206)
			} else {
				batch = exampleBatch(t, "JM", "geo-3489854", "Kingston", 17.99702, -76.79358)
			}
			for run := 0; run < 2; run++ {
				report, err := service.UpsertExternal(ctx, batch)
				if err != nil {
					t.Fatalf("worldwide ingest: %v", err)
				}
				if report.TotalRows != count+2 || report.CityRows != 2 || (run == 0 && report.RowsInserted != 2) || (run == 1 && report.RowsUpdated != 2) {
					t.Fatalf("worldwide ingest duplicated or lost records: %+v", report)
				}
			}
			dynamic, err := service.Query(ctx, model.Query{City: batch.City.ID, Country: batch.City.CountryCode}, true)
			if err != nil || len(dynamic.Rows) != 2 || dynamic.Rows[0].IsSynthetic || dynamic.Rows[0].Provenance != batch.Rows[0].Provenance {
				t.Fatalf("dynamic city/country query failed: %+v %v", dynamic.Rows, err)
			}
			t.Log(fmt.Sprintf("PASS: dialect DDL/indexes, seed, canonical conversion, pushdown, time bounds, validation, persistent restart (%d rows)", len(full.Rows)))
			t.Log("PASS: dynamic worldwide city upsert, idempotent refresh, canonical query and stored provenance")
		})
	}
}
