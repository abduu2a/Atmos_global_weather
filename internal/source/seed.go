package source

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"globalweather/internal/catalog"
	"globalweather/internal/model"
)

func (s *Service) placeholders(count int) string {
	values := make([]string, count)
	for i := range values {
		values[i] = s.placeholder(i + 1)
	}
	return strings.Join(values, ",")
}

func (s *Service) seed(ctx context.Context, reference time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	sc := s.schema
	locationSQL := fmt.Sprintf("INSERT INTO %s (%s,%s,%s,%s,%s,%s,%s) VALUES (%s)",
		sc.locations, sc.id, sc.city, sc.country, sc.code, sc.continent, sc.lat, sc.lon, s.placeholders(7))
	if s.config.Engine == "mysql" {
		locationSQL += " ON DUPLICATE KEY UPDATE " + sc.id + "=VALUES(" + sc.id + ")"
	} else {
		locationSQL += " ON CONFLICT (" + sc.id + ") DO NOTHING"
	}
	locations, err := tx.PrepareContext(ctx, locationSQL)
	if err != nil {
		return err
	}
	defer locations.Close()
	obsSQL := fmt.Sprintf("INSERT INTO %s (%s,%s,%s,%s,%s,%s,%s,%s) VALUES (%s)",
		sc.observations, sc.id, sc.observed, sc.temp, sc.humidity, sc.wind, sc.rain, sc.quality, sc.synthetic, s.placeholders(8))
	observations, err := tx.PrepareContext(ctx, obsSQL)
	if err != nil {
		return err
	}
	defer observations.Close()
	cities := catalog.ForSource(s.config.ID)
	for _, city := range cities {
		if _, err := locations.ExecContext(ctx, city.ID, city.Name, city.Country, city.CountryCode, city.Continent, city.Latitude, city.Longitude); err != nil {
			return err
		}
		for hour := -71; hour <= 0; hour++ {
			t := reference.Add(time.Duration(hour) * time.Hour)
			temp, humidity, wind, rain, quality := fixture(city, s.config.ID, t, hour)
			a, b, c, d := denormalize(s.config.ID, temp, humidity, wind, rain)
			var observed any = t.Format(time.RFC3339)
			if sc.epoch {
				observed = t.Unix()
			}
			if _, err := observations.ExecContext(ctx, city.ID, observed, a, b, c, d, quality, 1); err != nil {
				return err
			}
		}
	}
	// A deliberately invalid older row demonstrates range validation without
	// changing the 72-hour valid series used by forecasting and benchmarks.
	if len(cities) > 0 {
		t := reference.Add(-72 * time.Hour)
		a, b, c, d := denormalize(s.config.ID, 200, 999, 10, 0)
		var observed any = t.Format(time.RFC3339)
		if sc.epoch {
			observed = t.Unix()
		}
		if _, err := observations.ExecContext(ctx, cities[0].ID, observed, a, b, c, d, 0.1, 1); err != nil {
			return err
		}
	}
	metadataSQL := "INSERT INTO " + sc.metadata + " (entry_key,entry_value) VALUES (" + s.placeholders(2) + ")"
	if s.config.Engine == "mysql" {
		metadataSQL += " ON DUPLICATE KEY UPDATE entry_value=VALUES(entry_value)"
	} else {
		metadataSQL += " ON CONFLICT (entry_key) DO UPDATE SET entry_value=excluded.entry_value"
	}
	for _, entry := range [][2]string{{"reference_time", reference.Format(time.RFC3339)}, {"dataset_kind", "synthetic"}, {"source_id", s.config.ID}} {
		if _, err := tx.ExecContext(ctx, metadataSQL, entry[0], entry[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func fixture(city model.City, sourceID string, t time.Time, hour int) (float64, float64, float64, float64, float64) {
	hash := 0
	for _, r := range city.ID {
		hash = (hash*31 + int(r)) % 997
	}
	phase := float64(hash%24) * math.Pi / 12
	localHour := float64(t.Hour()) + city.Longitude/15
	base := 29 - math.Abs(city.Latitude)*0.30
	switch city.ID {
	case "addis-ababa":
		base = 18
	case "nairobi":
		base = 21
	case "kigali":
		base = 20
	case "bogota":
		base = 16
	case "mexico-city":
		base = 20
	}
	temperature := base + 4.5*math.Sin((localHour-8)*math.Pi/12) + 0.018*float64(hour) + 0.5*math.Sin(phase)
	humidity := 62 + 17*math.Sin(localHour*math.Pi/12+phase)
	wind := 13 + 7*math.Sin(localHour*math.Pi/18+phase)
	precipitation := 0.0
	if wave := math.Sin(float64(hour)*0.23 + phase); wave > 0.7 {
		precipitation = (wave - 0.7) * 12
	}
	quality := 0.94
	if catalog.PrimarySource(city) != sourceID {
		quality = 0.82
		switch sourceID {
		case "africa":
			temperature += 1.2
		case "eurasia":
			temperature -= 0.9
		case "americas":
			temperature += 0.6
		}
	}
	round := func(v float64) float64 { return math.Round(v*100) / 100 }
	return round(temperature), round(humidity), round(wind), round(precipitation), quality
}

func denormalize(id string, temp, humidity, wind, rain float64) (float64, float64, float64, float64) {
	switch id {
	case "africa":
		return temp, humidity, wind / 3.6, rain
	case "eurasia":
		return temp + 273.15, humidity / 100, wind / 1.852, rain
	case "americas":
		return temp*1.8 + 32, humidity, wind / 1.609344, rain / 25.4
	}
	return math.NaN(), humidity, wind, rain
}
