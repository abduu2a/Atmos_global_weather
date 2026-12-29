package server

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"globalweather/internal/federation"
	"globalweather/internal/forecast"
	"globalweather/internal/live"
	"globalweather/internal/model"
	"globalweather/internal/source"
)

type Config struct {
	Mode         string              `json:"mode"`
	AdminEnabled bool                `json:"admin_enabled"`
	AdminToken   string              `json:"admin_token"`
	Sources      []federation.Source `json:"sources"`
}

type Server struct {
	Config        Config
	Engine        *federation.Engine
	Live          WeatherProvider
	anchor        time.Time
	anchorMu      sync.RWMutex
	anchorKnown   bool
	anchorChecked time.Time
	assets        fs.FS
	bench         chan struct{}
	saves         chan struct{}
}

func New(cfg Config, assets fs.FS) (*Server, error) {
	if len(cfg.Sources) == 0 {
		return nil, errors.New("at least one source is required")
	}
	seen := map[string]bool{}
	for _, s := range cfg.Sources {
		u, e := url.Parse(s.URL)
		if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, fmt.Errorf("invalid source URL for %s", s.ID)
		}
		if s.ID == "" || seen[s.ID] {
			return nil, errors.New("source IDs must be unique and nonempty")
		}
		seen[s.ID] = true
	}
	if cfg.AdminEnabled && cfg.AdminToken == "" {
		return nil, errors.New("failure controls need a nonempty admin token")
	}
	s := &Server{Config: cfg, Engine: federation.New(cfg.Sources), Live: live.New(), assets: assets, bench: make(chan struct{}, 1), saves: make(chan struct{}, 2)}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, h := range s.Engine.Health(ctx) {
		if h.LatestObservedAt.After(s.anchor) {
			s.anchor = h.LatestObservedAt
		}
	}
	if s.anchor.IsZero() {
		s.anchor = time.Now().UTC().Truncate(time.Hour)
	} else {
		s.anchorKnown = true
	}
	// Learn stored worldwide cities before the first query, including after a
	// restart. Each source remains the authority for its registered locations.
	catalogCtx, catalogCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer catalogCancel()
	s.Engine.RefreshCatalog(catalogCtx)
	return s, nil
}

