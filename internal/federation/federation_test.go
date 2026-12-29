package federation

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"globalweather/internal/model"
	"globalweather/internal/source"
)

func testEngine(t *testing.T) (*Engine, time.Time) {
	t.Helper()
	reference := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	sources := []Source{}
	for _, id := range []string{"africa", "eurasia", "americas"} {
		s, err := source.New(source.Config{ID: id, Engine: "sqlite", DSN: filepath.Join(t.TempDir(), id+".db"), ReferenceTime: reference, AllowFailure: true, AdminToken: "test-token"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		h := httptest.NewServer(s.Handler())
		t.Cleanup(h.Close)
		sources = append(sources, Source{ID: id, Name: id, Engine: "sqlite", URL: h.URL})
	}
	return New(sources), reference
}

func TestPlanEquivalencePruningAndConflicts(t *testing.T) {
	e, end := testEngine(t)
	for _, c := range []struct {
		city           string
		sources, count int
	}{{"dire-dawa", 1, 24}, {"london", 3, 24}, {"cairo", 2, 24}, {"sydney", 2, 24}, {"tokyo", 1, 24}, {"", 3, 46 * 24}} {
		q := model.Query{City: c.city, Since: end.Add(-23 * time.Hour), Until: end}
		n := e.Query(context.Background(), q, "naive", false)
		o := e.Query(context.Background(), q, "optimized", false)
		if !Equal(n.Rows, o.Rows) {
			t.Fatalf("plans differ for %q", c.city)
		}
		if o.Stats.SourcesQueried != c.sources {
			t.Fatalf("pruning %s: got %d", c.city, o.Stats.SourcesQueried)
		}
		if len(o.Rows) != c.count {
			t.Fatalf("row count %s: got %d", c.city, len(o.Rows))
		}
		if o.Stats.RowsTransferred >= n.Stats.RowsTransferred {
			t.Fatalf("pushdown did not reduce transfers for %s", c.city)
		}
		if c.city == "london" && o.Stats.ConflictsResolved != 48 {
			t.Fatalf("expected 2 discarded replicas per hour: %+v", o.Stats)
		}
	}
}

func TestSourceFailureStaleFallbackAndRecovery(t *testing.T) {
	e, end := testEngine(t)
	q := model.Query{City: "dire-dawa", Since: end.Add(-23 * time.Hour), Until: end}
	first := e.Query(context.Background(), q, "optimized", true)
	if len(first.Rows) != 24 {
		t.Fatal("prime failed")
	}
	if err := e.ToggleFailure(context.Background(), "africa", "test-token", true); err != nil {
		t.Fatal(err)
	}
	broken := e.Query(context.Background(), q, "optimized", true)
	if !broken.Stats.Partial || len(broken.Rows) != 24 || !broken.Plan[0].CacheStale {
		t.Fatalf("stale fallback missing: %+v", broken.Stats)
	}
	if err := e.ToggleFailure(context.Background(), "africa", "test-token", false); err != nil {
		t.Fatal(err)
	}
	healed := e.Query(context.Background(), q, "optimized", true)
	if healed.Stats.Partial || healed.Plan[0].CacheHit || !Equal(first.Rows, healed.Rows) {
		t.Fatal("recovery should fetch current source and preserve result")
	}
}

func TestFailureCannotRejuvenateExpiredCache(t *testing.T) {
	e, end := testEngine(t)
	q := model.Query{City: "dire-dawa", Since: end.Add(-23 * time.Hour), Until: end}
	e.Query(context.Background(), q, "optimized", true)
	e.mu.Lock()
	for k, c := range e.cache {
		c.at = time.Now().Add(-10 * time.Minute)
		e.cache[k] = c
	}
	e.mu.Unlock()
	if err := e.ToggleFailure(context.Background(), "africa", "test-token", true); err != nil {
		t.Fatal(err)
	}
	r := e.Query(context.Background(), q, "optimized", true)
	if len(r.Rows) != 0 || !r.Stats.Partial {
		t.Fatal("expired cached rows must not be reused")
	}
}

func TestTotalOutageNoFabricatedRowsAndCircuit(t *testing.T) {
	e, end := testEngine(t)
	q := model.Query{City: "dire-dawa", Since: end.Add(-time.Hour), Until: end}
	if err := e.ToggleFailure(context.Background(), "africa", "test-token", true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		r := e.Query(context.Background(), q, "optimized", true)
		if !r.Stats.Partial || len(r.Rows) != 0 {
			t.Fatal("outage fabricated or hid data")
		}
	}
	r := e.Query(context.Background(), q, "optimized", true)
	if r.Plan[0].Attempts != 0 || r.Plan[0].Status != "error" {
		t.Fatal("circuit failed to open")
	}
}

func TestResolveDeterministicQualityWinner(t *testing.T) {
	now := time.Now()
	a := model.Observation{CityID: "x", ObservedAt: now, SourceID: "z", Quality: .9, TemperatureC: 20}
	b := a
	b.SourceID = "a"
	b.TemperatureC = 21
	r, _, n := Resolve([]model.Observation{a, b})
	if n != 1 || r[0].SourceID != "a" {
		t.Fatal("tie must resolve by source ID")
	}
	a.Quality = 1
	r, _, _ = Resolve([]model.Observation{b, a})
	if r[0].SourceID != "z" {
		t.Fatal("quality must take precedence")
	}
}

func TestCachedRejectionWarningRetained(t *testing.T) {
	e, end := testEngine(t)
	q := model.Query{Until: end}
	a := e.Query(context.Background(), q, "naive", true)
	b := e.Query(context.Background(), q, "naive", true)
	if a.Stats.RejectedRows != 3 || b.Stats.RejectedRows != 3 || b.Stats.CacheHits != 3 {
		t.Fatalf("cached quality warnings lost: %+v %+v", a.Stats, b.Stats)
	}
}

func TestExternalObservationWinsOverSyntheticReplica(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	fixture := model.Observation{CityID: "london", ObservedAt: now, SourceID: "africa", Quality: 1, TemperatureC: 20, IsSynthetic: true, Provenance: "synthetic teaching fixture"}
	external := fixture
	external.SourceID = "eurasia"
	external.Quality = .75
	external.IsSynthetic = false
	external.Provenance = "station export"
	external.TemperatureC = 9
	for _, rows := range [][]model.Observation{{fixture, external}, {external, fixture}} {
		r, conflicts, discarded := Resolve(rows)
		if len(r) != 1 || r[0].IsSynthetic || r[0].Provenance != "station export" || r[0].TemperatureC != 9 || discarded != 1 || conflicts[0].ChosenSource != "eurasia" {
			t.Fatalf("fixture displaced external observation: %+v", r)
		}
	}
}

func TestClientCancellationDoesNotOpenSourceCircuit(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer h.Close()
	e := New([]Source{{ID: "africa", Engine: "sqlite", URL: h.URL}})
	for i := 0; i < 2; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Millisecond)
		e.Query(ctx, model.Query{}, "optimized", false)
		cancel()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	c := e.circuits["africa"]
	if c != nil && (c.failures != 0 || c.probing || !c.openUntil.IsZero()) {
		t.Fatal("client cancellation must not trip the source circuit")
	}
}
