// Package source implements an independently addressable, independently stored
// regional database service. Adapters translate three real legacy SQL schemas.
package source

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	"globalweather/internal/model"
	_ "modernc.org/sqlite"
)

type Config struct {
	ID           string
	Name         string
	Engine       string
	DSN          string
	Address      string
	AdminToken   string
	LatencyMS    int
	AllowFailure bool
	// NoSeed creates an empty legacy schema without adding teaching fixtures.
	// CSV import uses this so real datasets never acquire synthetic observations.
	NoSeed        bool
	ReferenceTime time.Time
}

type Service struct {
	config         Config
	db             *sql.DB
	schema         schema
	failure        atomic.Bool
	writeMu        sync.Mutex
	metaMu         sync.RWMutex
	recordCount    int
	syntheticCount int
	latest         time.Time
	latestByCity   map[string]time.Time
	storedCities   []model.City
}

// New opens, creates and seeds an empty local database. Reopening a populated
// database does not alter observations or move their timestamps.
func New(c Config) (*Service, error) {
	return newService(c, "")
}

// newService allows isolated table namespaces in external-engine integration tests.
// The public constructor always uses the documented legacy table names.
func newService(c Config, tablePrefix string) (*Service, error) {
	s, err := schemaFor(c.ID)
	if err != nil {
		return nil, err
	}
	s.locations = tablePrefix + s.locations
	s.observations = tablePrefix + s.observations
	s.metadata = tablePrefix + "source_metadata"
	c.Engine = strings.ToLower(c.Engine)
	if c.Engine == "" {
		c.Engine = "sqlite"
	}
	if c.Engine == "postgresql" {
		c.Engine = "postgres"
	}
	if c.Engine != "sqlite" && c.Engine != "postgres" && c.Engine != "mysql" {
		return nil, fmt.Errorf("unsupported database engine %q", c.Engine)
	}
	if c.LatencyMS < 0 || c.LatencyMS > 5000 {
		return nil, errors.New("latency must be between 0 and 5000 milliseconds")
	}
	if c.AllowFailure && c.AdminToken == "" {
		return nil, errors.New("failure controls require an admin token")
	}
	if c.Name == "" {
		c.Name = c.ID
	}
	if c.DSN == "" {
		return nil, errors.New("database DSN is required")
	}
	if c.Engine == "sqlite" && !strings.HasPrefix(c.DSN, "file:") && c.DSN != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(c.DSN), 0755); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open(c.Engine, c.DSN)
	if err != nil {
		return nil, err
	}
	service := &Service{config: c, db: db, schema: s, latestByCity: map[string]time.Time{}}
	success := false
	defer func() {
		if !success {
			db.Close()
		}
	}()
	if c.Engine == "sqlite" {
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(8)
		db.SetMaxIdleConns(4)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("open %s database: %w", c.Engine, err)
	}
	if c.Engine == "sqlite" {
		for _, p := range []string{"PRAGMA busy_timeout=5000", "PRAGMA journal_mode=WAL", "PRAGMA foreign_keys=ON"} {
			if _, err = db.ExecContext(ctx, p); err != nil {
				return nil, err
			}
		}
	}
	for _, statement := range s.createStatements() {
		if _, err = db.ExecContext(ctx, statement); err != nil {
			return nil, fmt.Errorf("create legacy schema: %w", err)
		}
	}
	// Older project databases predate per-row import provenance. Inspect columns
	// before adding the new field; no existing observations are rewritten.
	columns, err := db.QueryContext(ctx, "SELECT * FROM "+s.observations+" WHERE 1=0")
	if err != nil {
		return nil, fmt.Errorf("inspect legacy schema: %w", err)
	}
	names, err := columns.Columns()
	columns.Close()
	if err != nil {
		return nil, err
	}
	hasProvenance := false
	for _, name := range names {
		if strings.EqualFold(name, "data_provenance") {
			hasProvenance = true
		}
	}
	if !hasProvenance {
		if _, err = db.ExecContext(ctx, "ALTER TABLE "+s.observations+" ADD COLUMN data_provenance VARCHAR(500) NOT NULL DEFAULT ''"); err != nil {
			return nil, fmt.Errorf("add import provenance column: %w", err)
		}
	}
	indexes := []struct{ name, table, columns string }{
		{"idx_" + s.locations + "_country", s.locations, s.code},
		{"idx_" + s.locations + "_continent", s.locations, s.continent},
		{"idx_" + s.observations + "_time", s.observations, s.observed},
	}
	for _, index := range indexes {
		statement := fmt.Sprintf("CREATE INDEX IF NOT EXISTS %s ON %s (%s)", index.name, index.table, index.columns)
		if c.Engine == "mysql" {
			statement = fmt.Sprintf("CREATE INDEX %s ON %s (%s)", index.name, index.table, index.columns)
		}
		if _, err = db.ExecContext(ctx, statement); err != nil {
			var mysqlErr *mysql.MySQLError
			if !(c.Engine == "mysql" && errors.As(err, &mysqlErr) && mysqlErr.Number == 1061) {
				return nil, fmt.Errorf("create index: %w", err)
			}
		}
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+s.observations).Scan(&service.recordCount); err != nil {
		return nil, err
	}
	if service.recordCount == 0 && !c.NoSeed {
		ref := c.ReferenceTime
		if ref.IsZero() {
			ref = time.Now()
		}
		if err := service.seed(ctx, ref.UTC().Truncate(time.Hour)); err != nil {
			return nil, fmt.Errorf("seed local fixture: %w", err)
		}
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+s.observations).Scan(&service.recordCount); err != nil {
			return nil, err
		}
	}
	metadata, err := service.readMetadata(ctx, db)
	if err != nil {
		return nil, err
	}
	service.publishMetadata(metadata)
	success = true
	return service, nil
}

