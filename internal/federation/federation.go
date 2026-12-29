// Package federation implements a virtual global schema over autonomous sources.
package federation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"globalweather/internal/catalog"
	"globalweather/internal/model"
)

type Source struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Engine     string   `json:"engine"`
	URL        string   `json:"url"`
	Continents []string `json:"continents"`
}

type PlanStep struct {
	SourceID         string   `json:"source_id"`
	Engine           string   `json:"engine"`
	Status           string   `json:"status"`
	Rows             int      `json:"rows"`
	Bytes            int      `json:"bytes"`
	DurationMS       float64  `json:"duration_ms"`
	Error            string   `json:"error,omitempty"`
	PushedPredicates []string `json:"pushed_predicates"`
	CacheHit         bool     `json:"cache_hit"`
	CacheStale       bool     `json:"cache_stale"`
	CacheAgeSeconds  float64  `json:"cache_age_seconds,omitempty"`
	Attempts         int      `json:"attempts"`
	Rejected         int      `json:"rejected"`
	SQL              string   `json:"sql,omitempty"`
}

type Stats struct {
	DurationMS        float64 `json:"duration_ms"`
	SourcesQueried    int     `json:"sources_queried"`
	RowsTransferred   int     `json:"rows_transferred"`
	BytesTransferred  int     `json:"bytes_transferred"`
	RowsReturned      int     `json:"rows_returned"`
	ConflictsResolved int     `json:"conflicts_resolved"`
	CacheHits         int     `json:"cache_hits"`
	RejectedRows      int     `json:"rejected_rows"`
	Partial           bool    `json:"partial"`
}

type Conflict struct {
	City               string    `json:"city"`
	ObservedAt         time.Time `json:"observed_at"`
	ChosenSource       string    `json:"chosen_source"`
	RejectedSources    []string  `json:"rejected_sources"`
	TemperatureSpreadC float64   `json:"temperature_spread_c"`
}

type Result struct {
	Rows        []model.Observation `json:"rows"`
	Stats       Stats               `json:"stats"`
	Plan        []PlanStep          `json:"plan"`
	Warnings    []string            `json:"warnings"`
	Conflicts   []Conflict          `json:"conflicts"`
	GeneratedAt time.Time           `json:"generated_at"`
	Query       model.Query         `json:"query"`
	Strategy    string              `json:"strategy"`
}

type cacheEntry struct {
	result model.SourceResult
	at     time.Time
	forced bool
}
type circuit struct {
	failures  int
	openUntil time.Time
	probing   bool
	lastError string
}

type Engine struct {
	sources      []Source
	client       *http.Client
	mu           sync.Mutex
	cache        map[string]cacheEntry
	circuits     map[string]*circuit
	CacheTTL     time.Duration
	StaleTTL     time.Duration
	Cooldown     time.Duration
	Timeout      time.Duration
	registered   map[string]map[string]model.City
	catalogReady map[string]bool
	revisions    map[string]uint64
}

func New(sources []Source) *Engine {
	return &Engine{sources: append([]Source(nil), sources...), client: &http.Client{}, cache: map[string]cacheEntry{}, circuits: map[string]*circuit{}, CacheTTL: 10 * time.Second, StaleTTL: 5 * time.Minute, Cooldown: 10 * time.Second, Timeout: 3 * time.Second, registered: map[string]map[string]model.City{}, catalogReady: map[string]bool{}, revisions: map[string]uint64{}}
}

func (e *Engine) Sources() []Source { return append([]Source(nil), e.sources...) }

func relevant(s Source, q model.Query) bool {
	// The catalog includes replicated stations, so pruning preserves duplicates.
	cities := catalog.ForSource(s.ID)
	if len(cities) == 0 {
		return true
	} // Unknown external catalogs must not be pruned.
	for _, c := range cities {
		if catalog.Match(c, q) {
			return true
		}
	}
	return false
}

func matches(o model.Observation, q model.Query) bool {
	c := model.City{ID: o.CityID, Name: o.City, Country: o.Country, CountryCode: o.CountryCode, Continent: o.Continent}
	return catalog.Match(c, q) && (q.Since.IsZero() || !o.ObservedAt.Before(q.Since)) && (q.Until.IsZero() || !o.ObservedAt.After(q.Until))
}

func encodedQuery(q model.Query, strategy string) string {
	v := url.Values{"mode": {strategy}}
	if strategy == "optimized" {
		if q.City != "" {
			v.Set("city", q.City)
		}
		if q.Country != "" {
			v.Set("country", q.Country)
		}
		if q.Continent != "" {
			v.Set("continent", q.Continent)
		}
		if !q.Since.IsZero() {
			v.Set("since", q.Since.UTC().Format(time.RFC3339Nano))
		}
		if !q.Until.IsZero() {
			v.Set("until", q.Until.UTC().Format(time.RFC3339Nano))
		}
	}
	return v.Encode()
}

