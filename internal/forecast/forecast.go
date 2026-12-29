// Package forecast supplies an explainable educational temperature baseline.
// This is not numerical weather prediction and has no operational validation.
package forecast

import (
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"globalweather/internal/model"
)

type Point struct {
	Time         time.Time `json:"time"`
	TemperatureC float64   `json:"temperature_c"`
	LowC         float64   `json:"low_c"`
	HighC        float64   `json:"high_c"`
}
type Metrics struct {
	HistoryPoints int     `json:"history_points"`
	BacktestMAEC  float64 `json:"backtest_mae_c"`
	BacktestRMSEC float64 `json:"backtest_rmse_c"`
	HoldoutHours  int     `json:"holdout_hours"`
}
type Result struct {
	City         model.City          `json:"city"`
	Method       string              `json:"method"`
	Kind         string              `json:"kind"`
	Points       []Point             `json:"points"`
	History      []model.Observation `json:"history"`
	Metrics      Metrics             `json:"metrics"`
	TrendCPerDay float64             `json:"trend_c_per_day"`
	Note         string              `json:"note"`
	DataEnd      time.Time           `json:"data_end"`
	DataOrigin   string              `json:"data_origin"`
	IsSynthetic  bool                `json:"is_synthetic"`
	Provenance   []string            `json:"provenance"`
}

func drift(history []model.Observation) float64 {
	start := len(history) - 24
	if start < 24 {
		start = 24
	}
	sum := 0.0
	n := 0
	for i := start; i < len(history); i++ {
		sum += history[i].TemperatureC - history[i-24].TemperatureC
		n++
	}
	if n == 0 {
		return 0
	}
	return math.Max(-3, math.Min(3, sum/float64(n)))
}
func predict(history []model.Observation, h int) float64 {
	base := history[len(history)-24+(h-1)%24].TemperatureC
	return base + drift(history)*float64((h-1)/24+1)
}

func Build(city model.City, observations []model.Observation, hours int) (Result, error) {
	if hours < 1 || hours > 48 {
		return Result{}, errors.New("forecast hours must be from 1 to 48")
	}
	history := []model.Observation{}
	for _, o := range observations {
		if o.CityID == city.ID {
			history = append(history, o)
		}
	}
	sort.Slice(history, func(i, j int) bool { return history[i].ObservedAt.Before(history[j].ObservedAt) })
	if len(history) < 48 {
		return Result{}, errors.New("at least 48 consecutive hourly observations are required")
	}
	isSynthetic := history[0].IsSynthetic
	provenance := map[string]bool{}
	for _, o := range history {
		if o.IsSynthetic != isSynthetic {
			return Result{}, errors.New("forecast history mixes synthetic fixtures and external observations; import a complete single-origin history before forecasting")
		}
		if o.ObservedAt.IsZero() || math.IsNaN(o.TemperatureC) || math.IsInf(o.TemperatureC, 0) {
			return Result{}, errors.New("forecast history contains an invalid timestamp or temperature")
		}
		if p := strings.TrimSpace(o.Provenance); p != "" {
			provenance[p] = true
		}
	}
	for i := 1; i < len(history); i++ {
		if history[i].ObservedAt.Sub(history[i-1].ObservedAt) != time.Hour {
			return Result{}, errors.New("forecast needs consecutive hourly data; history contains a gap or duplicate")
		}
	}
	train := history[:len(history)-24]
	heldout := history[len(history)-24:]
	mae, mse := 0.0, 0.0
	for i, o := range heldout {
		delta := predict(train, i+1) - o.TemperatureC
		mae += math.Abs(delta)
		mse += delta * delta
	}
	mae /= 24
	rmse := math.Sqrt(mse / 24)
	end := history[len(history)-1].ObservedAt
	r := Result{City: city, Method: "24-hour seasonal baseline with bounded daily drift", Kind: "educational", History: history, Points: []Point{}, Metrics: Metrics{len(history), mae, rmse, 24}, TrendCPerDay: drift(history), DataEnd: end,
		IsSynthetic: isSynthetic, DataOrigin: "external", Provenance: []string{},
		Note: "Educational prediction from externally imported observations; their provenance and reliability are the data owner's responsibility. The last 24 hours are held out for backtesting; this score does not establish operational forecasting accuracy. Bands are heuristic and are not calibrated confidence intervals. Forecast timestamps follow this city's stored final hour."}
	if isSynthetic {
		r.DataOrigin = "synthetic"
		r.Note = "Educational prediction from synthetic sample observations. The last 24 hours are held out for backtesting; this score does not establish real-world accuracy. Bands are heuristic and are not calibrated confidence intervals. Forecast timestamps follow this city's stored final hour."
	}
	for p := range provenance {
		r.Provenance = append(r.Provenance, p)
	}
	sort.Strings(r.Provenance)
	for h := 1; h <= hours; h++ {
		p := predict(history, h)
		band := math.Max(0.5, 1.96*rmse) * math.Sqrt(1+float64(h)/24)
		r.Points = append(r.Points, Point{end.Add(time.Duration(h) * time.Hour), p, p - band, p + band})
	}
	return r, nil
}

