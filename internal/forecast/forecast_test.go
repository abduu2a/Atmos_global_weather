package forecast

import (
	"globalweather/internal/model"
	"math"
	"strings"
	"testing"
	"time"
)

func TestSeasonalBacktestAndNoMutation(t *testing.T) {
	c := model.City{ID: "test", Name: "Test"}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []model.Observation{}
	for i := 0; i < 72; i++ {
		rows = append(rows, model.Observation{CityID: "test", ObservedAt: start.Add(time.Duration(i) * time.Hour), TemperatureC: 20 + float64(i%24)/10 + float64(i/24)})
	}
	r, err := Build(c, rows, 24)
	if err != nil {
		t.Fatal(err)
	}
	if r.Metrics.BacktestMAEC > 1e-10 {
		t.Fatalf("seasonal+drift should predict held-out day exactly: %v", r.Metrics)
	}
	if math.Abs(r.Points[0].TemperatureC-23) > 1e-10 {
		t.Fatalf("unexpected first forecast %v", r.Points[0])
	}
	if !r.Points[0].Time.Equal(start.Add(72 * time.Hour)) {
		t.Fatal("forecast timestamp is wrong")
	}
	if rows[0].TemperatureC != 20 {
		t.Fatal("caller data mutated")
	}
	if r.Points[0].HighC <= r.Points[0].LowC {
		t.Fatal("invalid band")
	}
}

func TestHoldoutDoesNotLeakIntoBacktest(t *testing.T) {
	c := model.City{ID: "a"}
	start := time.Now().Truncate(time.Hour)
	rows := []model.Observation{}
	for i := 0; i < 72; i++ {
		v := 10.0
		if i >= 48 {
			v = 30
		}
		rows = append(rows, model.Observation{CityID: "a", ObservedAt: start.Add(time.Duration(i) * time.Hour), TemperatureC: v})
	}
	r, e := Build(c, rows, 12)
	if e != nil {
		t.Fatal(e)
	}
	if math.Abs(r.Metrics.BacktestMAEC-20) > 1e-9 {
		t.Fatalf("backtest must not use holdout to learn drift: got %v", r.Metrics.BacktestMAEC)
	}
}

func TestRejectGapsAndShortHistory(t *testing.T) {
	c := model.City{ID: "a"}
	if _, e := Build(c, nil, 24); e == nil {
		t.Fatal("missing history accepted")
	}
	rows := make([]model.Observation, 48)
	for i := range rows {
		rows[i] = model.Observation{CityID: "a", ObservedAt: time.Unix(int64(i)*3600, 0)}
	}
	rows[30].ObservedAt = rows[30].ObservedAt.Add(10 * time.Minute)
	if _, e := Build(c, rows, 24); e == nil {
		t.Fatal("irregular history accepted")
	}
}

func hourlyHistory(id string, end time.Time, n int, synthetic bool, temperature float64) []model.Observation {
	rows := make([]model.Observation, n)
	for i := range rows {
		rows[i] = model.Observation{CityID: id, Continent: "Africa", ObservedAt: end.Add(-time.Duration(n-1-i) * time.Hour), TemperatureC: temperature, IsSynthetic: synthetic, Provenance: "test fixture"}
	}
	return rows
}

func TestForecastOriginIsExplicitAndMixedHistoryRejected(t *testing.T) {
	end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rows := hourlyHistory("a", end, 72, true, 20)
	r, err := Build(model.City{ID: "a"}, rows, 24)
	if err != nil || r.DataOrigin != "synthetic" || !r.IsSynthetic || len(r.Provenance) != 1 {
		t.Fatalf("synthetic origin not retained: %+v, %v", r, err)
	}
	for i := range rows {
		rows[i].IsSynthetic = false
		rows[i].Provenance = "University station CSV"
	}
	r, err = Build(model.City{ID: "a"}, rows, 24)
	if err != nil || r.DataOrigin != "external" || r.IsSynthetic || strings.Contains(r.Note, "from synthetic") || r.Provenance[0] != "University station CSV" {
		t.Fatalf("external data mislabeled: %+v, %v", r, err)
	}
	rows[10].IsSynthetic = true
	if _, err := Build(model.City{ID: "a"}, rows, 24); err == nil || !strings.Contains(err.Error(), "mixes synthetic") {
		t.Fatal("mixed real/synthetic training accepted")
	}
}

func TestForecastRejectsNonFiniteTemperature(t *testing.T) {
	rows := hourlyHistory("a", time.Now().UTC().Truncate(time.Hour), 48, true, 20)
	rows[0].TemperatureC = math.NaN()
	if _, err := Build(model.City{ID: "a"}, rows, 24); err == nil {
		t.Fatal("invalid temperature reached forecast output")
	}
}

func TestRegionsKeepDataOriginsSeparate(t *testing.T) {
	end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	rows := append(hourlyHistory("external", end, 72, false, 30), hourlyHistory("fixture", end, 72, true, 10)...)
	regions := Regions(rows, end)
	if len(regions) != 2 {
		t.Fatalf("origins were combined: %+v", regions)
	}
	for _, r := range regions {
		want := 10.0
		if r.DataOrigin == "external" {
			want = 30
		}
		if r.MeanTemperatureC != want || r.Cities != 1 || r.CompleteCities != 1 || r.TrendCities != 1 || r.ObservationPoints != 24 || r.ForecastCities != 1 || r.PredictedMeanTemperatureC == nil || *r.PredictedMeanTemperatureC != want {
			t.Fatalf("incorrect per-origin region: %+v", r)
		}
	}
}

func TestRegionsDoNotProjectFromOutdatedOrIncompleteCityWindow(t *testing.T) {
	end := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	// A full city history ends six hours before the requested regional window.
	// Its 24-hour forecast must not be reported as a forecast starting at end.
	rows := hourlyHistory("old", end.Add(-6*time.Hour), 72, false, 20)
	regions := Regions(rows, end)
	if len(regions) != 1 || regions[0].ForecastCities != 0 || regions[0].PredictedMeanTemperatureC != nil || regions[0].CompleteCities != 0 || regions[0].TrendCities != 0 || regions[0].ObservationPoints != 18 {
		t.Fatalf("incomplete window was called complete/current: %+v", regions)
	}
}