func predicates(q model.Query) []string {
	p := []string{}
	if q.City != "" {
		p = append(p, "city")
	}
	if q.Country != "" {
		p = append(p, "country")
	}
	if q.Continent != "" {
		p = append(p, "continent")
	}
	if !q.Since.IsZero() {
		p = append(p, "since")
	}
	if !q.Until.IsZero() {
		p = append(p, "until")
	}
	return p
}

// Query compares a sequential fetch-all plan with concurrent predicate pushdown.
// useCache=false is for controlled benchmarks: it bypasses both reads and writes.
func (e *Engine) Query(ctx context.Context, q model.Query, strategy string, useCache bool) Result {
	started := time.Now()
	r := Result{Rows: []model.Observation{}, Plan: make([]PlanStep, len(e.sources)), Warnings: []string{}, Conflicts: []Conflict{}, Query: q, Strategy: strategy}
	rows := make([][]model.Observation, len(e.sources))
	work := func(i int, s Source) {
		if strategy == "optimized" && !e.sourceRelevant(s, q) {
			r.Plan[i] = PlanStep{SourceID: s.ID, Engine: s.Engine, Status: "skipped", PushedPredicates: []string{}}
			return
		}
		rows[i], r.Plan[i] = e.fetch(ctx, s, q, strategy, useCache)
	}
	if strategy == "naive" {
		for i, s := range e.sources {
			work(i, s)
		}
	} else {
		var wg sync.WaitGroup
		for i, s := range e.sources {
			wg.Add(1)
			go func(i int, s Source) { defer wg.Done(); work(i, s) }(i, s)
		}
		wg.Wait()
	}
	merged := []model.Observation{}
	for i, p := range r.Plan {
		if p.Attempts > 0 {
			r.Stats.SourcesQueried++
		}
		r.Stats.BytesTransferred += p.Bytes
		if p.Attempts > 0 && p.Status == "ok" {
			r.Stats.RowsTransferred += p.Rows
		}
		if p.CacheHit {
			r.Stats.CacheHits++
		}
		r.Stats.RejectedRows += p.Rejected
		if p.Status == "error" || p.CacheStale {
			r.Stats.Partial = true
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s: %s", p.SourceID, p.Error))
		}
		if p.Rejected > 0 {
			r.Warnings = append(r.Warnings, fmt.Sprintf("%s rejected %d invalid legacy row(s).", p.SourceID, p.Rejected))
		}
		for _, o := range rows[i] {
			if matches(o, q) {
				merged = append(merged, o)
			}
		}
	}
	r.Rows, r.Conflicts, r.Stats.ConflictsResolved = Resolve(merged)
	r.Stats.RowsReturned = len(r.Rows)
	r.Stats.DurationMS = float64(time.Since(started).Microseconds()) / 1000
	r.GeneratedAt = time.Now().UTC()
	return r
}

// Resolve prefers external observations over teaching fixtures, then chooses
// quality followed by source ID for reproducible equal-quality ties.
// Canonical (city_id, observed_at UTC) is the duplicate key, not a raw local row ID.
func Resolve(rows []model.Observation) ([]model.Observation, []Conflict, int) {
	groups := map[string][]model.Observation{}
	for _, o := range rows {
		key := o.CityID + "|" + o.ObservedAt.UTC().Format(time.RFC3339Nano)
		groups[key] = append(groups[key], o)
	}
	result := make([]model.Observation, 0, len(groups))
	conflicts := []Conflict{}
	count := 0
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		g := groups[key]
		sort.SliceStable(g, func(i, j int) bool {
			if g[i].IsSynthetic != g[j].IsSynthetic {
				return !g[i].IsSynthetic
			}
			if g[i].Quality == g[j].Quality {
				return g[i].SourceID < g[j].SourceID
			}
			return g[i].Quality > g[j].Quality
		})
		result = append(result, g[0])
		if len(g) > 1 {
			count += len(g) - 1
			low, high := g[0].TemperatureC, g[0].TemperatureC
			rejected := []string{}
			for _, o := range g[1:] {
				rejected = append(rejected, o.SourceID)
				if o.TemperatureC < low {
					low = o.TemperatureC
				}
				if o.TemperatureC > high {
					high = o.TemperatureC
				}
			}
			if len(conflicts) < 20 {
				conflicts = append(conflicts, Conflict{g[0].City, g[0].ObservedAt, g[0].SourceID, rejected, high - low})
			}
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ObservedAt.Equal(result[j].ObservedAt) {
			return result[i].CityID < result[j].CityID
		}
		return result[i].ObservedAt.After(result[j].ObservedAt)
	})
	return result, conflicts, count
}

