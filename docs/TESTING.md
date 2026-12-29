# Verification and testing guide

## Automated test commands

Run from the directory containing `go.mod`:

```sh
go test ./...
go vet ./...
```

The tests create temporary SQLite databases and local HTTP test servers; the offline test suite does not need live weather-provider credentials. A supported C compiler is needed for Go's race detector even when the normal executable can be built with `CGO_ENABLED=0`:

```sh
go test -race ./...
```

Do not describe an unexecuted command as a passing test. Actual delivery verification is recorded in [VERIFICATION.md](VERIFICATION.md).

## Test coverage by concern

| Concern | Important assertions |
| --- | --- |
| Unit conversion | Celsius/Kelvin/Fahrenheit, humidity fractions, m/s/knots/mph, and inches normalize correctly. |
| Three legacy schemas | Each SQLite-backed schema can seed, query, join its local tables, and return canonical records. |
| Predicate pushdown | City/country/time restrictions return the correct subset through SQL, not only through frontend filtering. |
| Query safety | User text remains bound data; a SQL-injection-like value does not broaden or damage the query. |
| Persistence | Restarting a source preserves existing reference time, observations, and dynamically saved city metadata. |
| Validation | Invalid observations and bad time windows are rejected or reported. |
| Conflict resolution | External rows outrank teaching fixtures; rows of one origin resolve by quality and source ID. |
| Plan equivalence | Basic and optimized plans return equivalent normalized, reconciled records. |
| Partial failure | Failed sources yield explicit errors/degraded status; healthy sources remain usable. |
| Recovery | Restoring a source allows successful queries again; circuit/cache status is visible. |
| CSV import | Native units, explicit origin/provenance, catalog membership, duplicate/invalid row rejection, rollback, safe append, and source replacement. |
| Worldwide country registry | 249 assigned ISO entries plus the explicitly marked `XK` extension; unique codes and a regional storage owner for each supported entry. |
| Worldwide search and forecast | Country/count validation, provider-result filtering, valid coordinate requests, current/hourly/daily data, and clear network/provider errors. |
| Provider history | Only complete past hourly model records enter saved history; missing values do not become zero, provenance remains explicit, and cached future forecasts cannot become history merely as time passes. |
| Online source ingestion | All native-unit round trips, authenticated JSON, non-null values, correct country ownership, protected identities, idempotent upsert, full rollback, and preservation of unrelated sample records. |
| Dynamic discovery and routing | New countries/cities participate in source pruning; registered source catalogs survive coordinator restart; failed discovery produces warnings and conservative routing. |
| Coordinator save | Only a verified positive provider ID is accepted; browser metadata cannot set ownership; history routes to the correct source and the save receipt matches the batch. |
| Concurrent metadata/cache behavior | Ingestion, health, catalog, and query reads are synchronized; saves invalidate affected cached fragments and older requests cannot repopulate them. |
| Forecast correctness | Seasonal cycle and drift, minimum consecutive history, nonfinite temperatures, mixed-origin rejection, provenance, and output length. |
| Regional integrity | Separate synthetic/external averages, complete-window coverage, and no projection from a city whose history ends before the regional anchor. |
| Backtest integrity | Held-out values do not enter the model used to predict that holdout. |
| Live input validation | Invalid coordinates, too-short searches, unknown country codes, and invalid result counts are rejected before provider calls. |

The included Go test files are the authoritative executable coverage. This matrix also states useful acceptance properties; it does not imply that every UI interaction or every external database engine was tested by `go test` alone.

## Local end-to-end checklist

1. Start the project using the normal launcher. Confirm that the coordinator and three source services start.
2. Open the dashboard. Confirm **World weather** is the initial page and its country selector is available. Open **Database overview** and inspect the saved/fixture origin labels, source status, and stored timestamps. A new untouched fixture set has 46 unique sample cities.
3. Query Dire Dawa. Confirm only the intended city is returned and values use °C, %, km/h, and mm.
4. Query each of the six continents. Confirm nonempty results while all sources are healthy.
5. Query London, Cairo, and Sydney. Confirm that overlaps resolve and the selected source remains visible.
6. Compare plans for Dire Dawa. Confirm equal final results and lower record transfer under the selective optimized plan.
7. Compare a broad query. Record actual durations; do not assume every query has the same speedup.
8. Export a filtered CSV and inspect its headers and data labels.
9. Generate a local forecast. Confirm the historical end time, requested horizon, holdout error, and educational label.
10. Disable Eurasia. Inspect the failed source, warnings, partial status, and any marked stale cache fallback.
11. Restore Eurasia and rerun the query. Confirm recovery.
12. Stop the launcher with Ctrl+C. Confirm the source children no longer occupy their ports.
13. Restart. Confirm persisted data still uses its actual stored time and previously saved `geo-` cities remain discoverable.
14. Test a narrower browser width. Confirm navigation and query controls remain reachable.

