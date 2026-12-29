// Package model defines the federation's canonical weather schema.
package model

import "time"

type City struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Country     string  `json:"country"`
	CountryCode string  `json:"country_code"`
	Continent   string  `json:"continent"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
}

type Observation struct {
	CityID       string    `json:"city_id"`
	City         string    `json:"city"`
	Country      string    `json:"country"`
	CountryCode  string    `json:"country_code"`
	Continent    string    `json:"continent"`
	Latitude     float64   `json:"latitude"`
	Longitude    float64   `json:"longitude"`
	ObservedAt   time.Time `json:"observed_at"`
	TemperatureC float64   `json:"temperature_c"`
	HumidityPct  float64   `json:"humidity_pct"`
	WindKmh      float64   `json:"wind_kmh"`
	PrecipMM     float64   `json:"precip_mm"`
	SourceID     string    `json:"source_id"`
	Quality      float64   `json:"quality"`
	IsSynthetic  bool      `json:"is_synthetic"`
	Provenance   string    `json:"provenance"`
}

type Query struct {
	City      string    `json:"city"`
	Country   string    `json:"country"`
	Continent string    `json:"continent"`
	Since     time.Time `json:"since"`
	Until     time.Time `json:"until"`
}

// Scanned is the number of rows fetched from the SQL driver, not a physical
// storage-engine scan count. SQL contains placeholders, never user input.
type SourceResult struct {
	Rows       []Observation `json:"rows"`
	Scanned    int           `json:"scanned"`
	Rejected   int           `json:"rejected"`
	Engine     string        `json:"engine"`
	SourceID   string        `json:"source_id"`
	Pushdown   bool          `json:"pushdown"`
	DurationMS float64       `json:"duration_ms"`
	SQL        string        `json:"sql"`
}
