# Official references and data attribution

These references support the implementation approach and setup instructions. The project's synthetic regional fixtures are original teaching data, not imported agency observations.

| Topic | Primary reference |
| --- | --- |
| Go installation | https://go.dev/doc/install |
| Go database access | https://go.dev/doc/database/ |
| Go HTTP server/client library | https://pkg.go.dev/net/http |
| Go context and cancellation | https://pkg.go.dev/context |
| SQLite use cases and deployment model | https://www.sqlite.org/whentouse.html |
| SQLite query planner | https://www.sqlite.org/queryplanner.html |
| PostgreSQL 16 indexes | https://www.postgresql.org/docs/16/indexes.html |
| MySQL 8.4 index optimization | https://dev.mysql.com/doc/refman/8.4/en/optimization-indexes.html |
| Docker Compose | https://docs.docker.com/compose/ |
| Open-Meteo forecast API | https://open-meteo.com/en/docs |
| Open-Meteo geocoding API | https://open-meteo.com/en/docs/geocoding-api |
| Open-Meteo terms | https://open-meteo.com/en/terms |
| Open-Meteo data license | https://open-meteo.com/en/license |
| GeoNames location data and attribution | https://www.geonames.org/export/ |
| GeoNames country metadata | https://download.geonames.org/export/dump/countryInfo.txt |
| iso-codes country registry | https://salsa.debian.org/iso-codes-team/iso-codes/-/blob/main/data/iso_3166-1.json |

## Live view attribution

**Weather data by [Open-Meteo.com](https://open-meteo.com/).** The dashboard includes this attribution when live data is displayed. Consult the provider's current terms and licensing before reusing the API commercially or redistributing its data. The service can impose rate limits or availability constraints independently of this application.

The live API returns numerical weather model output. It should not be described as measurements gathered directly by this project's regional databases. Identified provider places can be saved into regional databases as explicitly labeled external model history; the educational local forecast remains distinct from the provider forecast. Imported datasets retain the caller's declared provenance.

## Bundled country metadata

The selector includes 249 assigned ISO entries plus the documented GeoNames XK extension. It is a geographic selector, not a count of sovereign states. Country names/codes and continent/capital metadata are adapted from the sources above. See [registry sources and notices](../internal/geography/DATA_SOURCES.md) for snapshot details and retained licenses. City search uses the provider index on demand; it is not an exhaustive bundled gazetteer.

## Dependencies

The Go module files identify the exact pinned third-party versions used by the project. Their source repositories and module packages provide the license text for each dependency, also retained in the supplied vendor tree and notices. The application uses database/sql-compatible drivers for SQLite, PostgreSQL, and MySQL; it does not vendor proprietary database software.
