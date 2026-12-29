# Global Weather Forecasting Database — Worldwide Edition

**Release 3.0 · 4 December 2026 · Go (Golang)**

The home screen now searches locations worldwide. Choose a country or territory,
search a city, or enter coordinates to retrieve current model weather and a
seven-day forecast. The original 46-city teaching fixture is a separate dataset
for database demonstrations; it no longer limits worldwide discovery.

## Start on Windows

1. Right-click the ZIP and choose **Extract All**.
2. Open the extracted folder containing `go.mod` and `start-windows.bat`.
3. Double-click **start-windows.bat** and keep its window open.
4. Open **http://localhost:8080**. The default screen is **World weather**.
5. Choose **Ethiopia**, search **DireDawa**, select the intended result, and view weather.
6. Press **Ctrl+C** in the terminal to stop the coordinator and source services.

The Windows x64 executable is included. For illustrated setup, open
**START_HERE.html**. City discovery and live weather require internet. Stored
queries, saved history, and the database teaching data work locally.

### Run or edit in VS Code

Open this extracted folder through **File → Open Folder**. With a supported Go
release installed, open **Terminal → New Terminal** and run:

```powershell
go run . demo
```

The current source was compiled with Go 1.27.4. Pinned dependencies are supplied
in `vendor/`, so no module download is needed to build the source. `go.mod` is at
the archive root; do not create a replacement module in a different directory.

On Linux or macOS, run `sh start-unix.sh` from the project folder. The supplied
Linux binary targets x86-64; other systems can use the Go source.

## Worldwide coverage

| Feature | Behavior |
| --- | --- |
| Country/territory selector | 249 currently assigned ISO entries plus the documented GeoNames `XK` extension: 250 selectable entries. |
| City search | Open-Meteo's worldwide GeoNames-based location index, optionally restricted to the selected country. |
| Coordinates | Retrieve weather for valid latitude/longitude without requiring a matching place name. Zero coordinates are valid. |
| Current conditions | Model temperature, apparent temperature, humidity, wind, precipitation and weather code when supplied. |
| Forecast | Seven daily summaries plus hourly temperatures, rain probability and wind. Missing values remain visibly missing. |
| Traceability | Provider attribution, model timestamps, actual retrieval time and cache expiry. |
| Saving history | Up to72 complete past model hours for an identified provider place, stored in the appropriate regional database. |

The country registry is a location selector rather than a count of sovereign
states. The provider extension is marked `iso_assigned: false`. Search results
are ranked matches, not an exhaustive city list: the API returns up to 100 matches
per request. Narrow the city name/country or use coordinates when a settlement
is absent. Weather loads for selected locations; the app does not maintain a
predownloaded weather archive for every settlement on Earth.

## Save a city into the distributed database

After selecting a city in **World weather**, click **Save history to database**.
The coordinator verifies its provider location ID, retrieves recent model
history, and routes it to its independent regional source:

| Country location | Owning source | Engine in full deployment |
| --- | --- | --- |
| Africa | `africa` | SQLite |
| Europe or Asia | `eurasia` | PostgreSQL |
| North/South America, Oceania, Antarctica | `americas` | MySQL |

The source registers a new `geo-<GeoNames ID>` city and writes native legacy
units. Repeating a save updates existing city/hour keys without duplicates.
Source provenance is retained, metadata updates after commit, and prior query
caches are invalidated. The coordinator discovers these cities again on restart.

Use **View saved records** to open a filtered centralized query. The saved city
also becomes available in **Forecasts** for the educational local prediction.
Choose the **saved model history** option if a similarly named sample city exists.
Country filters and source pruning use registered cities, so a new place does not
need to be added manually to the 46-city sample catalog.

An identified place is needed for saving. Coordinate-only weather lookup remains
available, but it cannot assign an unverifiable country/city identity to a database.

## The selected DDBMS concepts

| Assignment concept | Implementation |
| --- | --- |
| Heterogeneous multi-database systems | Independent Go source services and distinct SQLite, PostgreSQL, MySQL stores in full mode. |
| Database integration | Native legacy schemas, Celsius/Kelvin/Fahrenheit and other unit mappings, canonical records, provenance and duplicate reconciliation. |
| Centralized query | One API and dashboard filter by stored city, country, continent and UTC time range. |
| Distributed query optimization | Dynamic source pruning, parameterized SQL predicate pushdown, concurrent requests, and cache-bypassed basic/optimized comparison. |
| Forecasting | Integrated historical temperature model with holdout MAE/RMSE, plus separately labeled live provider forecasts. |
| Failure/recovery | Per-source timeouts, retry/circuit behavior, marked stale cache fallback, partial warnings and recovery controls. |
| Data ingestion | Worldwide per-city model-history save and transactional native CSV imports. |

The query benchmark measures elapsed time and transferred rows/bytes and checks
that both strategies produce the same final records. Its source delays are
intentional teaching settings, disclosed in the result and documentation.