func (e *Engine) fetch(ctx context.Context, s Source, q model.Query, strategy string, useCache bool) ([]model.Observation, PlanStep) {
	start := time.Now()
	p := PlanStep{SourceID: s.ID, Engine: s.Engine, Status: "error", PushedPredicates: []string{}}
	if strategy == "optimized" {
		p.PushedPredicates = predicates(q)
	}
	query := encodedQuery(q, strategy)
	key := s.ID + "|" + query
	e.mu.Lock()
	cached, hasCache := e.cache[key]
	revision := e.revisions[s.ID]
	e.mu.Unlock()
	if useCache && hasCache && !cached.forced && time.Since(cached.at) < e.CacheTTL {
		p.Status = "cached"
		p.Rows = len(cached.result.Rows)
		p.CacheHit = true
		p.CacheAgeSeconds = time.Since(cached.at).Seconds()
		p.SQL = cached.result.SQL
		p.Rejected = cached.result.Rejected
		p.DurationMS = float64(time.Since(start).Microseconds()) / 1000
		return cached.result.Rows, p
	}
	err := e.before(s.ID)
	var sr model.SourceResult
	if err == nil {
		for attempt := 0; attempt < 2; attempt++ {
			p.Attempts++
			var n int
			sr, n, err = e.request(ctx, s.URL+"/query?"+query)
			p.Bytes += n
			if err == nil || ctx.Err() != nil {
				break
			}
			if attempt == 0 {
				select {
				case <-ctx.Done():
					err = ctx.Err()
				case <-time.After(50 * time.Millisecond):
				}
			}
		}
		if ctx.Err() != nil {
			// A canceled client request is not evidence that a source is unhealthy.
			e.mu.Lock()
			if c := e.circuits[s.ID]; c != nil && e.revisions[s.ID] == revision {
				c.probing = false
			}
			e.mu.Unlock()
		} else {
			e.afterRevision(s.ID, revision, err)
		}
	}
	p.DurationMS = float64(time.Since(start).Microseconds()) / 1000
	if err != nil {
		p.Error = err.Error()
		if useCache && hasCache && time.Since(cached.at) < e.StaleTTL {
			p.Status = "stale"
			p.CacheHit = true
			p.CacheStale = true
			p.CacheAgeSeconds = time.Since(cached.at).Seconds()
			p.Rows = len(cached.result.Rows)
			p.SQL = cached.result.SQL
			p.Rejected = cached.result.Rejected
			p.Error = "Using a previously cached response; " + p.Error
			return cached.result.Rows, p
		}
		return nil, p
	}
	p.Status = "ok"
	p.Rows = len(sr.Rows)
	p.Rejected = sr.Rejected
	p.Engine = sr.Engine
	p.SQL = sr.SQL
	if useCache {
		e.mu.Lock()
		if len(e.cache) >= 256 {
			for k, c := range e.cache {
				if time.Since(c.at) > e.StaleTTL {
					delete(e.cache, k)
				}
			}
			if len(e.cache) >= 256 {
				for k := range e.cache {
					delete(e.cache, k)
					break
				}
			}
		}
		// An ingestion may finish while this older query is in flight. Never
		// repopulate the cleared cache with a pre-ingestion response.
		if e.revisions[s.ID] == revision {
			e.cache[key] = cacheEntry{result: sr, at: time.Now()}
		}
		e.mu.Unlock()
	}
	return sr.Rows, p
}

func (e *Engine) request(ctx context.Context, endpoint string) (model.SourceResult, int, error) {
	ctx, cancel := context.WithTimeout(ctx, e.Timeout)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return model.SourceResult{}, 0, err
	}
	resp, err := e.client.Do(r)
	if err != nil {
		return model.SourceResult{}, 0, err
	}
	defer resp.Body.Close()
	const max = 8 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return model.SourceResult{}, len(b), err
	}
	if len(b) > max {
		return model.SourceResult{}, len(b), errors.New("source response exceeds 8 MiB limit")
	}
	if resp.StatusCode != http.StatusOK {
		return model.SourceResult{}, len(b), fmt.Errorf("source returned HTTP %d", resp.StatusCode)
	}
	var sr model.SourceResult
	if err = json.Unmarshal(b, &sr); err != nil {
		return sr, len(b), fmt.Errorf("invalid source JSON: %w", err)
	}
	return sr, len(b), nil
}

