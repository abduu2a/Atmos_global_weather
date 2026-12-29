// Package catalog holds the demo's global station catalog and federation routing metadata.
// Coordinates identify cities; synthetic observations do not come from these cities' agencies.
package catalog

import (
	"globalweather/internal/model"
	"strings"
)

var cities = []model.City{
	{ID: "dire-dawa", Name: "Dire Dawa", Country: "Ethiopia", CountryCode: "ET", Continent: "Africa", Latitude: 9.6009, Longitude: 41.8501},
	{ID: "addis-ababa", Name: "Addis Ababa", Country: "Ethiopia", CountryCode: "ET", Continent: "Africa", Latitude: 9.0320, Longitude: 38.7469},
	{ID: "nairobi", Name: "Nairobi", Country: "Kenya", CountryCode: "KE", Continent: "Africa", Latitude: -1.2921, Longitude: 36.8219},
	{ID: "cairo", Name: "Cairo", Country: "Egypt", CountryCode: "EG", Continent: "Africa", Latitude: 30.0444, Longitude: 31.2357},
	{ID: "lagos", Name: "Lagos", Country: "Nigeria", CountryCode: "NG", Continent: "Africa", Latitude: 6.5244, Longitude: 3.3792},
	{ID: "accra", Name: "Accra", Country: "Ghana", CountryCode: "GH", Continent: "Africa", Latitude: 5.6037, Longitude: -0.1870},
	{ID: "johannesburg", Name: "Johannesburg", Country: "South Africa", CountryCode: "ZA", Continent: "Africa", Latitude: -26.2041, Longitude: 28.0473},
	{ID: "cape-town", Name: "Cape Town", Country: "South Africa", CountryCode: "ZA", Continent: "Africa", Latitude: -33.9249, Longitude: 18.4241},
	{ID: "casablanca", Name: "Casablanca", Country: "Morocco", CountryCode: "MA", Continent: "Africa", Latitude: 33.5731, Longitude: -7.5898},
	{ID: "dakar", Name: "Dakar", Country: "Senegal", CountryCode: "SN", Continent: "Africa", Latitude: 14.7167, Longitude: -17.4677},
	{ID: "mogadishu", Name: "Mogadishu", Country: "Somalia", CountryCode: "SO", Continent: "Africa", Latitude: 2.0469, Longitude: 45.3182},
	{ID: "kigali", Name: "Kigali", Country: "Rwanda", CountryCode: "RW", Continent: "Africa", Latitude: -1.9441, Longitude: 30.0619},
	{ID: "london", Name: "London", Country: "United Kingdom", CountryCode: "GB", Continent: "Europe", Latitude: 51.5074, Longitude: -0.1278},
	{ID: "paris", Name: "Paris", Country: "France", CountryCode: "FR", Continent: "Europe", Latitude: 48.8566, Longitude: 2.3522},
	{ID: "berlin", Name: "Berlin", Country: "Germany", CountryCode: "DE", Continent: "Europe", Latitude: 52.5200, Longitude: 13.4050},
	{ID: "madrid", Name: "Madrid", Country: "Spain", CountryCode: "ES", Continent: "Europe", Latitude: 40.4168, Longitude: -3.7038},
	{ID: "rome", Name: "Rome", Country: "Italy", CountryCode: "IT", Continent: "Europe", Latitude: 41.9028, Longitude: 12.4964},
	{ID: "oslo", Name: "Oslo", Country: "Norway", CountryCode: "NO", Continent: "Europe", Latitude: 59.9139, Longitude: 10.7522},
	{ID: "helsinki", Name: "Helsinki", Country: "Finland", CountryCode: "FI", Continent: "Europe", Latitude: 60.1699, Longitude: 24.9384},
	{ID: "athens", Name: "Athens", Country: "Greece", CountryCode: "GR", Continent: "Europe", Latitude: 37.9838, Longitude: 23.7275},
	{ID: "tokyo", Name: "Tokyo", Country: "Japan", CountryCode: "JP", Continent: "Asia", Latitude: 35.6762, Longitude: 139.6503},
	{ID: "beijing", Name: "Beijing", Country: "China", CountryCode: "CN", Continent: "Asia", Latitude: 39.9042, Longitude: 116.4074},
	{ID: "seoul", Name: "Seoul", Country: "South Korea", CountryCode: "KR", Continent: "Asia", Latitude: 37.5665, Longitude: 126.9780},
	{ID: "new-delhi", Name: "New Delhi", Country: "India", CountryCode: "IN", Continent: "Asia", Latitude: 28.6139, Longitude: 77.2090},
	{ID: "singapore", Name: "Singapore", Country: "Singapore", CountryCode: "SG", Continent: "Asia", Latitude: 1.3521, Longitude: 103.8198},
	{ID: "jakarta", Name: "Jakarta", Country: "Indonesia", CountryCode: "ID", Continent: "Asia", Latitude: -6.2088, Longitude: 106.8456},
	{ID: "bangkok", Name: "Bangkok", Country: "Thailand", CountryCode: "TH", Continent: "Asia", Latitude: 13.7563, Longitude: 100.5018},
	{ID: "dubai", Name: "Dubai", Country: "United Arab Emirates", CountryCode: "AE", Continent: "Asia", Latitude: 25.2048, Longitude: 55.2708},
	{ID: "riyadh", Name: "Riyadh", Country: "Saudi Arabia", CountryCode: "SA", Continent: "Asia", Latitude: 24.7136, Longitude: 46.6753},
	{ID: "dhaka", Name: "Dhaka", Country: "Bangladesh", CountryCode: "BD", Continent: "Asia", Latitude: 23.8103, Longitude: 90.4125},
	{ID: "new-york", Name: "New York", Country: "United States", CountryCode: "US", Continent: "North America", Latitude: 40.7128, Longitude: -74.0060},
	{ID: "los-angeles", Name: "Los Angeles", Country: "United States", CountryCode: "US", Continent: "North America", Latitude: 34.0522, Longitude: -118.2437},
	{ID: "chicago", Name: "Chicago", Country: "United States", CountryCode: "US", Continent: "North America", Latitude: 41.8781, Longitude: -87.6298},
	{ID: "toronto", Name: "Toronto", Country: "Canada", CountryCode: "CA", Continent: "North America", Latitude: 43.6532, Longitude: -79.3832},
	{ID: "vancouver", Name: "Vancouver", Country: "Canada", CountryCode: "CA", Continent: "North America", Latitude: 49.2827, Longitude: -123.1207},
	{ID: "mexico-city", Name: "Mexico City", Country: "Mexico", CountryCode: "MX", Continent: "North America", Latitude: 19.4326, Longitude: -99.1332},
	{ID: "sao-paulo", Name: "Sao Paulo", Country: "Brazil", CountryCode: "BR", Continent: "South America", Latitude: -23.5505, Longitude: -46.6333},
	{ID: "rio-de-janeiro", Name: "Rio de Janeiro", Country: "Brazil", CountryCode: "BR", Continent: "South America", Latitude: -22.9068, Longitude: -43.1729},
	{ID: "buenos-aires", Name: "Buenos Aires", Country: "Argentina", CountryCode: "AR", Continent: "South America", Latitude: -34.6037, Longitude: -58.3816},
	{ID: "lima", Name: "Lima", Country: "Peru", CountryCode: "PE", Continent: "South America", Latitude: -12.0464, Longitude: -77.0428},
	{ID: "bogota", Name: "Bogota", Country: "Colombia", CountryCode: "CO", Continent: "South America", Latitude: 4.7110, Longitude: -74.0721},
	{ID: "santiago", Name: "Santiago", Country: "Chile", CountryCode: "CL", Continent: "South America", Latitude: -33.4489, Longitude: -70.6693},
	{ID: "sydney", Name: "Sydney", Country: "Australia", CountryCode: "AU", Continent: "Oceania", Latitude: -33.8688, Longitude: 151.2093},
	{ID: "melbourne", Name: "Melbourne", Country: "Australia", CountryCode: "AU", Continent: "Oceania", Latitude: -37.8136, Longitude: 144.9631},
	{ID: "auckland", Name: "Auckland", Country: "New Zealand", CountryCode: "NZ", Continent: "Oceania", Latitude: -36.8485, Longitude: 174.7633},
	{ID: "suva", Name: "Suva", Country: "Fiji", CountryCode: "FJ", Continent: "Oceania", Latitude: -18.1248, Longitude: 178.4501},
}