// DatasetEnd recovers the stored date window if all sources were absent at startup.
// A fallback is retried at most once per second; known fixture dates remain stable.
func (s *Server) DatasetEnd(ctx context.Context) time.Time {
	s.anchorMu.Lock()
	if s.anchorKnown || time.Since(s.anchorChecked) < time.Second {
		a := s.anchor
		s.anchorMu.Unlock()
		return a
	}
	s.anchorChecked = time.Now()
	s.anchorMu.Unlock()
	latest := time.Time{}
	for _, h := range s.Engine.Health(ctx) {
		if h.LatestObservedAt.After(latest) {
			latest = h.LatestObservedAt
		}
	}
	s.anchorMu.Lock()
	defer s.anchorMu.Unlock()
	if !latest.IsZero() {
		s.anchor = latest
		s.anchorKnown = true
	}
	return s.anchor
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"status": "ok", "mode": s.Config.Mode, "sources": len(s.Config.Sources)})
	})
	mux.HandleFunc("GET /api/meta", s.meta)
	mux.HandleFunc("GET /api/countries", s.countries)
	mux.HandleFunc("POST /api/world/save", s.saveWorldHistory)
	mux.HandleFunc("GET /api/query", s.query)
	mux.HandleFunc("GET /api/benchmark", s.benchmark)
	mux.HandleFunc("GET /api/sources", s.sources)
	mux.HandleFunc("POST /api/sources/{id}/failure", s.failure)
	mux.HandleFunc("GET /api/forecast", s.forecast)
	mux.HandleFunc("GET /api/patterns", s.patterns)
	mux.HandleFunc("GET /api/export.csv", s.export)
	mux.HandleFunc("GET /api/live/search", s.search)
	mux.HandleFunc("GET /api/live/forecast", s.liveForecast)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeError(w, 404, "API endpoint not found") })
	mux.Handle("/", http.FileServer(http.FS(s.assets)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) meta(w http.ResponseWriter, r *http.Request) {
	metadata := s.Engine.RefreshCatalog(r.Context())
	writeJSON(w, 200, map[string]any{"app_name": "Global Weather Forecasting Database", "version": "3.0.0", "mode": s.Config.Mode, "data_note": "World weather searches cities internationally and supports any valid coordinates. Database views show saved provider model history and clearly labeled teaching records. Select a city in World weather, then save its history to use centralized queries and local forecasting.", "cities": metadata.Cities, "catalog_warnings": metadata.Warnings, "sources": s.Config.Sources, "admin_enabled": s.Config.AdminEnabled, "world_saving_enabled": s.Config.AdminEnabled && s.Config.AdminToken != "", "dataset_end": s.DatasetEnd(r.Context()), "mappings": source.Mappings(), "units": map[string]string{"temperature": "°C", "wind": "km/h", "rain": "mm/hour", "time": "UTC"}, "cache_ttl_seconds": 10, "stale_cache_seconds": 300})
}

func parseInt(v string, def, low, high int) (int, error) {
	if v == "" {
		return def, nil
	}
	n, e := strconv.Atoi(v)
	if e != nil || n < low || n > high {
		return 0, fmt.Errorf("value must be an integer from %d to %d", low, high)
	}
	return n, nil
}
func (s *Server) parseQuery(r *http.Request) (model.Query, string, error) {
	v := r.URL.Query()
	q := model.Query{City: strings.TrimSpace(v.Get("city")), Country: strings.TrimSpace(v.Get("country")), Continent: strings.TrimSpace(v.Get("continent"))}
	if len([]rune(q.City)) > 100 || len([]rune(q.Country)) > 100 || len([]rune(q.Continent)) > 100 {
		return q, "", errors.New("query filter is too long")
	}
	h, e := parseInt(v.Get("hours"), 24, 1, 168)
	if e != nil {
		return q, "", fmt.Errorf("hours: %w", e)
	}
	q.Until = s.DatasetEnd(r.Context())
	if v.Get("until") != "" {
		q.Until, e = time.Parse(time.RFC3339, v.Get("until"))
		if e != nil {
			return q, "", errors.New("until must be an RFC3339 timestamp, for example 2026-11-18T12:00:00Z")
		}
	}
	q.Since = q.Until.Add(-time.Duration(h-1) * time.Hour)
	if v.Get("since") != "" {
		q.Since, e = time.Parse(time.RFC3339, v.Get("since"))
		if e != nil {
			return q, "", errors.New("since must be an RFC3339 timestamp")
		}
	}
	if q.Since.After(q.Until) {
		return q, "", errors.New("since must not be later than until")
	}
	if q.Until.Sub(q.Since) > 90*24*time.Hour {
		return q, "", errors.New("maximum explicit query window is 90 days")
	}
	strategy := v.Get("strategy")
	if strategy == "" {
		strategy = "optimized"
	}
	if strategy != "optimized" && strategy != "naive" {
		return q, "", errors.New("strategy must be optimized or naive")
	}
	return q, strategy, nil
}

func (s *Server) query(w http.ResponseWriter, r *http.Request) {
	q, strategy, e := s.parseQuery(r)
	if e != nil {
		writeError(w, 400, e.Error())
		return
	}
	result := s.Engine.Query(r.Context(), q, strategy, true)
	// Keep partial-response details visible, including an empty result during a total outage.
	writeJSON(w, 200, result)
}

func (s *Server) sources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"sources": s.Engine.Health(r.Context()), "admin_enabled": s.Config.AdminEnabled})
}