func (e *Engine) before(id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.circuits[id]
	if c == nil {
		c = &circuit{}
		e.circuits[id] = c
	}
	if time.Now().Before(c.openUntil) {
		return errors.New("circuit open; waiting for recovery cooldown")
	}
	if c.failures >= 2 {
		if c.probing {
			return errors.New("recovery probe already in progress")
		}
		c.probing = true
	}
	return nil
}
func (e *Engine) after(id string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.afterLocked(id, err)
}

func (e *Engine) afterRevision(id string, revision uint64, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.revisions[id] != revision {
		return
	}
	e.afterLocked(id, err)
}

func (e *Engine) afterLocked(id string, err error) {
	c := e.circuits[id]
	if c == nil {
		c = &circuit{}
		e.circuits[id] = c
	}
	c.probing = false
	if err == nil {
		c.failures = 0
		c.openUntil = time.Time{}
		c.lastError = ""
		return
	}
	c.failures++
	c.lastError = err.Error()
	if c.failures >= 2 {
		c.openUntil = time.Now().Add(e.Cooldown)
	}
}

type Health struct {
	ID                   string               `json:"id"`
	Name                 string               `json:"name"`
	Engine               string               `json:"engine"`
	Status               string               `json:"status"`
	LatencyMS            int                  `json:"latency_ms"`
	FailureEnabled       bool                 `json:"failure_enabled"`
	CircuitState         string               `json:"circuit_state"`
	LastError            string               `json:"last_error"`
	RecordCount          int                  `json:"record_count"`
	LatestObservedAt     time.Time            `json:"latest_observed_at"`
	DataKind             string               `json:"data_kind"`
	SyntheticRecordCount int                  `json:"synthetic_record_count"`
	ExternalRecordCount  int                  `json:"external_record_count"`
	LatestByCity         map[string]time.Time `json:"latest_by_city"`
}

func (e *Engine) Health(ctx context.Context) []Health {
	out := make([]Health, len(e.sources))
	var wg sync.WaitGroup
	for i, s := range e.sources {
		wg.Add(1)
		go func(i int, s Source) {
			defer wg.Done()
			h := Health{ID: s.ID, Name: s.Name, Engine: s.Engine, Status: "unavailable", CircuitState: "closed"}
			cctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			defer cancel()
			req, _ := http.NewRequestWithContext(cctx, http.MethodGet, s.URL+"/health", nil)
			resp, err := e.client.Do(req)
			if err == nil {
				const healthLimit = 2 << 20
				body, decodeErr := io.ReadAll(io.LimitReader(resp.Body, healthLimit+1))
				if decodeErr == nil && len(body) > healthLimit {
					decodeErr = errors.New("source health response exceeds 2 MiB")
				}
				if decodeErr == nil {
					decodeErr = json.Unmarshal(body, &h)
				}
				if decodeErr != nil {
					h.Status = "invalid response"
					h.LastError = decodeErr.Error()
				}
				resp.Body.Close()
				if resp.StatusCode != 200 && h.Status == "ok" {
					h.Status = "unavailable"
				}
			} else {
				h.LastError = err.Error()
			}
			h.ID = s.ID
			h.Name = s.Name
			e.mu.Lock()
			c := e.circuits[s.ID]
			if c != nil {
				if time.Now().Before(c.openUntil) {
					h.CircuitState = "open"
				} else if c.failures >= 2 {
					h.CircuitState = "half-open"
				}
				if c.lastError != "" {
					h.LastError = c.lastError
				}
			}
			e.mu.Unlock()
			out[i] = h
		}(i, s)
	}
	wg.Wait()
	return out
}

func (e *Engine) ToggleFailure(ctx context.Context, id, token string, enabled bool) error {
	var src *Source
	for i := range e.sources {
		if e.sources[i].ID == id {
			src = &e.sources[i]
			break
		}
	}
	if src == nil {
		return errors.New("unknown source")
	}
	b, _ := json.Marshal(map[string]bool{"enabled": enabled})
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, src.URL+"/admin/failure", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Admin-Token", token)
	resp, err := e.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("source rejected failure control (HTTP %d)", resp.StatusCode)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.circuits, id)
	for key, c := range e.cache {
		if strings.HasPrefix(key, id+"|") {
			if enabled {
				c.forced = true
				e.cache[key] = c
			} else {
				delete(e.cache, key)
			}
		}
	}
	return nil
}

func Equal(a, b []model.Observation) bool {
	aa, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	return bytes.Equal(aa, bb)
}