## Two deployment modes

| | Easy local mode | Full heterogeneous mode |
| --- | --- | --- |
| Start | Windows launcher or `go run . demo` | `docker compose up --build` |
| Coordinator and source processes | Coordinator plus three separate source processes | Coordinator and three source containers |
| Database engines | Three separate SQLite databases, each with a distinct native schema | SQLite + PostgreSQL 16 + MySQL 8.4 |
| Worldwide weather and saving | Yes, internet for provider requests | Yes, internet for provider requests |
| Persistent data | `data/` | Independent named volumes |

For the full mode, start Docker Desktop, open a terminal here, and run:

```powershell
docker compose up --build
```

Wait for healthy services, then open **http://localhost:8080**. Only the dashboard
port is published, bound to loopback. The first build downloads base images;
source dependencies are vendored. Stop with `docker compose down` to retain data.
The easy mode and full mode use separate databases.

Development credentials and local administration controls are intended for this
academic local deployment. Add authentication and managed secrets before making
an externally accessible service.

## Data meaning

- **Live weather:** external Open-Meteo weather model output, requested on demand.
- **Saved worldwide history:** complete past model hours from the provider, with
  `is_synthetic:false`, a `geo-` city ID, and provider/retrieval provenance. These
  are model data, not direct meteorological station measurements.
- **Initial teaching records:** deterministic synthetic observations for 46 cities.
  They have explicit synthetic flags and separate station identifiers.
- **Local prediction:** an educational temperature baseline over saved or sample
  history. It needs at least 48 consecutive hourly records and rejects mixed-origin
  training. Evaluation does not establish operational forecasting accuracy.

Regional database summaries describe the cities and dates stored locally and are
separated by data origin. They are not a population- or area-weighted world climate
estimate. External-provider terms, licensing, rate limits and availability apply.

## Documentation

Open **docs/PROJECT_GUIDE.html** for the complete offline report with rendered
architecture, ER, sequence and component diagrams. It also includes worldwide
workflows, API contracts, database integration, tests and defense questions.

| Path | Contents |
| --- | --- |
| `docs/WORLDWIDE.md` | Worldwide use, saving, data scope and common problems |
| `docs/API.md` | HTTP request/response contracts |
| `docs/IMPORTING.md` | Existing native CSV import workflow |
| `docs/VERIFICATION.md` | Checks actually executed for this release and limits |
| `docs/DEFENSE_GUIDE.md` | Presentation steps and explanation questions |
| `internal/geography/DATA_SOURCES.md` | Country registry source/attribution and extension notes |
| `examples/import` | Three clearly labeled synthetic CSV samples |
| `BUILD_INFO.json` | Versions, binary hashes and build scope |

## Helpful API calls

```text
http://localhost:8080/api/countries
http://localhost:8080/api/live/search?q=Jijiga&country=ET&count=25
http://localhost:8080/api/live/search?q=Thimphu&country=BT
http://localhost:8080/api/live/forecast?latitude=9.35&longitude=42.80
http://localhost:8080/api/meta
http://localhost:8080/api/sources
```

To save a place, use a positive `id` actually returned by city search:

```powershell
Invoke-RestMethod -Method Post -Uri "http://localhost:8080/api/world/save" -ContentType "application/json" -Body '{"location_id":333795}'
```

The example ID was verified for Jijiga during packaging. Resolve current place
IDs through search instead of inventing them for other cities. The response gives
the committed `city.id`, source, inserted/updated counts and last history hour.

## Troubleshooting

| Problem | Next step |
| --- | --- |
| Cannot find `go.mod` | Open the folder containing the supplied launcher and module file. |
| Browser cannot connect | Keep the launcher open and read startup output; use `http://localhost:8080`. |
| Port already in use | Stop the earlier app, or run `demo -addr 127.0.0.1:8085 -base-port 8191` with spaces after each flag as shown below. |
| City name not found | Select its country, try a fuller/alternate name, or use coordinates. |
| Live request fails | Check internet and retry. Provider errors are shown; no fake weather replaces them. |
| Saving fails | Restore the required source in Sources & recovery, then retry. |
| City absent from database filters | Search it in World weather and save history first. |
| Sample and saved city share a name | Choose the `saved model history` option with a `geo-` ID. |
| Old saved dates | Use the save button again while online; existing records persist across restarts. |

Alternative ports:

```powershell
.\bin\weather-windows-amd64.exe demo -addr 127.0.0.1:8085 -base-port 8191
```

## Verification commands

```powershell
go test ./...
go vet ./...
```

The race detector additionally requires a supported C toolchain: `go test -race ./...`.
See the testing guide for opt-in PostgreSQL/MySQL and live-provider checks.

Code is MIT-licensed; bundled third-party software and country data retain their
notices. Weather data by [Open-Meteo.com](https://open-meteo.com/); location data
by GeoNames. Official technical references are in `docs/REFERENCES.md`.
