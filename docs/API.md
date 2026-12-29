# HTTP API

Base URL for the local coordinator: **http://localhost:8080**. JSON field names use `snake_case`. Observation and local forecast timestamps are UTC. Requests are read-only unless explicitly marked `POST`.

## Endpoint overview

| Method | Endpoint | Purpose |
| --- | --- | --- |
| GET | `/api/meta` | Version, mode, dynamically discovered stored cities, source registry, mappings, data note, administration and save availability |
| GET | `/api/countries` | Worldwide country/territory selector and registry metadata |
| GET | `/api/query` | Federated normalized observations and execution plan |
| GET | `/api/benchmark` | Cache-free basic versus optimized comparison |
| GET | `/api/export.csv` | CSV export using the same geographic/time filters |
| GET | `/api/forecast` | Educational local temperature forecast and backtest |
| GET | `/api/patterns` | Stored-record regional summaries and next-24-hour temperature outlook for eligible saved/sample cities |
| GET | `/api/sources` | Current source health and circuit state |
| POST | `/api/sources/{id}/failure` | Enable/disable a local demonstration failure |
| GET | `/api/live/search` | Worldwide, optionally country-filtered place-name lookup via Open-Meteo/GeoNames |
| GET | `/api/live/forecast` | Current, hourly, and seven-day external model weather for coordinates |
| POST | `/api/world/save` | Validate a selected provider location and save recent past model history into its regional source |

Use the source code for the full machine contract. Additional response fields may expose explainability information; clients should ignore fields they do not use.

**Two scopes:** World weather obtains provider information on demand for a chosen location. The federated query, export, local forecast, and regional-pattern endpoints operate on records already stored in the regional databases. Selecting a country does not download all its cities or compute one national weather value.

`/api/meta` refreshes the source city catalogs and returns their union in `cities`, with `catalog_warnings` when discovery fails. It also exposes `world_saving_enabled`, `dataset_end`, mappings, and cache timings. The coordinator discovers city metadata at startup, so saved `geo-` identities survive a restart. A cold unavailable source can contribute known fixture metadata as a fallback; this does not assert that its weather was fetched successfully.

## Query observations

```http
GET /api/query?city=Dire%20Dawa&hours=24&strategy=optimized
```

| Parameter | Meaning |
| --- | --- |
| `city` | Stored city name or stable ID, including a sample ID or saved `geo-<provider ID>`; optional. |
| `country` | Country name or two-letter code, such as `ET`; optional. |
| `continent` | Stored continent name, such as `Africa` or `South America`; optional. |
| `hours` | Historical window length from 1 to 168 hours. Default 24; a fresh fixture set contains 72 hours. |
| `until` | Optional inclusive RFC3339 upper bound; defaults to the latest stored dataset timestamp. |
| `since` | Optional inclusive RFC3339 lower bound; otherwise calculated from `hours` and `until`. Explicit windows may span at most 90 days. |
| `strategy` | `optimized` (default) or `naive`. |

Filters combine using AND. Broad time windows anchor to the dataset's latest stored observation time. Use `since` and `until` to query older imported archives when another source has newer data. Observation dates are never relabelled as current conditions merely because the server restarted.

A country with no saved history returns no stored rows, even when its city forecasts are available through the live endpoint. Prefer a precise city ID when display names repeat. A saved provider city and a synthetic sample city can have the same name but intentionally different IDs.

The response contains `rows`, `stats`, `plan`, `warnings`, `conflicts`, `generated_at`, `query`, and `strategy`.

### Canonical row

