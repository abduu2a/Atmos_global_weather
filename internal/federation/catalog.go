package federation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"globalweather/internal/catalog"
	"globalweather/internal/model"
)

// CatalogResult describes locations actually registered in each independent
// source. Fallback metadata is never represented as fetched weather data.
type CatalogResult struct {
	Cities   []model.City `json:"cities"`
	Warnings []string     `json:"warnings"`
}

// RefreshCatalog discovers dynamically saved worldwide locations on restart.
// Failed sources preserve prior routing knowledge and report a warning.
func (e *Engine) RefreshCatalog(ctx context.Context) CatalogResult {
	var wg sync.WaitGroup
	warnings := make([]string, len(e.sources))
	for i, src := range e.sources {
		wg.Add(1)
		go func(i int, src Source) {
			defer wg.Done()
			e.mu.Lock()
			revision := e.revisions[src.ID]
			e.mu.Unlock()
			cities, err := e.readCities(ctx, src)
			if err != nil {
				warnings[i] = fmt.Sprintf("%s city catalog unavailable: %v", src.ID, err)
				return
			}
			entries := map[string]model.City{}
			for _, city := range cities {
				if city.ID == "" || city.Name == "" {
					warnings[i] = src.ID + " returned an invalid city catalog"
					return
				}
				entries[city.ID] = city
			}
			e.mu.Lock()
			defer e.mu.Unlock()
			if revision != e.revisions[src.ID] {
				// Preserve a location registered while this metadata request ran.
				for id, city := range e.registered[src.ID] {
					entries[id] = city
				}
			}
			e.registered[src.ID] = entries
			e.catalogReady[src.ID] = true
		}(i, src)
	}
	wg.Wait()
	result := CatalogResult{Cities: e.Cities(), Warnings: []string{}}
	for _, warning := range warnings {
		if warning != "" {
			result.Warnings = append(result.Warnings, warning)
		}
	}
	return result
}

func (e *Engine) readCities(ctx context.Context, src Source) ([]model.City, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL+"/cities", nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	const max = 4 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if len(data) > max {
		return nil, errors.New("city catalog exceeds 4 MiB")
	}
	var result struct {
		Cities []model.City `json:"cities"`
	}
	if err = json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	if result.Cities == nil {
		return nil, errors.New("missing cities array")
	}
	return result.Cities, nil
}

// Cities is a stable snapshot; a cold unavailable source contributes only its
// known demonstration routing metadata, not any invented observation records.
func (e *Engine) Cities() []model.City {
	e.mu.Lock()
	defer e.mu.Unlock()
	union := map[string]model.City{}
	for _, src := range e.sources {
		if !e.catalogReady[src.ID] {
			for _, city := range catalog.ForSource(src.ID) {
				union[city.ID] = city
			}
		}
		for id, city := range e.registered[src.ID] {
			union[id] = city
		}
	}
	result := make([]model.City, 0, len(union))
	for _, city := range union {
		result = append(result, city)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Name == result[j].Name {
			return result[i].ID < result[j].ID
		}
		return result[i].Name < result[j].Name
	})
	return result
}

// RegisterCity publishes a committed source ingestion and invalidates responses
// from that source. Other independent source caches remain usable.
func (e *Engine) RegisterCity(sourceID string, city model.City) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.registered[sourceID] == nil {
		e.registered[sourceID] = map[string]model.City{}
	}
	e.registered[sourceID][city.ID] = city
	e.revisions[sourceID]++
	delete(e.circuits, sourceID)
	for key := range e.cache {
		if strings.HasPrefix(key, sourceID+"|") {
			delete(e.cache, key)
		}
	}
}

func (e *Engine) sourceRelevant(src Source, q model.Query) bool {
	e.mu.Lock()
	ready := e.catalogReady[src.ID]
	registered := make([]model.City, 0, len(e.registered[src.ID]))
	for _, city := range e.registered[src.ID] {
		registered = append(registered, city)
	}
	e.mu.Unlock()
	for _, city := range registered {
		if catalog.Match(city, q) {
			return true
		}
	}
	if ready {
		return false
	}
	// Before discovery, unknown worldwide places must not be pruned merely
	// because they are absent from the 46-city teaching catalog.
	knownCity, knownCountry := q.City == "", q.Country == ""
	for _, city := range catalog.Cities() {
		if strings.EqualFold(q.City, city.ID) || strings.EqualFold(q.City, city.Name) {
			knownCity = true
		}
		if strings.EqualFold(q.Country, city.CountryCode) || strings.EqualFold(q.Country, city.Country) {
			knownCountry = true
		}
	}
	if !knownCity || !knownCountry {
		return true
	}
	return relevant(src, q)
}
