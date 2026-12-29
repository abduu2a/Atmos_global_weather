package live

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestProviderWorldwide is opt-in because live weather depends on external
// availability and changes over time. Deterministic tests use an HTTP mock.
func TestProviderWorldwide(t *testing.T) {
	if os.Getenv("WEATHER_TEST_LIVE") != "1" {
		t.Skip("set WEATHER_TEST_LIVE=1 to exercise actual provider requests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	c := New()
	for _, term := range []struct{ query, country string }{{"Jijiga", "ET"}, {"Thimphu", "BT"}, {"Pristina", "XK"}} {
		locations, err := c.SearchFiltered(ctx, term.query, term.country, 25)
		if err != nil || len(locations) == 0 {
			t.Fatalf("%s search failed: %v", term.query, err)
		}
		for _, loc := range locations {
			if loc.CountryCode != term.country {
				t.Fatal("country filter leaked another country")
			}
		}
		t.Logf("%s/%s: %d provider matches; selected ID%d", term.query, term.country, len(locations), locations[0].ID)
		if term.country != "ET" {
			continue
		}
		loc, err := c.Lookup(ctx, locations[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		f, err := c.Forecast(ctx, loc.Latitude, loc.Longitude)
		if err != nil || f["current"] == nil || f["daily"] == nil || f["fetched_at"] == nil {
			t.Fatalf("current/daily forecast failed: %v", err)
		}
		rows, err := c.History(ctx, loc)
		if err != nil || len(rows) < 48 {
			t.Fatalf("past-hour history failed: %d, %v", len(rows), err)
		}
		t.Logf("History: %d complete external model hours, last=%s", len(rows), rows[len(rows)-1].ObservedAt.Format(time.RFC3339))
	}
}
