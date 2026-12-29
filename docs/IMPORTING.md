# Save worldwide city history and import legacy weather data

There are two ingestion paths. **Save history to database** in World weather adds a selected provider city's recent past model data while the application is running. The command-line **CSV importer** loads a permitted native legacy export for the fixed sample-catalog identities. Both preserve local database ownership and per-record provenance, but their identity and append policies differ.

## Save a worldwide city from the dashboard

1. Start the app and open **World weather**, the initial page.
2. Select a country/territory and search for a city. The packaged selector contains 249 assigned ISO entries plus the explicitly documented provider code `XK`. Search matches places worldwide; it is not limited to the 46 teaching cities.
3. Select the correct named result, checking its country, administrative area, and coordinates. The app displays provider current/hourly weather and a seven-day outlook.
4. Click **Save history to database**. The server verifies the location ID again, fetches up to the latest 72 complete past hourly model records, and stores them in the responsible regional source.
5. Use **View saved records**, or select that saved city in **Federated query** or **Forecasts**. Its ID is `geo-<provider ID>` and its selector label identifies saved model history. A local forecast requires at least 48 consecutive hourly records.

Provider history is **external weather model data, not station measurements**. Every saved row retains a provenance description with the provider and retrieval time. The `quality=0.8` value is an import convention, not scientific confidence. The provider forecast and the application's local temperature baseline remain different outputs.

Repeating a save updates the same city/hour keys and inserts newly available hours. Older saved hours, other cities, and teaching fixtures remain intact. Saving a city whose name also exists in the sample catalog creates a distinct `geo-` identity; it does not overwrite the sample. The source commits the city and records together, refreshes health/catalog metadata, and the coordinator invalidates that source's cached query fragments. No restart is required. Saved identities are rediscovered from persistent source location tables after restart.

New provider cities route by canonical country/continent: Africa to `africa`, Europe/Asia to `eurasia`, and the Americas/Oceania/Antarctica to `americas`. A source independently validates that ownership and refuses attempts to move an existing ID to a different country or materially different coordinates. A save failure produces a visible error; a failed source transaction does not leave a partial registration or batch.

If a place name is missing, enter latitude and longitude to obtain a coordinate forecast. Saving requires a verified named search result with a provider location ID; entering coordinates alone does not create an arbitrary city identity. Weather requests depend on the provider and internet availability. A country filter selects locations, not one temperature for a whole country. Neither search nor saving downloads all cities automatically; centralized queries operate on saved records.

For the request/receipt contract, see [API.md](API.md). The dashboard sends `POST /api/world/save` with `{"location_id": ...}`; clients cannot supply their own save coordinates or country ownership. Saving must be enabled in the local configuration. Provider-history saves intentionally permit distinct external city IDs alongside synthetic sample IDs in one source; local forecasts reject mixed-origin histories and regional summaries remain separated by origin.

## Legacy CSV examples

The three CSV files in `examples/import/` contain **synthetic teaching examples**,
not national meteorological agency observations. Each has two cities and 72
hourly observations per city, from 1–3 December 2026 UTC. Their native column
names, timestamp representations and units differ deliberately.

The Go importer also accepts your own authorized datasets in these formats.
It writes the original native units to the selected source's own SQL database;
the normal source adapter converts them when a central query runs. Data origin
and the supplied provenance description are retained per observation.

## Safe example: create a separate imported demonstration

From the project folder, with the application stopped, run the following in
PowerShell. The commands create a new `data-import-demo` directory; they do not
replace the normal `data` directory. Run this example once because the default
append operation refuses duplicate city/time keys.

```powershell
.\bin\weather-windows-amd64.exe import -id africa -dsn data-import-demo/africa.db -file examples/import/africa-synthetic.csv -data-kind synthetic -provenance "Synthetic CSV teaching example: Africa"
.\bin\weather-windows-amd64.exe import -id eurasia -dsn data-import-demo/eurasia.db -file examples/import/eurasia-synthetic.csv -data-kind synthetic -provenance "Synthetic CSV teaching example: Europe and Asia"
.\bin\weather-windows-amd64.exe import -id americas -dsn data-import-demo/americas.db -file examples/import/americas-synthetic.csv -data-kind synthetic -provenance "Synthetic CSV teaching example: Americas and Pacific"
.\bin\weather-windows-amd64.exe demo -data-dir data-import-demo
```

