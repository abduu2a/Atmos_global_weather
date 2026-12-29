package source

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"globalweather/internal/catalog"
	"globalweather/internal/model"
)

// ImportOptions makes replacement and data origin explicit. Append is the safe
// default: existing city/time keys cause a rollback rather than an overwrite.
type ImportOptions struct {
	Mode       string `json:"mode"`       // append (default) or replace-source
	DataKind   string `json:"data_kind"`  // synthetic or external; required
	Provenance string `json:"provenance"` // owner/provider/license reference; required
}

type ImportResult struct {
	SourceID         string    `json:"source_id"`
	Engine           string    `json:"engine"`
	Mode             string    `json:"mode"`
	DataKind         string    `json:"data_kind"`
	RowsImported     int       `json:"rows_imported"`
	RowsRemoved      int       `json:"rows_removed"`
	TotalRows        int       `json:"total_rows"`
	LatestObservedAt time.Time `json:"latest_observed_at"`
	Provenance       string    `json:"provenance"`
}

type importRow struct {
	city                       model.City
	observed                   time.Time
	temp, humidity, wind, rain float64
	quality                    float64
}

// CSVHeader returns the seven required native legacy field names in order.
// Header order in an input file can differ, but its names must match exactly.
// Units are part of the names, so kelvin data cannot be accepted as Celsius.
func CSVHeader(sourceID string) ([]string, error) {
	sc, err := schemaFor(sourceID)
	if err != nil {
		return nil, err
	}
	return []string{sc.id, sc.observed, sc.temp, sc.humidity, sc.wind, sc.rain, sc.quality}, nil
}

// ImportCSV validates a complete native CSV before touching the database, then
// imports all observations in one transaction. It never creates demo fixtures.
// Stop the corresponding source process before importing, then restart it so
// cached health metadata and coordinator date bounds reflect the new dataset.
func ImportCSV(c Config, input io.Reader, opts ImportOptions) (ImportResult, error) {
	result := ImportResult{}
	if opts.Mode == "" {
		opts.Mode = "append"
	}
	if opts.Mode != "append" && opts.Mode != "replace-source" {
		return result, errors.New("mode must be append or replace-source")
	}
	if opts.DataKind != "synthetic" && opts.DataKind != "external" {
		return result, errors.New("data-kind must explicitly be synthetic or external; origin is never inferred")
	}
	opts.Provenance = strings.TrimSpace(opts.Provenance)
	if !utf8.ValidString(opts.Provenance) || len(opts.Provenance) == 0 || utf8.RuneCountInString(opts.Provenance) > 500 || strings.ContainsAny(opts.Provenance, "\x00\r\n") {
		return result, errors.New("provenance must be one nonempty UTF-8 line of at most 500 characters")
	}
	rows, err := parseImport(c.ID, input)
	if err != nil {
		return result, err
	}
	c.NoSeed = true
	s, err := New(c)
	if err != nil {
		return result, err
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	sc := s.schema
	var existing, synthetic int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*),COALESCE(SUM(CASE WHEN "+sc.synthetic+"<>0 THEN 1 ELSE 0 END),0) FROM "+sc.observations).Scan(&existing, &synthetic); err != nil {
		return result, err
	}
	if opts.Mode == "append" && existing > 0 {
		if (opts.DataKind == "synthetic" && synthetic != existing) || (opts.DataKind == "external" && synthetic != 0) {
			return result, errors.New("append refused: imported data kind differs from existing records; use a separate database or explicitly replace-source")
		}
	}
	result = ImportResult{SourceID: c.ID, Engine: s.config.Engine, Mode: opts.Mode, DataKind: opts.DataKind, RowsImported: len(rows), TotalRows: existing + len(rows), Provenance: opts.Provenance}
	if opts.Mode == "replace-source" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+sc.observations); err != nil {
			return ImportResult{}, fmt.Errorf("replace source observations: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+sc.locations); err != nil {
			return ImportResult{}, fmt.Errorf("replace source locations: %w", err)
		}
		result.RowsRemoved = existing
		result.TotalRows = len(rows)
	}
	locationSQL := fmt.Sprintf("INSERT INTO %s (%s,%s,%s,%s,%s,%s,%s) VALUES (%s)", sc.locations, sc.id, sc.city, sc.country, sc.code, sc.continent, sc.lat, sc.lon, s.placeholders(7))
	if s.config.Engine == "mysql" {
		locationSQL += " ON DUPLICATE KEY UPDATE " + sc.id + "=VALUES(" + sc.id + ")"
	} else {
		locationSQL += " ON CONFLICT (" + sc.id + ") DO NOTHING"
	}
	locations, err := tx.PrepareContext(ctx, locationSQL)
	if err != nil {
		return ImportResult{}, err
	}
	defer locations.Close()
	observationSQL := fmt.Sprintf("INSERT INTO %s (%s,%s,%s,%s,%s,%s,%s,%s,data_provenance) VALUES (%s)", sc.observations, sc.id, sc.observed, sc.temp, sc.humidity, sc.wind, sc.rain, sc.quality, sc.synthetic, s.placeholders(9))
	observations, err := tx.PrepareContext(ctx, observationSQL)
	if err != nil {
		return ImportResult{}, err
	}
	defer observations.Close()
	syntheticFlag := 0
	if opts.DataKind == "synthetic" {
		syntheticFlag = 1
	}
	seenCities := map[string]bool{}
	for _, row := range rows {
		city := row.city
		if !seenCities[city.ID] {
			if _, err := locations.ExecContext(ctx, city.ID, city.Name, city.Country, city.CountryCode, city.Continent, city.Latitude, city.Longitude); err != nil {
				return ImportResult{}, fmt.Errorf("insert location %s: %w", city.ID, err)
			}
			seenCities[city.ID] = true
		}
		var observed any = row.observed.Format(time.RFC3339)
		if sc.epoch {
			observed = row.observed.Unix()
		}
		if _, err := observations.ExecContext(ctx, city.ID, observed, row.temp, row.humidity, row.wind, row.rain, row.quality, syntheticFlag, opts.Provenance); err != nil {
			return ImportResult{}, fmt.Errorf("import rolled back at %s %s (append never overwrites existing keys): %w", city.ID, row.observed.Format(time.RFC3339), err)
		}
	}
	var latest string
	if err := tx.QueryRowContext(ctx, "SELECT MAX("+sc.observed+") FROM "+sc.observations).Scan(&latest); err != nil {
		return ImportResult{}, err
	}
	result.LatestObservedAt, err = parseTime(latest, sc.epoch)
	if err != nil {
		return ImportResult{}, err
	}
	metadataSQL := "INSERT INTO " + sc.metadata + " (entry_key,entry_value) VALUES (" + s.placeholders(2) + ")"
	if s.config.Engine == "mysql" {
		metadataSQL += " ON DUPLICATE KEY UPDATE entry_value=VALUES(entry_value)"
	} else {
		metadataSQL += " ON CONFLICT (entry_key) DO UPDATE SET entry_value=excluded.entry_value"
	}
	for _, entry := range [][2]string{{"source_id", c.ID}, {"dataset_kind", opts.DataKind}, {"reference_time", result.LatestObservedAt.Format(time.RFC3339)}, {"last_import_at", time.Now().UTC().Format(time.RFC3339)}} {
		if _, err := tx.ExecContext(ctx, metadataSQL, entry[0], entry[1]); err != nil {
			return ImportResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ImportResult{}, fmt.Errorf("commit import: %w", err)
	}
	return result, nil
}