// Cities returns a copy to keep routing metadata immutable for concurrent callers.
func Cities() []model.City { return append([]model.City(nil), cities...) }

// ForSource includes overlapping stations that exercise duplicate/conflict resolution.
func ForSource(id string) []model.City {
	result := []model.City{}
	for _, c := range cities {
		include := false
		switch id {
		case "africa":
			include = c.Continent == "Africa" || c.ID == "london"
		case "eurasia":
			include = c.Continent == "Europe" || c.Continent == "Asia" || c.ID == "cairo" || c.ID == "sydney"
		case "americas":
			include = c.Continent == "North America" || c.Continent == "South America" || c.Continent == "Oceania" || c.ID == "london"
		}
		if include {
			result = append(result, c)
		}
	}
	return result
}

func PrimarySource(c model.City) string {
	switch c.Continent {
	case "Africa":
		return "africa"
	case "Europe", "Asia":
		return "eurasia"
	default:
		return "americas"
	}
}

// Match applies case-insensitive exact city ID/name, country ISO/name and continent filters.
func Match(c model.City, q model.Query) bool {
	eq := func(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }
	return (q.City == "" || eq(c.ID, q.City) || eq(c.Name, q.City)) &&
		(q.Country == "" || eq(c.Country, q.Country) || eq(c.CountryCode, q.Country)) &&
		(q.Continent == "" || eq(c.Continent, q.Continent))
}