func (s *Service) Close() error { return s.db.Close() }

func (s *Service) placeholder(n int) string {
	if s.config.Engine == "postgres" {
		return "$" + strconv.Itoa(n)
	}
	return "?"
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", s.health)
	mux.HandleFunc("/query", s.queryHTTP)
	mux.HandleFunc("/schema", s.schemaHTTP)
	mux.HandleFunc("/admin/failure", s.failureHTTP)
	mux.HandleFunc("/cities", s.citiesHTTP)
	mux.HandleFunc("/ingest", s.ingestHTTP)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "GET required"})
		return
	}
	status := "healthy"
	httpStatus := 200
	failed := s.failure.Load()
	if failed {
		status = "simulated-down"
		httpStatus = 503
	} else {
		ctx, cancel := context.WithTimeout(r.Context(), 750*time.Millisecond)
		defer cancel()
		if err := s.db.PingContext(ctx); err != nil {
			status = "database-unavailable"
			httpStatus = 503
		}
	}
	s.metaMu.RLock()
	kind := "empty"
	if s.recordCount > 0 {
		kind = "external"
		if s.syntheticCount == s.recordCount {
			kind = "synthetic"
		} else if s.syntheticCount > 0 {
			kind = "mixed"
		}
	}
	health := map[string]any{
		"id": s.config.ID, "name": s.config.Name, "engine": s.config.Engine, "status": status,
		"synthetic": kind == "synthetic", "data_kind": kind,
		"record_count": s.recordCount, "synthetic_record_count": s.syntheticCount, "external_record_count": s.recordCount - s.syntheticCount, "latency_ms": s.config.LatencyMS,
		"failure_enabled": failed, "failure_controls": s.config.AllowFailure,
		"latest_observed_at": s.latest.Format(time.RFC3339),
		"latest_by_city":     s.latestByCity,
		"city_count":         len(s.storedCities),
		"ingestion_enabled":  s.config.AdminToken != "",
	}
	s.metaMu.RUnlock()
	writeJSON(w, httpStatus, health)
}

func (s *Service) schemaHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "GET required"})
		return
	}
	mappings := []Mapping{}
	for _, m := range Mappings() {
		if m.SourceID == s.config.ID {
			mappings = append(mappings, m)
		}
	}
	writeJSON(w, 200, map[string]any{"source_id": s.config.ID, "engine": s.config.Engine, "mappings": mappings})
}