| Field | Type | Meaning |
| --- | --- | --- |
| `city_id` | string | Stable stored identity. Sample overlap sources share sample IDs; provider cities use distinct `geo-<positive provider ID>` values. |
| `city`, `country`, `country_code`, `continent` | strings | Normalized geographic labels. |
| `latitude`, `longitude` | numbers | Geographic coordinates. |
| `observed_at` | RFC3339 string | Record validity time in UTC; for saved provider history this identifies past model data, not a station measurement. |
| `temperature_c` | number | Temperature in °C. |
| `humidity_pct` | number | Relative humidity in percent. |
| `wind_kmh` | number | Wind speed in km/h. |
| `precip_mm` | number | Hourly sample precipitation in mm. |
| `source_id` | string | Source selected after reconciliation. |
| `quality` | number | Declared score from 0 to 1, used in conflict ordering within one origin. Saved provider history uses 0.8 as an import convention, not scientific confidence. |
| `is_synthetic` | boolean | Whether the record is synthetic teaching data. |
| `provenance` | string | Human-readable data origin. |

### Query measurements

| Statistics field | Interpretation |
| --- | --- |
| `duration_ms` | Coordinator wall-clock time for this execution. |
| `sources_queried` | Sources actually attempted over HTTP. |
| `rows_transferred` | Valid source rows transferred by successful requests. |
| `bytes_transferred` | Source-response bytes read, including attempted responses. |
| `rows_returned` | Final reconciled rows after filters. |
| `conflicts_resolved` | Extra overlapping rows removed by reconciliation. |
| `cache_hits` | Source result fragments served from a cache. |
| `rejected_rows` | Invalid local rows rejected by source adapters. |
| `partial` | True when failures or stale fallback make the result incomplete or degraded. |

Each plan item identifies a source, its DBMS, status, duration, rows, response bytes, attempted calls, pushed predicates, cache state, optional SQL-with-placeholders, rejected rows, and an error where applicable. A cached result may return rows while transferring no new source rows; this is why the two counters differ.

`conflicts` contains bounded examples of overlap resolution, including the selected source and temperature spread. Its example list need not include every conflict when the total is large; use `stats.conflicts_resolved` for the complete count.

Reconciliation prefers an external imported row over a synthetic fixture for the same city/time key; within one origin, higher quality wins, then lexicographic source ID. This is an explicit integration policy, not a guarantee that imported data has independently verified accuracy.

## Benchmark

```http
GET /api/benchmark?city=Dire%20Dawa&hours=24
```

Geographic and time filters are the same as a normal query. The benchmark compares a sequential fetch-all plan with a concurrent filtered plan. It executes three paired trials, alternates order, bypasses query caching, and summarizes median time.

The response includes `naive`, `optimized`, `same_results`, `trials`, `speedup`, `transfer_reduction_pct`, `row_reduction_pct`, and an explanatory `note`. A speedup is the basic duration divided by optimized duration. Treat equivalence as essential: a faster incomplete result is not a successful optimization comparison.

The provided source latency settings are artificial demonstration delays of 40, 70, and 90 ms. Timings depend on the executing computer; they are not claims about real agency databases or global network performance.

## CSV export

```http
GET /api/export.csv?country=ET&hours=24
```

The export uses the same normalized data and provenance as the query path. A successful response contains CSV content with a download filename. If any relevant source is unavailable or the query is degraded, this endpoint returns **HTTP 503** instead of producing a silently incomplete CSV. Restore the source and retry the export.

## Educational forecast

```http
GET /api/forecast?city=dire-dawa&hours=24
```

Use a city ID from `/api/meta` rather than inventing one. `hours` here is the **future forecast horizon**, from 1 to 48; it is different from the historical-window meaning on `/api/query`.

The endpoint locates the chosen city's latest observation across source health metadata and loads up to 72 hours of integrated history ending there. Optional `until=<RFC3339 timestamp>` caps the historical period; a later cutoff cannot move the dataset into the future. This per-city anchor permits forecasting an older imported city even when other sources contain newer records.

Forecasting requires at least 48 consecutive hourly observations with a single declared origin. It rejects gaps, duplicate times, nonfinite temperatures, and synthetic/external mixtures with **HTTP 422**. When relevant sources fail and no history can be obtained, it returns **HTTP 503**; partial histories or stale fallback are disclosed in the note when a forecast can still be computed. Results include:

- `city`, `kind: "educational"`, `method`, and `note`.
- `history` and `data_end`, showing the actual sample period.
- `data_origin: "synthetic"` or `"external"`, `is_synthetic`, and a sorted `provenance` array.
- `points` with `time`, `temperature_c`, `low_c`, and `high_c`.
- `metrics.history_points`, `backtest_mae_c`, `backtest_rmse_c`, and `holdout_hours`.
- `trend_c_per_day`, the bounded daily drift used by the model.

The model repeats the previous daily cycle with bounded drift. The backtest withholds the last 24 hours. The band is heuristic rather than a calibrated probability interval. A successful synthetic backtest does not establish real-weather forecasting accuracy.

For saved Open-Meteo history, the target is earlier weather model output. The backtest measures the local baseline's agreement with that output; it is not independent evaluation against station observations.

## Sampled regional patterns

```http
GET /api/patterns
```

The response contains `regions`, query statistics and warnings, the dataset end time, and a `note`. The endpoint reads 72 hours ending at the common dataset anchor. Observed means describe available records in the final 24 stored hours; trends require complete consecutive hourly coverage in that day and the preceding day. Forecasts require eligible city history ending exactly at the common anchor. Results are grouped by **continent and data origin**; the same continent can appear twice so external and synthetic values never share an average.

| Region field | Meaning |
| --- | --- |
| `continent` | Region name. |
| `data_origin` | `synthetic` or `external`; part of the region grouping key. |
| `cities` | Cities represented in the observed final-24-hour summary. |
| `observation_points` | Records included in the final-24-hour observed summary. |
| `complete_cities` | Cities with all 24 expected hourly records in the final day. |
| `trend_cities` | Cities with all 48 expected hourly records across both daily windows. |
| `mean_temperature_c` | Equal-weight city mean of observed temperature in the final 24 hours. |
| `mean_precip_mm` | Mean observed hourly precipitation, in **mm/hour**; not a future prediction or regional rainfall volume. |
| `trend_c_per_day` | Mean change across `trend_cities`; render unavailable when that count is zero rather than interpreting the numeric default as measured stability. |
| `predicted_mean_temperature_c` | Equal-weight city mean of the next 24 predicted hourly temperatures; null when no city can be forecast. |
| `predicted_change_c` | Equal-weight mean of each forecast city's predicted next-day mean minus that same city's observed final-day mean; nullable with the prediction. |
| `forecast_cities` | Number of cities contributing a usable forecast. |

Use the coverage fields when interpreting results. If `forecast_cities` differs from `cities`, the future and observed summary means can represent different subsets; `predicted_change_c` still compares the matched subset of forecast cities. Summaries follow each group's declared origin and remain sampled-city analyses, not area-weighted global temperatures or predictions of future precipitation. Older city histories excluded from a current regional projection can still be used through the city forecast endpoint.

## Health and controlled failures

```http
GET /api/sources
```

The response contains a `sources` array and `admin_enabled`. Each entry includes ID, name, engine, health status, injected latency, failure flag, circuit state, last error, stored record count, and latest observation time where available. Dataset metadata additionally includes:

| Field | Meaning |
| --- | --- |
| `data_kind` | Source-level `synthetic`, `external`, `mixed`, or `empty`, where reported. |
| `synthetic_record_count` | Raw stored records marked synthetic, including any invalid teaching row. |
| `external_record_count` | Raw stored records marked external. |
| `latest_by_city` | Object mapping each stored city ID to its latest UTC timestamp. |

These metadata values are loaded when the source starts and refreshed atomically after successful provider-history ingestion. Plain search and forecast GET requests do not persist weather. `POST /api/world/save` performs the explicit write and invalidates the affected source's coordinator cache. For administrative CSV import, stop the source and coordinator and restart them afterward; that command runs outside the live service lifecycle.

