package live

import (
	"context"
	"math"
	"testing"
)

func TestRejectInvalidCoordinatesWithoutNetwork(t *testing.T) {
	c := New()
	for _, p := range [][2]float64{{91, 0}, {0, 181}, {math.NaN(), 0}, {0, math.Inf(1)}} {
		if _, e := c.Forecast(context.Background(), p[0], p[1]); e == nil {
			t.Fatalf("invalid coordinate accepted: %v", p)
		}
	}
}
func TestRejectShortSearchWithoutNetwork(t *testing.T) {
	if _, e := New().Search(context.Background(), "a"); e == nil {
		t.Fatal("short search accepted")
	}
}
