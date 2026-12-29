package federation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"globalweather/internal/model"
)

func TestHealthAcceptsWorldwideCityTimestampCatalog(t *testing.T) {
	h := Health{ID: "africa", Status: "healthy", LatestByCity: map[string]time.Time{}}
	for i := 0; i < 1500; i++ {
		h.LatestByCity[fmt.Sprintf("geo-%d", i+1)] = time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	}
	body, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) <= 16384 {
		t.Fatal("regression fixture must exceed the old response limit")
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	defer s.Close()
	e := New([]Source{{ID: "africa", URL: s.URL}})
	result := e.Health(context.Background())
	if len(result) != 1 || result[0].Status != "healthy" || len(result[0].LatestByCity) != 1500 {
		t.Fatal("worldwide city timestamps truncated or source incorrectly marked invalid")
	}
}

func TestCommittedIngestionPreventsOldFailuresReopeningCircuit(t *testing.T) {
	e := New([]Source{{ID: "africa", URL: "http://localhost"}})
	e.after("africa", errors.New("old failure"))
	e.RegisterCity("africa", model.City{ID: "geo-123", Name: "Saved city"})
	e.afterRevision("africa", 0, errors.New("older in-flight failure"))
	e.afterRevision("africa", 0, errors.New("second older in-flight failure"))
	if c := e.circuits["africa"]; c != nil && c.failures != 0 {
		t.Fatal("old response overwrote committed-ingest recovery state")
	}
	e.afterRevision("africa", 1, errors.New("new failure"))
	if e.circuits["africa"].failures != 1 {
		t.Fatal("new source failures must still be counted")
	}
}
