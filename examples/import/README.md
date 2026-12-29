# Import independently supplied legacy weather data

The three CSV files in this directory contain **synthetic teaching examples**,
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

The catalog still lists 46 possible cities, but this imported sample contains
only six: Dire Dawa, Nairobi, London, Tokyo, New York and Sydney. Queries for
other catalog cities return no observations. Forecast coverage reflects the
available histories.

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
Only cities assigned to that source by `catalog.ForSource` are accepted.
To support another city, extend both the catalog and source routing metadata,
then rebuild. This restriction prevents source pruning from silently dropping
an imported city.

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
See `docs/IMPORTING.md` for exact commands; database ports need not be published.

## Validation and replacement behavior

- The complete CSV is validated before the database is opened. Limits are
  32 MiB and 100,000 rows per invocation; larger datasets can use separate
  append batches.
- All observation writes use one database transaction. An insertion error
  rolls back the whole batch, including an explicitly requested replacement.
- Default `-mode append` preserves existing observations. Duplicate city/time
  keys are errors, and the whole batch is rolled back.
- Append refuses to combine synthetic and external records in one source
  database. Use a separate database for a different data kind.
- `-mode replace-source` explicitly replaces **all observations and locations
  owned by the selected source**. Use it only when you intend to discard that
  source dataset and have a backup. An empty CSV cannot clear a database.
- Invalid values, NaN/infinity, unknown stations, wrong headers and duplicate
  input timestamps are rejected. After normalization, temperature must be
  −90..65 °C, humidity 0..100%, wind 0..500 km/h, rainfall 0..500 mm/hour, and
  quality 0..1. These are application validation bounds, not scientific proof.
- Stop the source and coordinator before importing. Restart them afterward so
  cached data, source health counts and date ranges reflect the new dataset.
  Existing imported data remains unchanged across subsequent restarts.

An import is a local database integration operation. It does not create a live
subscription to an agency, and it does not fetch new weather automatically.