Example PowerShell calls while the demo is running:

```powershell
Invoke-RestMethod -Method Post `
  -Uri "http://localhost:8080/api/sources/eurasia/failure" `
  -ContentType "application/json" `
  -Body '{"enabled":true}'

Invoke-RestMethod "http://localhost:8080/api/query?hours=24"

Invoke-RestMethod -Method Post `
  -Uri "http://localhost:8080/api/sources/eurasia/failure" `
  -ContentType "application/json" `
  -Body '{"enabled":false}'
```

Only `africa`, `eurasia`, and `americas` are valid supplied source IDs. The central service uses its configured token when sending the source administration request. This teaching control is enabled for a local demonstration; it is not a user authentication system for public deployment.

## Worldwide countries, search, and weather

```http
GET /api/countries
```

The response has `countries`, `count: 250`, `iso_assigned_count: 249`, `snapshot_date`, and `coverage_note`. Each entry has `code`, `name`, `continent`, `capital`, and `iso_assigned`. The selector contains the 249 assigned ISO country/territory entries plus the GeoNames provider extension `XK`, with `iso_assigned: false`. Its provenance is in [country data sources](../internal/geography/DATA_SOURCES.md).

```http
GET /api/live/search?q=Tokyo&country=JP&count=25
GET /api/live/forecast?latitude=35.68&longitude=139.69
```

Search accepts `q` with at least two characters, optional `country` from the registry, and `count` from 1 to 100 (default 25). It returns `results`, `provider`, `country`, `limit`, and `coverage_note`. Each location includes a positive provider `id`, `name`, `country`, `country_code`, `latitude`, and `longitude`; administrative area, timezone, and population can be present. The server validates results and applies the requested country filter. Search is a capped provider match list, not a complete list of every city in a country. Refine the name or use coordinates when a place is absent.

Forecast accepts finite latitude −90..90 and longitude −180..180. It requests `current`, `hourly`, and seven days of `daily` model data, including temperature, wind, weather code, humidity where available, and precipitation or precipitation probability. `kind` is `live`; `provider`, attribution, `requested_latitude`, `requested_longitude`, `fetched_at`, `cache_expires_at`, and an explanatory note accompany the provider response. Times are requested in UTC, temperature in Celsius, wind speed in km/h, and precipitation in mm. Requests are cached for up to 15 minutes. Use provider unit objects for the precise units of each array.

Provider failures produce visible errors and require internet access to recover. A forecast GET retrieves external weather model output; it does not write to the regional SQLite/PostgreSQL/MySQL stores. Coordinate forecasts do not require a sample city or provider location ID.

## Save a worldwide city into the federation

```http
POST /api/world/save
Content-Type: application/json

{"location_id":1850147}
```

Use the positive `id` from an actual selected city-search result. The example illustrates the shape; do not invent a city identifier from a name. The only request field is `location_id`. The coordinator looks up that identity again through the provider, obtains canonical country metadata, and fetches up to the latest 72 complete past hourly model records. It never accepts browser-supplied country ownership or coordinates in this save payload and never treats future forecast hours as historical observations.

The country registry determines one storage owner: Africa → `africa`; Europe/Asia → `eurasia`; North America/South America/Oceania/Antarctica → `americas`. The coordinator forwards the validated canonical batch to the authenticated source `/ingest` endpoint, which stores values in its existing native legacy units. The city identity is `geo-<location_id>` and remains separate from fixture IDs even if their display names match.

The successful response includes:

| Field | Meaning |
| --- | --- |
| `source_id`, `city` | Owning source and committed canonical city metadata. |
| `rows_saved` | Number of records accepted in this save. |
| `inserted`, `updated` | New city/hour keys and existing keys refreshed; their sum equals `rows_saved`. |
| `city_rows` | Total stored records for this city after saving. |
| `latest_observed_at` | Latest stored UTC record for the saved city. |
| `note` | Explicit provider model-history label and identity/provenance guidance. |