func (s *Server) failure(w http.ResponseWriter, r *http.Request) {
	if !s.Config.AdminEnabled {
		writeError(w, 403, "source failure controls are disabled")
		return
	}
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		writeError(w, 403, "cross-site changes are not permitted")
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, e := url.Parse(origin)
		if e != nil || u.Host != r.Host {
			writeError(w, 403, "request origin must match this dashboard")
			return
		}
	}
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		writeError(w, 415, "Content-Type must be application/json")
		return
	}
	var input struct {
		Enabled *bool `json:"enabled"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&input); e != nil || input.Enabled == nil {
		writeError(w, 400, "send JSON with enabled set to true or false")
		return
	}
	if e := dec.Decode(&struct{}{}); e != io.EOF {
		writeError(w, 400, "body must contain a single JSON object")
		return
	}
	if e := s.Engine.ToggleFailure(r.Context(), r.PathValue("id"), s.Config.AdminToken, *input.Enabled); e != nil {
		writeError(w, 502, e.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"source_id": r.PathValue("id"), "failure_enabled": *input.Enabled, "message": "Source state updated. Run a federated query to observe resilience and recovery."})
}

func (s *Server) benchmark(w http.ResponseWriter, r *http.Request) {
	q, _, err := s.parseQuery(r)
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	select {
	case s.bench <- struct{}{}:
		defer func() { <-s.bench }()
	default:
		writeError(w, 409, "a benchmark is already running; please wait")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	// Warm database and HTTP paths, then alternate run order to reduce order bias.
	s.Engine.Query(ctx, q, "naive", false)
	s.Engine.Query(ctx, q, "optimized", false)
	ns, os := []federation.Result{}, []federation.Result{}
	same := true
	for i := 0; i < 3; i++ {
		var n, o federation.Result
		if i%2 == 0 {
			n = s.Engine.Query(ctx, q, "naive", false)
			o = s.Engine.Query(ctx, q, "optimized", false)
		} else {
			o = s.Engine.Query(ctx, q, "optimized", false)
			n = s.Engine.Query(ctx, q, "naive", false)
		}
		same = same && federation.Equal(n.Rows, o.Rows) && !n.Stats.Partial && !o.Stats.Partial
		ns = append(ns, n)
		os = append(os, o)
		if ctx.Err() != nil {
			writeError(w, 504, "benchmark timed out; check source availability")
			return
		}
	}
	sort.Slice(ns, func(i, j int) bool { return ns[i].Stats.DurationMS < ns[j].Stats.DurationMS })
	sort.Slice(os, func(i, j int) bool { return os[i].Stats.DurationMS < os[j].Stats.DurationMS })
	n, o := ns[1], os[1]
	speedup := 0.0
	if o.Stats.DurationMS > 0 {
		speedup = n.Stats.DurationMS / o.Stats.DurationMS
	}
	reduction := 0.0
	if n.Stats.BytesTransferred > 0 {
		reduction = 100 * (1 - float64(o.Stats.BytesTransferred)/float64(n.Stats.BytesTransferred))
	}
	rowReduction := 0.0
	if n.Stats.RowsTransferred > 0 {
		rowReduction = 100 * (1 - float64(o.Stats.RowsTransferred)/float64(n.Stats.RowsTransferred))
	}
	// The benchmark response contains summaries, not repeated full datasets.
	n.Rows = []model.Observation{}
	o.Rows = []model.Observation{}
	writeJSON(w, 200, map[string]any{"naive": n, "optimized": o, "same_results": same, "trials": 3, "speedup": speedup, "transfer_reduction_pct": reduction, "row_reduction_pct": rowReduction, "note": "Median of 3 paired, alternating, cache-bypassed trials after warm-up. Transfers are measured JSON body bytes. Configurable injected per-source latency is included (demo defaults: 40/70/90 ms); this is a controlled teaching experiment, not a production performance guarantee."})
}

func (s *Server) findCity(v string) (model.City, bool) {
	for _, c := range s.Engine.Cities() {
		if strings.EqualFold(c.ID, v) || strings.EqualFold(c.Name, v) {
			return c, true
		}
	}
	return model.City{}, false
}

func (s *Server) forecast(w http.ResponseWriter, r *http.Request) {
	city, ok := s.findCity(strings.TrimSpace(r.URL.Query().Get("city")))
	if !ok {
		writeError(w, 400, "select a stored city; save a worldwide city's history first if it is not yet in the database")
		return
	}
	h, e := parseInt(r.URL.Query().Get("hours"), 24, 1, 48)
	if e != nil {
		writeError(w, 400, e.Error())
		return
	}
	// Each source owns its dataset period. An imported city can be older than the
	// newest fixture elsewhere, so locate this city's actual last observation.
	anchor := time.Time{}
	for _, health := range s.Engine.Health(r.Context()) {
		if latest := health.LatestByCity[city.ID]; latest.After(anchor) {
			anchor = latest
		}
	}
	if anchor.IsZero() {
		anchor = s.DatasetEnd(r.Context())
	}
	if raw := r.URL.Query().Get("until"); raw != "" {
		until, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(w, 400, "until must be an RFC3339 UTC timestamp")
			return
		}
		if until.Before(anchor) {
			anchor = until.UTC()
		}
	}
	q := model.Query{City: city.ID, Since: anchor.Add(-71 * time.Hour), Until: anchor}
	result := s.Engine.Query(r.Context(), q, "optimized", true)
	if len(result.Rows) == 0 && result.Stats.Partial {
		writeError(w, 503, "weather history is unavailable; restore the relevant source and retry")
		return
	}
	f, e := forecast.Build(city, result.Rows, h)
	if e != nil {
		writeError(w, 422, e.Error())
		return
	}
	if result.Stats.Partial {
		f.Note += " WARNING: at least one source failed; this forecast may use stale cached observations."
	}
	writeJSON(w, 200, f)
}

func (s *Server) patterns(w http.ResponseWriter, r *http.Request) {
	anchor := s.DatasetEnd(r.Context())
	q := model.Query{Since: anchor.Add(-71 * time.Hour), Until: anchor}
	result := s.Engine.Query(r.Context(), q, "optimized", true)
	writeJSON(w, 200, map[string]any{"regions": forecast.Regions(result.Rows, anchor), "stats": result.Stats, "warnings": result.Warnings, "dataset_end": anchor, "note": "Sampled-city summaries for the final 24 stored hours, separated by synthetic or external origin. Observed trends compare the preceding 24 hours. Predicted means aggregate eligible cities' next 24 hours from the educational seasonal baseline. Forecasts require history ending at the displayed dataset time; each city has equal weight. These are not area-weighted global temperatures or climate projections."})
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	q, strategy, e := s.parseQuery(r)
	if e != nil {
		writeError(w, 400, e.Error())
		return
	}
	result := s.Engine.Query(r.Context(), q, strategy, true)
	if result.Stats.Partial {
		writeError(w, 503, "CSV export requires all relevant sources. Restore sources and retry so the file cannot silently omit data.")
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=weather-observations.csv")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"city", "country", "country_code", "continent", "observed_at_utc", "temperature_c", "humidity_pct", "wind_kmh", "precip_mm", "source_id", "quality", "is_synthetic", "provenance"})
	f := func(n float64) string { return strconv.FormatFloat(n, 'f', 3, 64) }
	for _, o := range result.Rows {
		_ = cw.Write([]string{o.City, o.Country, o.CountryCode, o.Continent, o.ObservedAt.UTC().Format(time.RFC3339), f(o.TemperatureC), f(o.HumidityPct), f(o.WindKmh), f(o.PrecipMM), o.SourceID, f(o.Quality), strconv.FormatBool(o.IsSynthetic), o.Provenance})
	}
	cw.Flush()
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) < 2 || len([]rune(q)) > 160 {
		writeError(w, 400, "enter at least two characters for a city search")
		return
	}
	country := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("country")))
	if country != "" && !validCountry(country) {
		writeError(w, 400, "select a recognized country or territory code")
		return
	}
	count, e := parseInt(r.URL.Query().Get("count"), 25, 1, 100)
	if e != nil {
		writeError(w, 400, "count must be from 1 to 100")
		return
	}
	locations, e := s.Live.SearchFiltered(r.Context(), q, country, count)
	if e != nil {
		writeError(w, 502, e.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"results": locations, "provider": "Open-Meteo / GeoNames", "country": country, "limit": count, "coverage_note": "Worldwide place-name search; results are provider matches, not an exhaustive list of every settlement. Use coordinates when a place name is missing."})
}

func (s *Server) liveForecast(w http.ResponseWriter, r *http.Request) {
	lat, e1 := strconv.ParseFloat(r.URL.Query().Get("latitude"), 64)
	lon, e2 := strconv.ParseFloat(r.URL.Query().Get("longitude"), 64)
	if e1 != nil || e2 != nil || math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lat, 0) || math.IsInf(lon, 0) || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
		writeError(w, 400, "provide valid latitude (-90..90) and longitude (-180..180)")
		return
	}
	f, e := s.Live.Forecast(r.Context(), lat, lon)
	if e != nil {
		writeError(w, 502, e.Error())
		return
	}
	writeJSON(w, 200, f)
}
