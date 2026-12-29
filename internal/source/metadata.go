package source

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"globalweather/internal/model"
)

// metadataQuery is implemented by both *sql.DB and *sql.Tx. Reading the snapshot
// inside the ingest transaction avoids reporting an error after a successful
// commit merely because a later health query failed.
type metadataQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type metadataSnapshot struct {
	records, synthetic int
	latest             time.Time
	latestByCity       map[string]time.Time
	cityCounts         map[string]int
	cities             []model.City
}

func (s *Service) readMetadata(ctx context.Context, db metadataQuery) (metadataSnapshot, error) {
	m := metadataSnapshot{latestByCity: map[string]time.Time{}, cityCounts: map[string]int{}, cities: []model.City{}}
	sc := s.schema
	statement := "SELECT " + sc.id + ",COUNT(*),COALESCE(SUM(CASE WHEN " + sc.synthetic + "<>0 THEN 1 ELSE 0 END),0),MAX(" + sc.observed + ") FROM " + sc.observations + " GROUP BY " + sc.id
	rows, err := db.QueryContext(ctx, statement)
	if err != nil {
		return m, err
	}
	for rows.Next() {
		var id, raw string
		var count, synthetic int
		if err := rows.Scan(&id, &count, &synthetic, &raw); err != nil {
			rows.Close()
			return m, err
		}
		stamp, err := parseTime(raw, sc.epoch)
		if err != nil {
			rows.Close()
			return m, fmt.Errorf("stored timestamp for %s: %w", id, err)
		}
		m.records += count
		m.synthetic += synthetic
		m.cityCounts[id] = count
		m.latestByCity[id] = stamp
		if stamp.After(m.latest) {
			m.latest = stamp
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return m, err
	}
	rows.Close()
	statement = "SELECT " + sc.id + "," + sc.city + "," + sc.country + "," + sc.code + "," + sc.continent + "," + sc.lat + "," + sc.lon + " FROM " + sc.locations + " ORDER BY " + sc.id
	rows, err = db.QueryContext(ctx, statement)
	if err != nil {
		return m, err
	}
	defer rows.Close()
	for rows.Next() {
		var c model.City
		if err := rows.Scan(&c.ID, &c.Name, &c.Country, &c.CountryCode, &c.Continent, &c.Latitude, &c.Longitude); err != nil {
			return m, err
		}
		m.cities = append(m.cities, c)
	}
	return m, rows.Err()
}

// Published slices/maps are immutable. Readers can copy the slice or retain a
// map reference while a later transaction publishes a new snapshot.
func (s *Service) publishMetadata(m metadataSnapshot) {
	s.metaMu.Lock()
	defer s.metaMu.Unlock()
	s.recordCount = m.records
	s.syntheticCount = m.synthetic
	s.latest = m.latest
	s.latestByCity = m.latestByCity
	s.storedCities = m.cities
}

func (s *Service) Cities() []model.City {
	s.metaMu.RLock()
	defer s.metaMu.RUnlock()
	return append([]model.City{}, s.storedCities...)
}

func (s *Service) citiesHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "GET required"})
		return
	}
	if s.failure.Load() {
		writeJSON(w, 503, map[string]string{"error": "source unavailable: simulated failure"})
		return
	}
	cities := s.Cities()
	if len(cities) > 10000 {
		writeJSON(w, 503, map[string]string{"error": "source city catalog exceeds the 10,000-city response limit; pagination is required"})
		return
	}
	writeJSON(w, 200, map[string]any{"source_id": s.config.ID, "engine": s.config.Engine, "cities": cities})
}
