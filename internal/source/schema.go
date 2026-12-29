package source

import "fmt"

// Mapping describes one legacy-to-canonical schema conversion used by adapters.
type Mapping struct {
	SourceID   string `json:"source_id"`
	Table      string `json:"table"`
	Field      string `json:"field"`
	Canonical  string `json:"canonical"`
	Conversion string `json:"conversion"`
}

func Mappings() []Mapping {
	return []Mapping{
		{"africa", "station", "station_id / city_name / country_code", "city_id / city / country_code", "Canonical station identifiers and ISO 3166-1 alpha-2 country codes"},
		{"africa", "met_observation", "observed_utc", "observed_at", "RFC3339 UTC timestamp"},
		{"africa", "met_observation", "air_c", "temperature_c", "Already Celsius"},
		{"africa", "met_observation", "humidity_pct", "humidity_pct", "Already percent"},
		{"africa", "met_observation", "wind_ms", "wind_kmh", "metres/second × 3.6"},
		{"africa", "met_observation", "rain_mm", "precip_mm", "Already millimetres"},
		{"eurasia", "legacy_site", "site_code / municipality / iso2", "city_id / city / country_code", "Local names mapped to canonical attributes"},
		{"eurasia", "legacy_reading", "epoch_s", "observed_at", "Unix seconds → RFC3339 UTC"},
		{"eurasia", "legacy_reading", "temperature_k", "temperature_c", "Kelvin − 273.15"},
		{"eurasia", "legacy_reading", "humidity_fraction", "humidity_pct", "Fraction × 100"},
		{"eurasia", "legacy_reading", "wind_knots", "wind_kmh", "Knots × 1.852"},
		{"eurasia", "legacy_reading", "precipitation_mm", "precip_mm", "Already millimetres"},
		{"americas", "wx_location", "loc_key / place_name / country_iso", "city_id / city / country_code", "Local names mapped to canonical attributes"},
		{"americas", "wx_report", "valid_utc", "observed_at", "RFC3339 UTC timestamp"},
		{"americas", "wx_report", "temp_f", "temperature_c", "(Fahrenheit − 32) / 1.8"},
		{"americas", "wx_report", "rel_humidity", "humidity_pct", "Already percent"},
		{"americas", "wx_report", "wind_mph", "wind_kmh", "Miles/hour × 1.609344"},
		{"americas", "wx_report", "rain_inches", "precip_mm", "Inches × 25.4"},
	}
}

type schema struct {
	locations, observations, metadata                        string
	id, city, country, code, continent, lat, lon             string
	observed, temp, humidity, wind, rain, quality, synthetic string
	epoch                                                    bool
}

func schemaFor(id string) (schema, error) {
	switch id {
	case "africa":
		return schema{
			locations: "station", observations: "met_observation", id: "station_id", city: "city_name", country: "country_name", code: "country_code", continent: "continent", lat: "latitude", lon: "longitude", observed: "observed_utc", temp: "air_c", humidity: "humidity_pct", wind: "wind_ms", rain: "rain_mm", quality: "quality_score", synthetic: "is_synthetic",
		}, nil
	case "eurasia":
		return schema{
			locations: "legacy_site", observations: "legacy_reading", id: "site_code", city: "municipality", country: "nation", code: "iso2", continent: "region", lat: "lat", lon: "lon", observed: "epoch_s", temp: "temperature_k", humidity: "humidity_fraction", wind: "wind_knots", rain: "precipitation_mm", quality: "reliability", synthetic: "simulated", epoch: true,
		}, nil
	case "americas":
		return schema{
			locations: "wx_location", observations: "wx_report", id: "loc_key", city: "place_name", country: "country_label", code: "country_iso", continent: "world_region", lat: "lat_deg", lon: "lon_deg", observed: "valid_utc", temp: "temp_f", humidity: "rel_humidity", wind: "wind_mph", rain: "rain_inches", quality: "qc_rating", synthetic: "simulated",
		}, nil
	}
	return schema{}, fmt.Errorf("unknown source %q; use africa, eurasia or americas", id)
}

func (s schema) createStatements() []string {
	timeType := "VARCHAR(40)"
	if s.epoch {
		timeType = "BIGINT"
	}
	return []string{
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
   %s VARCHAR(64) PRIMARY KEY, %s VARCHAR(100) NOT NULL, %s VARCHAR(100) NOT NULL,
   %s VARCHAR(2) NOT NULL, %s VARCHAR(32) NOT NULL, %s DOUBLE PRECISION NOT NULL, %s DOUBLE PRECISION NOT NULL
  )`, s.locations, s.id, s.city, s.country, s.code, s.continent, s.lat, s.lon),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (
   %s VARCHAR(64) NOT NULL, %s %s NOT NULL, %s DOUBLE PRECISION NOT NULL,
   %s DOUBLE PRECISION NOT NULL, %s DOUBLE PRECISION NOT NULL, %s DOUBLE PRECISION NOT NULL,
   %s DOUBLE PRECISION NOT NULL, %s SMALLINT NOT NULL,
   data_provenance VARCHAR(500) NOT NULL DEFAULT '',
   PRIMARY KEY (%s,%s), FOREIGN KEY (%s) REFERENCES %s(%s)
  )`, s.observations, s.id, s.observed, timeType, s.temp, s.humidity, s.wind, s.rain, s.quality, s.synthetic, s.id, s.observed, s.id, s.locations, s.id),
		fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %s (entry_key VARCHAR(64) PRIMARY KEY, entry_value VARCHAR(128) NOT NULL)`, s.metadata),
	}
}