When running from source, replace `.\bin\weather-windows-amd64.exe` with
`go run .`. On Linux use `./bin/weather-linux-amd64`.

The fixed CSV format recognizes the 46-city teaching catalog, but this separate
imported sample registers only six cities: Dire Dawa, Nairobi, London, Tokyo,
New York and Sydney. Dynamic source discovery makes the stored city list reflect
the locations actually registered. World weather still offers worldwide search;
only the database queries and local forecast coverage depend on saved histories.

## Native formats

The header may be reordered, but every required name must appear exactly once.
Do not change a unit in the values without changing the integration mapping.
No additional columns are silently ignored.

| Source | Required CSV header | Native units |
| --- | --- | --- |
| `africa` | `station_id,observed_utc,air_c,humidity_pct,wind_ms,rain_mm,quality_score` | Celsius, percent, metres/second, millimetres |
| `eurasia` | `site_code,epoch_s,temperature_k,humidity_fraction,wind_knots,precipitation_mm,reliability` | Kelvin, fraction 0–1, knots, millimetres |
| `americas` | `loc_key,valid_utc,temp_f,rel_humidity,wind_mph,rain_inches,qc_rating` | Fahrenheit, percent, miles/hour, inches |

`observed_utc` and `valid_utc` accept RFC3339 timestamps and are stored in UTC.
`epoch_s` accepts integer Unix seconds. Fractional seconds are rejected because
the legacy stores use whole-second timestamps. Supply hourly measurements for
the educational forecasting model. The quality column is a caller-supplied
score from 0 to 1; importing does not validate scientific measurement quality.

The station/location field uses the canonical city IDs in
`internal/catalog/catalog.go`, such as `dire-dawa`, `tokyo`, and `new-york`.
Only cities assigned to that source by `catalog.ForSource` are accepted by the
CSV command. The worldwide provider-save path is independent of this restriction
and supports new `geo-` identities. To add another identity specifically to the
legacy CSV format, extend its sample catalog/source memberships and rebuild;
the importer does not accept arbitrary city metadata or geocoder IDs in a CSV.

## Import your own dataset

```powershell
.\bin\weather-windows-amd64.exe import -id africa -engine sqlite -dsn data-real/africa.db -file C:\weather\authorized-observations.csv -data-kind external -provenance "Provider name; dataset identifier; retrieval date; license reference"
```

`external` means supplied by the caller. It does not assert that observations
have been independently verified or certify an official provider connection.
Use `synthetic` for generated data, including these example CSVs. No origin is
inferred: both `-data-kind` and `-provenance` are required.

The same import operation works against `-engine postgres` or `-engine mysql`
with the corresponding database DSN. Run it where the database is reachable.
For a Compose database, stop its source wrapper and the coordinator, then run a
one-off import container on the same network. Keep the database service running.
The Docker example below supplies exact commands; database ports need not be published.

## Validation and replacement behavior

- The complete CSV is validated before the database is opened. Limits are
  32 MiB and 100,000 rows per invocation; larger datasets can use separate
  append batches.
- All observation writes use one database transaction. An insertion error
  rolls back the whole batch, including an explicitly requested replacement.
- Default `-mode append` preserves existing observations. Duplicate city/time
  keys are errors, and the whole batch is rolled back.
- CSV append refuses to combine synthetic and external records in one source
  database. Use a separate database for a different data kind. This remains
  true after provider saves: a source already containing both origins cannot
  receive a CSV append under this whole-source policy. The live per-city save
  path has a separate, intentional policy for distinct `geo-` identities.
- `-mode replace-source` explicitly replaces **all observations and locations
  owned by the selected source**. Use it only when you intend to discard that
  source dataset and have a backup. This includes any saved provider cities in
  that source. An empty CSV cannot clear a database.
- Invalid values, NaN/infinity, unknown stations, wrong headers and duplicate
  input timestamps are rejected. After normalization, temperature must be
  −90..65 °C, humidity 0..100%, wind 0..500 km/h, rainfall 0..500 mm/hour, and
  quality 0..1. These are application validation bounds, not scientific proof.