## Worldwide save acceptance checklist

Run with internet access and a local configuration in which saving is enabled. The offline unit tests use controlled provider responses; this checklist exercises the actual provider separately.

1. Fetch `/api/countries`. Confirm `count` is 250, `iso_assigned_count` is 249, and `XK` is identified as the provider extension rather than an assigned ISO entry.
2. Choose a country and search for a city outside the original sample catalog, such as Kampala in Uganda or Kathmandu in Nepal. Verify the result's country, coordinates, and provider ID. Try a same-name place search and confirm the country filter still applies.
3. Open the city's weather. Inspect current/hourly values, daily outlook, UTC units, provider attribution, and fetch/cache times. Test a valid coordinate directly as a separate lookup.
4. Select the identified city and save its history. Record the returned `geo-` ID, owning source, inserted/updated counts, latest time, and number of rows. Expect up to 72 available complete past hourly model records, not future forecast points or fabricated missing hours.
5. Query that precise ID through both plans. Confirm equivalent normalized output, provider provenance, `is_synthetic: false`, correct country identity, and appropriate source pruning. Verify existing sample/import records are unchanged.
6. Repeat the save while the same provider history is cached. Confirm the same keys update without duplicated rows. If time has advanced, distinguish genuinely new hourly keys from updates.
7. Open `/api/meta`, source `/cities`, and source health. Confirm the new registered city, source counts, and per-city latest time agree. A source with teaching fixtures plus saved provider cities should report both origins.
8. Generate a local forecast for the precise `geo-` ID if at least 48 consecutive hours are available. Confirm external model-history provenance and educational evaluation notes; sample and provider histories must not merge under the same display name.
9. Restart the source and coordinator without deleting data. Confirm the saved city remains in dynamic selectors and can be queried with an optimized plan.
10. Disable the owning source and attempt another save. Confirm a visible failure and no success receipt. Restore the source. Provider network failure should also remain visible while offline queries to healthy stored data continue to work.

These checks establish on-demand location access and ingestion. They do not establish a complete downloaded catalog of every city, a country-wide weather average, or direct access to national station databases. When testing malformed source batches, use a disposable database and token; the automated tests already cover rollback, null values, source mismatch, and protected city identity.

## Legacy-import acceptance checklist

Follow [IMPORTING.md](IMPORTING.md) with a separate test data directory so the ordinary demo remains available. The supplied example CSV values are synthetic and must use `--data-kind synthetic`.

1. Import each native schema into an empty source database and inspect its import receipt and canonical query values. Confirm native Fahrenheit/Kelvin/wind/rain conversions and stored provenance.
2. Re-import identical records in append mode. Confirm failure and unchanged row counts; no existing observations should be overwritten.
3. Try an invalid native header, city outside the fixed CSV membership, invalid range, missing provenance, or mixed-origin append. Confirm rejection and unchanged observations. This is the CSV command's whole-source origin policy; online ingestion of a distinct external `geo-` city intentionally follows a different policy.
4. Use explicit `replace-source` in the test database. Confirm that source's observations and locations are replaced, including any saved provider city in that disposable source, while other sources remain intact. Inspect the receipt's removed/imported counts.
5. Restart the sources and coordinator. Confirm source origin counts and per-city timestamps match the new records.
6. Query an older archive using explicit `since`/`until`, then forecast one imported city. Confirm the forecast uses that city's period and reports its origin and provenance.
7. When testing external flags, use a clearly labelled automated fixture or a dataset you are permitted to use; changing a flag does not make synthetic example weather real.
8. With sources of different origins, confirm regional cards remain separate and a mixed-origin city history cannot silently train one forecast.