func parseImport(id string, input io.Reader) ([]importRow, error) {
	if input == nil {
		return nil, errors.New("CSV input is required")
	}
	header, err := CSVHeader(id)
	if err != nil {
		return nil, err
	}
	sc, _ := schemaFor(id)
	const maxBytes = 32 << 20
	data, err := io.ReadAll(io.LimitReader(input, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read CSV: %w", err)
	}
	if len(data) > maxBytes {
		return nil, errors.New("CSV exceeds the 32 MiB import limit")
	}
	if !utf8.Valid(data) {
		return nil, errors.New("CSV must be UTF-8 encoded")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = len(header)
	actualHeader, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read CSV header; expected %s: %w", strings.Join(header, ","), err)
	}
	indices := map[string]int{}
	allowed := map[string]bool{}
	for _, name := range header {
		allowed[name] = true
	}
	for i, name := range actualHeader {
		name = strings.TrimSpace(name)
		if _, exists := indices[name]; exists || !allowed[name] {
			return nil, fmt.Errorf("CSV has duplicate or unknown header %q; expected %s", name, strings.Join(header, ","))
		}
		indices[name] = i
	}
	cities := map[string]model.City{}
	for _, c := range catalog.ForSource(id) {
		cities[c.ID] = c
	}
	rows := []importRow{}
	keys := map[string]bool{}
	for line := 2; ; line++ {
		values, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("CSV row %d: %w", line, err)
		}
		if len(rows) >= 100000 {
			return nil, errors.New("CSV exceeds the 100,000 observation limit; split into append batches")
		}
		field := func(name string) string { return strings.TrimSpace(values[indices[name]]) }
		city, ok := cities[field(sc.id)]
		if !ok {
			return nil, fmt.Errorf("CSV row %d: %q is not a catalog city assigned to %s; extend routing metadata before adding stations", line, field(sc.id), id)
		}
		observed, err := parseTime(field(sc.observed), sc.epoch)
		if err != nil || observed.Year() < 1900 || observed.Year() > 2200 || observed.Nanosecond() != 0 {
			return nil, fmt.Errorf("CSV row %d: invalid %s; use a whole-second timestamp between 1900 and 2200", line, sc.observed)
		}
		key := city.ID + "|" + observed.Format(time.RFC3339)
		if keys[key] {
			return nil, fmt.Errorf("CSV row %d: duplicate city/timestamp %s", line, key)
		}
		keys[key] = true
		var numbers [5]float64
		for i, name := range []string{sc.temp, sc.humidity, sc.wind, sc.rain, sc.quality} {
			numbers[i], err = strconv.ParseFloat(field(name), 64)
			if err != nil {
				return nil, fmt.Errorf("CSV row %d: %s must be a finite number in the documented unit", line, name)
			}
		}
		temp, humidity, wind, rain := normalize(id, numbers[0], numbers[1], numbers[2], numbers[3])
		o := model.Observation{CityID: city.ID, ObservedAt: observed, Latitude: city.Latitude, Longitude: city.Longitude, TemperatureC: temp, HumidityPct: humidity, WindKmh: wind, PrecipMM: rain, Quality: numbers[4]}
		if !valid(o) {
			return nil, fmt.Errorf("CSV row %d: normalized weather values are outside supported ranges; verify native units and quality 0..1", line)
		}
		rows = append(rows, importRow{city: city, observed: observed, temp: numbers[0], humidity: numbers[1], wind: numbers[2], rain: numbers[3], quality: numbers[4]})
	}
	if len(rows) == 0 {
		return nil, errors.New("CSV has no observations; empty imports never clear a database")
	}
	return rows, nil
}