Repeat saves update the same city/hour keys; older saved hours and other cities remain intact. A successful commit registers source routing immediately, refreshes the dataset anchor, and invalidates that source's query cache. `/api/meta` and source `/cities` rediscover the persisted identity after restart. Query or forecast the returned `city.id` to select the provider history precisely.

Saving requires the local configuration to enable administration and supply an admin token. The browser sends a same-origin JSON request; the coordinator keeps the source token server-side. This is a local teaching control, not public-user authentication. A manually entered coordinate can receive a forecast but has no verified provider city ID, so this save API requires selecting a geocoding result first.

Save errors include **400** for malformed identity/JSON, **403** when disabled or cross-origin, **415** for another content type, **422** for unsupported country routing, **429** when two saves are already running, **502** for provider/regional-save failure, and **503** when the required source is unconfigured. The save request body is limited to 2 KiB and the operation has a 30-second overall timeout. Missing provider hours can mean fewer than 72 saved rows; local forecasting still requires at least 48 consecutive hourly records.

## Source-level endpoints

These support the coordinator. They are separate from the user-facing API and are not published to the host in the supplied Docker setup.

| Method and route | Behavior |
| --- | --- |
| `GET /health` | Source ID/engine, database ping result, failure flag, counts by origin, city count, overall/per-city timestamps, latency setting, ingestion availability. |
| `GET /cities` | Actual registered location metadata: `source_id`, `engine`, and `cities`; includes saved worldwide locations. |
| `GET /query` | Parameters `city`, `country`, `continent`, `since`, `until`, and `mode=optimized\|naive`; UTC interval values are RFC3339 strings. |
| `GET /schema` | Native-to-canonical field/unit mappings for the selected source. |
| `POST /admin/failure` | JSON `{"enabled":true}` or `false`; requires `X-Admin-Token` and enabled demo administration. |
| `POST /ingest` | JSON `{"city": <canonical city>, "rows": [<canonical observation>, ...]}`; requires a configured, matching `X-Admin-Token`. |

Source query responses include `rows`, `scanned`, `rejected`, `engine`, `source_id`, `pushdown`, `duration_ms`, and parameterized `sql`. `scanned` counts rows fetched through the SQL driver, including subsequently rejected rows; it is not a physical disk or page scan measurement.

`/ingest` accepts one `geo-` city and 1–168 external records, with a 1 MiB JSON body limit and a maximum of 10,000 stored locations per source. It requires the canonical country name/code/continent, the correct regional owner, matching city metadata on every row, finite non-null numeric fields, explicit `is_synthetic: false`, whole-second past timestamps, and nonempty provenance. Duplicate input timestamps are rejected. Existing city IDs cannot move to a different country or materially different coordinates. The entire batch validates before a local transaction; failure rolls back both location registration and observations. Concurrent local writes are serialized and published metadata is protected by locks.

The source receipt has `source_id`, `city`, `rows_received`, `rows_inserted`, `rows_updated`, `city_rows`, `total_rows`, and `latest_observed_at`. Source-level errors include 400 validation, 403 authentication, 409 identity conflict, 413 oversized body, 415 content type, and 503 unavailable/storage failure. Raw database errors and connection strings are not exposed. The ingestion path does not overwrite synthetic sample IDs; distinct external `geo-` cities may coexist in a source with teaching records, while forecast training and regional averages retain their origin guards.

CSV imports are local command-line administration and retain their fixed sample-catalog and whole-source origin policy. See [IMPORTING.md](IMPORTING.md) for their required origin/provenance options, limits, and transactional behavior. The coordinator rejects source query bodies larger than 8 MiB and city catalogs larger than 4 MiB; it does not silently truncate either response. Use selective query windows for larger saved/imported datasets.
