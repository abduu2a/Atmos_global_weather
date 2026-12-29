// Package geography supplies a worldwide country/territory selector and a
// deterministic regional owner for imported location data. Country data comes
// from iso-codes and GeoNames; see DATA_SOURCES.md and the retained notices.
package geography

import (
	_ "embed"
	"encoding/json"
	"strings"
)

const SnapshotDate = "2026-12-04"
const ISOAssignedCount = 249

type Country struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Continent   string `json:"continent"`
	Capital     string `json:"capital"`
	ISOAssigned bool   `json:"iso_assigned"`
}

//go:embed countries.json
var countryJSON []byte

var countries []Country
var byCode map[string]Country

func init() {
	if err := json.Unmarshal(countryJSON, &countries); err != nil {
		panic("invalid embedded country registry: " + err.Error())
	}
	byCode = make(map[string]Country, len(countries))
	for _, c := range countries {
		if len(c.Code) != 2 || c.Name == "" || c.Continent == "" {
			panic("incomplete embedded country metadata")
		}
		if _, exists := byCode[c.Code]; exists {
			panic("duplicate embedded country code")
		}
		byCode[c.Code] = c
	}
}

// Countries returns a copy: callers cannot mutate routing metadata. The 249
// assigned ISO entries plus the explicitly marked provider code XK are returned.
func Countries() []Country { return append([]Country(nil), countries...) }

func Lookup(code string) (Country, bool) {
	c, ok := byCode[strings.ToUpper(strings.TrimSpace(code))]
	return c, ok
}

// SourceForCountry follows the application's regional storage ownership. The
// Americas/Pacific source also owns Antarctic entries; this is a routing choice.
func SourceForCountry(code string) (string, bool) {
	c, ok := Lookup(code)
	if !ok {
		return "", false
	}
	switch c.Continent {
	case "Africa":
		return "africa", true
	case "Europe", "Asia":
		return "eurasia", true
	case "North America", "South America", "Oceania", "Antarctica":
		return "americas", true
	}
	return "", false
}