type Region struct {
	Continent                 string   `json:"continent"`
	DataOrigin                string   `json:"data_origin"`
	Cities                    int      `json:"cities"`
	ObservationPoints         int      `json:"observation_points"`
	CompleteCities            int      `json:"complete_cities"`
	TrendCities               int      `json:"trend_cities"`
	MeanTemperatureC          float64  `json:"mean_temperature_c"`
	MeanPrecipMM              float64  `json:"mean_precip_mm"`
	TrendCPerDay              float64  `json:"trend_c_per_day"`
	PredictedMeanTemperatureC *float64 `json:"predicted_mean_temperature_c"`
	PredictedChangeC          *float64 `json:"predicted_change_c"`
	ForecastCities            int      `json:"forecast_cities"`
}

// Regions weights sampled cities equally within each continent/data-origin group.
// Synthetic fixtures are never averaged together with imported observations.
// Trends require two complete daily windows; forecasts must start at the common
// requested dataset end rather than at an older city's last available record.
func Regions(rows []model.Observation, end time.Time) []Region {
	type sums struct {
		city, region, origin string
		temp, rain, prior    float64
		n, np                int
	}
	cities := map[string]*sums{}
	history := map[string][]model.Observation{}
	keyFor := func(o model.Observation) (string, string) {
		origin := "external"
		if o.IsSynthetic {
			origin = "synthetic"
		}
		return o.CityID + "|" + origin, origin
	}
	for _, o := range rows {
		if !o.ObservedAt.After(end) {
			key, _ := keyFor(o)
			history[key] = append(history[key], o)
		}
	}
	completeWindow := func(records []model.Observation, last time.Time) bool {
		present := map[time.Time]bool{}
		for _, o := range records {
			present[o.ObservedAt.UTC()] = true
		}
		for h := 0; h < 24; h++ {
			if !present[last.Add(-time.Duration(h)*time.Hour).UTC()] {
				return false
			}
		}
		return true
	}
	for _, o := range rows {
		if o.ObservedAt.After(end) || !o.ObservedAt.After(end.Add(-48*time.Hour)) {
			continue
		}
		key, origin := keyFor(o)
		c := cities[key]
		if c == nil {
			c = &sums{city: o.CityID, region: o.Continent, origin: origin}
			cities[key] = c
		}
		if o.ObservedAt.After(end.Add(-24 * time.Hour)) {
			c.temp += o.TemperatureC
			c.rain += o.PrecipMM
			c.n++
		} else {
			c.prior += o.TemperatureC
			c.np++
		}
	}
	type acc struct {
		r                   Region
		predictionSum       float64
		predictionChangeSum float64
	}
	groups := map[string]*acc{}
	for key, c := range cities {
		if c.n == 0 {
			continue
		}
		groupKey := c.region + "|" + c.origin
		g := groups[groupKey]
		if g == nil {
			g = &acc{r: Region{Continent: c.region, DataOrigin: c.origin}}
			groups[groupKey] = g
		}
		g.r.Cities++
		g.r.ObservationPoints += c.n
		currentComplete := c.n == 24 && completeWindow(history[key], end)
		priorComplete := c.np == 24 && completeWindow(history[key], end.Add(-24*time.Hour))
		if currentComplete {
			g.r.CompleteCities++
		}
		g.r.MeanTemperatureC += c.temp / float64(c.n)
		g.r.MeanPrecipMM += c.rain / float64(c.n)
		if currentComplete && priorComplete {
			g.r.TrendCPerDay += c.temp/float64(c.n) - c.prior/float64(c.np)
			g.r.TrendCities++
		}
		if f, err := Build(model.City{ID: c.city}, history[key], 24); err == nil && f.DataEnd.Equal(end) {
			mean := 0.0
			for _, p := range f.Points {
				mean += p.TemperatureC
			}
			mean /= float64(len(f.Points))
			g.predictionSum += mean
			g.predictionChangeSum += mean - c.temp/float64(c.n)
			g.r.ForecastCities++
		}
	}
	out := []Region{}
	for _, g := range groups {
		g.r.MeanTemperatureC /= float64(g.r.Cities)
		g.r.MeanPrecipMM /= float64(g.r.Cities)
		if g.r.TrendCities > 0 {
			g.r.TrendCPerDay /= float64(g.r.TrendCities)
		}
		if g.r.ForecastCities > 0 {
			mean := g.predictionSum / float64(g.r.ForecastCities)
			change := g.predictionChangeSum / float64(g.r.ForecastCities)
			g.r.PredictedMeanTemperatureC = &mean
			g.r.PredictedChangeC = &change
		}
		out = append(out, g.r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Continent == out[j].Continent {
			return out[i].DataOrigin < out[j].DataOrigin
		}
		return out[i].Continent < out[j].Continent
	})
	return out
}