- Stop the source and coordinator before importing. Restart them afterward so
  cached data, source health counts and date ranges reflect the new dataset.
  Existing imported data remains unchanged across subsequent restarts.

A CSV import is a local database integration operation. Neither the CSV command
nor a one-time provider save creates an automatic subscription. Repeat a provider
save when you want to refresh its recent history.


## Docker example using an existing PostgreSQL source

First start the full stack normally with `docker compose up --build` and wait
for healthy services. For a separate, disposable import demonstration, you can
use a different Compose project name from the start, such as
`docker compose -p weather-import-demo up --build`; keep that same `-p` option
on every subsequent command so your usual volumes remain separate.

For the ordinary project name, stop the coordinator and Eurasia wrapper while
leaving PostgreSQL running:

```powershell
docker compose stop server eurasia-source
```

The following command **replaces all observations in the Eurasia source** with
the bundled synthetic CSV. It is appropriate only for the disposable demo
source, or after backing up source data that you want to keep. Replacement is
an explicit choice; do not add it to imports whose existing records must remain.
Run from the project root in PowerShell or a POSIX shell:

```powershell
docker compose run --rm --no-deps -v "${PWD}/examples/import:/imports:ro" eurasia-source import -id eurasia -engine postgres -dsn "postgres://weather:weather_dev@postgres:5432/weather?sslmode=disable" -file /imports/eurasia-synthetic.csv -data-kind synthetic -provenance "Bundled synthetic CSV demonstration" -mode replace-source
docker compose up -d eurasia-source server
```

The one-off container inherits the same network and uses the already running
database. MySQL uses the same pattern with `americas-source`, `-id americas`,
`-engine mysql`, and the DSN from `compose.yaml`. SQLite uses `africa-source`,
`-id africa`, `-engine sqlite`, and `/app/data/africa.db`; the one-off container
inherits the source's named data volume. Stop the relevant wrapper before an
import and restart the coordinator afterward.

Only the local dashboard port is published by the supplied Compose file.
A database connection string containing a Compose service name is reachable
inside that network, not from an ordinary host shell.

## Viewing imported periods

In **Federated query**, use the explicit **From (UTC)** and **Through (UTC)**
inputs when your file covers an older date range than other sources. These
inputs become RFC3339 query parameters and are applied by the SQL adapters.
Both bounds are inclusive. The default latest-hours query is anchored to the
newest stored time across the sources.

In **Forecasts**, select a saved provider city or a CSV-imported city. The server uses that city's own
latest stored observation, even when another source has more recent fixtures.
The optional **History through (UTC)** field lets you choose an earlier cutoff.
At least 48 consecutive hourly records of one data origin are needed. The
model predicts temperature only; it remains an educational baseline on both
sample and external datasets. Origin, provenance, holdout error, and historical
end time remain visible. Importing data does not validate its scientific quality.

The regional overview uses the latest global dataset window, and separates
external records and synthetic records into different regional groups. Older
city data outside that window does not appear as a fresh regional observation.
Coverage counts describe the records actually available, not every place in a
country or the world. A provider-model backtest measures agreement with that
model history; it does not independently validate against station measurements.

## Size and concurrency limits

The CSV importer accepts at most 32 MiB and 100,000 records per batch. Source
`/ingest` accepts one external city and 1–168 records in a 1 MiB JSON body; the
dashboard save uses up to 72 complete past hours. Each source permits at most
10,000 registered locations for this path. The coordinator accepts catalog
responses up to 4 MiB and source query responses up to 8 MiB, with explicit
query windows up to 90 days. It allows at most two dashboard saves concurrently;
the source serializes local writes. A broad query over a large archive may fail
with a visible source-size error; use selective city and time filters. The
fetch-all benchmark is intended for the small included demonstration datasets.
Production archives would need streaming/pagination and a larger query planner.

These transactions are local to one source database. The program does not make
one atomic transaction spanning PostgreSQL, MySQL, and SQLite. It is a federation
of independently managed stores with an explicit ingestion path.