func (s *Service) failureHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.config.AllowFailure {
		writeJSON(w, 404, map[string]string{"error": "failure controls are disabled"})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "POST required"})
		return
	}
	token := r.Header.Get("X-Admin-Token")
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.config.AdminToken)) != 1 {
		writeJSON(w, 403, map[string]string{"error": "invalid admin token"})
		return
	}
	var request struct {
		Enabled *bool `json:"enabled"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	if err := d.Decode(&request); err != nil || request.Enabled == nil {
		writeJSON(w, 400, map[string]string{"error": "body must contain an enabled boolean"})
		return
	}
	if err := d.Decode(new(any)); err != io.EOF {
		writeJSON(w, 400, map[string]string{"error": "body must contain one JSON object"})
		return
	}
	s.failure.Store(*request.Enabled)
	writeJSON(w, 200, map[string]any{"id": s.config.ID, "failure_enabled": s.failure.Load()})
}

func (s *Service) queryHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "GET required"})
		return
	}
	if s.failure.Load() {
		writeJSON(w, 503, map[string]string{"error": "source unavailable: simulated failure"})
		return
	}
	values := r.URL.Query()
	mode := values.Get("mode")
	if mode == "" {
		mode = "optimized"
	}
	if mode != "naive" && mode != "optimized" {
		writeJSON(w, 400, map[string]string{"error": "mode must be naive or optimized"})
		return
	}
	q := model.Query{City: strings.TrimSpace(values.Get("city")), Country: strings.TrimSpace(values.Get("country")), Continent: strings.TrimSpace(values.Get("continent"))}
	for key, destination := range map[string]*time.Time{"since": &q.Since, "until": &q.Until} {
		if raw := values.Get(key); raw != "" {
			parsed, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": key + " must be RFC3339 UTC/date-time"})
				return
			}
			*destination = parsed.UTC()
		}
	}
	if !q.Since.IsZero() && !q.Until.IsZero() && q.Until.Before(q.Since) {
		writeJSON(w, 400, map[string]string{"error": "until must be on or after since"})
		return
	}
	if len(q.City) > 100 || len(q.Country) > 100 || len(q.Continent) > 32 {
		writeJSON(w, 400, map[string]string{"error": "filter is too long"})
		return
	}
	start := time.Now()
	if s.config.LatencyMS > 0 {
		timer := time.NewTimer(time.Duration(s.config.LatencyMS) * time.Millisecond)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
			return
		case <-timer.C:
		}
	}
	result, err := s.Query(r.Context(), q, mode == "optimized")
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "local database query failed"})
		return
	}
	result.DurationMS = float64(time.Since(start).Microseconds()) / 1000
	writeJSON(w, 200, result)
}

func parseTime(raw string, epoch bool) (time.Time, error) {
	if epoch {
		sec, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return time.Time{}, err
		}
		return time.Unix(sec, 0).UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, raw)
	return t.UTC(), err
}

// Query executes against the local SQL engine. A naive query deliberately ships
// all records; the federator must perform filtering centrally in that mode.
func (s *Service) Query(ctx context.Context, q model.Query, pushdown bool) (model.SourceResult, error) {
	start := time.Now()
	q.City, q.Country, q.Continent = strings.TrimSpace(q.City), strings.TrimSpace(q.Country), strings.TrimSpace(q.Continent)
	schema := s.schema
	columns := []string{"l." + schema.id, "l." + schema.city, "l." + schema.country, "l." + schema.code, "l." + schema.continent, "l." + schema.lat, "l." + schema.lon,
		"o." + schema.observed, "o." + schema.temp, "o." + schema.humidity, "o." + schema.wind, "o." + schema.rain, "o." + schema.quality, "o." + schema.synthetic, "o.data_provenance"}
	statement := "SELECT " + strings.Join(columns, ",") + " FROM " + schema.observations + " o JOIN " + schema.locations + " l ON l." + schema.id + "=o." + schema.id
	conditions := []string{}
	arguments := []any{}
	add := func(column, operator string, value any) {
		arguments = append(arguments, value)
		conditions = append(conditions, column+operator+s.placeholder(len(arguments)))
	}
	addValues := func(column string, values []string) {
		if len(values) == 0 {
			conditions = append(conditions, "1=0")
			return
		}
		placeholders := make([]string, 0, len(values))
		for _, value := range values {
			arguments = append(arguments, value)
			placeholders = append(placeholders, s.placeholder(len(arguments)))
		}
		conditions = append(conditions, column+" IN ("+strings.Join(placeholders, ",")+")")
	}
	if pushdown {
		// Resolve display names through the actual stored location metadata. This
		// preserves Unicode EqualFold behavior even on SQLite builds whose LOWER
		// only supports ASCII, and binds every matching ID for duplicate city names.
		cities := s.Cities()
		if q.City != "" {
			ids := []string{}
			for _, c := range cities {
				if strings.EqualFold(c.ID, q.City) || strings.EqualFold(c.Name, q.City) {
					ids = append(ids, c.ID)
				}
			}
			addValues("l."+schema.id, ids)
		}
		if q.Country != "" {
			codes, seen := []string{}, map[string]bool{}
			for _, c := range cities {
				if strings.EqualFold(c.CountryCode, q.Country) || strings.EqualFold(c.Country, q.Country) {
					if !seen[c.CountryCode] {
						codes = append(codes, c.CountryCode)
						seen[c.CountryCode] = true
					}
				}
			}
			addValues("l."+schema.code, codes)
		}
		if q.Continent != "" {
			continent := "__unknown_continent__"
			for _, c := range cities {
				if strings.EqualFold(c.Continent, q.Continent) {
					continent = c.Continent
					break
				}
			}
			add("l."+schema.continent, "=", continent)
		}
		for _, bound := range []struct {
			t  time.Time
			op string
		}{{q.Since, ">="}, {q.Until, "<="}} {
			if !bound.t.IsZero() {
				// Legacy sources store whole-second timestamps. Round a fractional
				// inclusive lower bound upward so optimized and central filters agree.
				stamp := bound.t.UTC().Truncate(time.Second)
				if bound.op == ">=" && bound.t.Nanosecond() != 0 {
					stamp = stamp.Add(time.Second)
				}
				if schema.epoch {
					add("o."+schema.observed, bound.op, stamp.Unix())
				} else {
					add("o."+schema.observed, bound.op, stamp.Format(time.RFC3339))
				}
			}
		}
	}
	if len(conditions) > 0 {
		statement += " WHERE " + strings.Join(conditions, " AND ")
	}
	statement += " ORDER BY o." + schema.observed + ",l." + schema.id
	result := model.SourceResult{Rows: []model.Observation{}, Engine: s.config.Engine, SourceID: s.config.ID, Pushdown: pushdown, SQL: statement}
	rows, err := s.db.QueryContext(ctx, statement, arguments...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		result.Scanned++
		var o model.Observation
		var rawTime string
		var temperature, humidity, wind, rain float64
		var synthetic int
		if err := rows.Scan(&o.CityID, &o.City, &o.Country, &o.CountryCode, &o.Continent, &o.Latitude, &o.Longitude, &rawTime, &temperature, &humidity, &wind, &rain, &o.Quality, &synthetic, &o.Provenance); err != nil {
			return result, err
		}
		observed, err := parseTime(rawTime, schema.epoch)
		if err != nil {
			result.Rejected++
			continue
		}
		o.ObservedAt = observed
		o.TemperatureC, o.HumidityPct, o.WindKmh, o.PrecipMM = normalize(s.config.ID, temperature, humidity, wind, rain)
		o.SourceID = s.config.ID
		o.IsSynthetic = synthetic != 0
		if o.Provenance != "" {
			// Retain the explicit origin supplied by the data owner during import.
		} else if o.IsSynthetic {
			o.Provenance = "Locally generated synthetic demonstration fixture"
		} else {
			o.Provenance = "Legacy source database; externally supplied observation"
		}
		if !valid(o) {
			result.Rejected++
			continue
		}
		result.Rows = append(result.Rows, o)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	result.DurationMS = float64(time.Since(start).Microseconds()) / 1000
	return result, nil
}

func normalize(id string, temp, humidity, wind, rain float64) (float64, float64, float64, float64) {
	switch id {
	case "africa":
		return temp, humidity, wind * 3.6, rain
	case "eurasia":
		return temp - 273.15, humidity * 100, wind * 1.852, rain
	case "americas":
		return (temp - 32) / 1.8, humidity, wind * 1.609344, rain * 25.4
	}
	return math.NaN(), humidity, wind, rain
}

func valid(o model.Observation) bool {
	inRange := func(value, min, max float64) bool {
		return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= min && value <= max
	}
	return o.CityID != "" && !o.ObservedAt.IsZero() && inRange(o.Latitude, -90, 90) && inRange(o.Longitude, -180, 180) &&
		inRange(o.TemperatureC, -90, 65) && inRange(o.HumidityPct, 0, 100) && inRange(o.WindKmh, 0, 500) && inRange(o.PrecipMM, 0, 500) && inRange(o.Quality, 0, 1)
}