These steps are acceptance checks to reproduce. Only the actually executed subset belongs in the delivery verification record.

## Full-engine integration checklist

The quick demo tests three separate SQLite databases. To establish runtime interoperability with **PostgreSQL and MySQL**, run the Docker deployment and repeat representative tests there:

```sh
docker compose up --build
docker compose ps
```

Confirm all six services are running: PostgreSQL, MySQL, three wrappers, and the coordinator. Check `/api/sources` for actual SQLite/PostgreSQL/MySQL engine labels. Run global stored-data, per-city, overlapping-city, and benchmark queries. Save a provider city into each regional owner, repeat each save, and verify native storage plus normalized output. Recreate source containers without removing volumes and confirm both observations and registered cities persist.

Useful inspection commands:

```sh
docker compose logs --tail=100 eurasia-source americas-source server
docker compose exec postgres psql -U weather -d weather -c "SELECT COUNT(*) FROM legacy_reading;"
docker compose exec mysql mysql -uweather -pweather_dev weather -e "SELECT COUNT(*) FROM wx_report;"
```

Each newly seeded fixture source includes one deliberate invalid row, so a raw SQL count differs from valid canonical observations. Before any save or import, a fresh complete fixture set has 3,600 valid local rows plus three invalid rows; reconciliation produces 3,312 unique valid city-hours over 72 hours. Saved cities increase these counts and remain distinct from sample IDs. Imported sources have the counts declared in their receipts; original fixture totals no longer apply after ingestion or replacement.

When finished, `docker compose down` stops the containers while retaining named volumes. Do not add `-v` if you intend to preserve their databases.

### Opt-in database-driver integration test

`internal/source/integration_test.go` includes a real-engine gate. Set `WEATHER_TEST_POSTGRES_DSN`, `WEATHER_TEST_MYSQL_DSN`, or both, then run:

```sh
go test -v ./internal/source -run TestExternalDatabases
```

Each configured engine receives uniquely prefixed test tables. The test creates and drops only those tables, leaving ordinary source tables untouched. Credentials need table/index creation, SELECT, INSERT, UPDATE, and DROP within the test database; creating a database is not required. An unset variable causes that engine's subtest to skip, which must not be reported as a pass.

Use a DSN reachable from where the test is running. The supplied Compose file deliberately publishes neither PostgreSQL nor MySQL to the host, so its service-name DSNs are usable inside the Compose network, not from an ordinary host shell. A Go container attached to that network or an explicit local port override can provide the required access.

The integration gate checks real schema creation/indexing, fixture seeding, normalization, selective SQL predicates, time bounds, and persistence on reopening. It also registers a city outside the sample catalog, performs native-unit provider-history upserts and a repeated refresh, and queries the dynamic city with its external provenance. It supplements the SQLite suite rather than being silently replaced by it. The delivered verification record identifies the executed PostgreSQL integration and any skipped MySQL/full-stack checks separately.

## Benchmark interpretation

Record the logical filter, dataset size and sample reference time, deployment mode, injected delay settings, trial count, basic median, optimized median, transferred rows, and equivalence result. Three paired alternating trials reduce simple ordering effects but do not constitute a statistically exhaustive performance study.

The supplied 40/70/90 ms source delays are intentional. They illustrate how serialized network wait can dominate local query latency. Distinguish this experiment from measuring real wide-area weather systems. The row-transfer reduction remains meaningful even when a small dataset makes elapsed times noisy.

## Provider smoke test

Search a city outside the fixture catalog with an explicit country, select a returned location, and request its weather. Confirm attribution, current/hourly/daily fields, and UTC units are visible. Save history only for a selected provider result, then query the receipt's ID. Direct coordinate weather should work without a fixture ID. Disconnecting the internet should produce a clear provider error while stored database queries remain usable; an already cached response can remain available until its cache expires.

External provider responses change, so deterministic unit tests should not assert a fixed current temperature or require the provider to be online. A live smoke test establishes only that the integration worked at the time it was run.

## Delivery verification record

[VERIFICATION.md](VERIFICATION.md) records the checks actually executed during packaging and any checks unavailable in that environment. The instructions above remain a reproducible checklist for running the project on your own computer.
