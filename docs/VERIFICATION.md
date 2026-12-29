# Delivery verification — 4 December 2026

Release **3.0.0 — Worldwide Edition**. This record describes executed checks and
their limits. It covers the final Go source and the supplied Linux executable;
the Windows executable was cross-compiled. Binary hashes are in `BUILD_INFO.json`.

## Executed checks

| Check | Result | Scope |
| --- | --- | --- |
| `go test -race ./...` | PASS | Complete Go suite, including all three SQLite-backed legacy schemas, federation, forecasting, worldwide provider parsing, source upserts, API validation, and concurrent access detection. |
| `go vet ./...` | PASS | Static Go checks on the delivered source. |
| Country registry and routing | PASS | 250 unique entries: 249 assigned ISO country/territory entries plus the explicitly marked XK provider extension; a regional owner for every entry. |
| Actual-provider application workflow | PASS | 29 checks across Jijiga, Thimphu, and Quito, including all three regional stores and full application restart. |
| Final executable dashboard workflow | PASS | Real provider HTTP and regional SQL operations through the final Linux binary: country selection, Jijiga search/weather, history save, dynamic selection, centralized query, and educational forecast. |
| Focused dashboard interactions | PASS | Country filter, coordinate validation including zero, missing values, request races, retry, save feedback, database queries, and plan comparison; provider responses controlled for these cases. |
| JavaScript syntax and DOM references | PASS | `node --check`, 186 unique element IDs, fixed JavaScript references resolved, and zero recorded JavaScript errors in both interaction runs. |
| PostgreSQL integration | PASS | Actual PostgreSQL 17.12: schema/indexes, seed, unit conversions, query pushdown, timestamp bounds, persistent reopen, dynamic worldwide-city upsert, repeated refresh, and provenance. |
| Linux build and execution | PASS | `linux/amd64`, CGO disabled, vendored dependencies, executed through the final dashboard workflow. |
| Windows build | PASS | `windows/amd64`, CGO disabled; successful cross-compilation only. |

Compiler: **Go 1.27.4**. The module declares Go 1.23 as its minimum language
version. Go source dependencies are supplied in `vendor/`; packaged executables
were built with `-mod=vendor -buildvcs=false -trimpath -ldflags='-s -w'`.

The whole race-enabled suite is an execution of the project's automated tests,
not just a compilation check. Provider calls are mocked in ordinary unit tests;
the external integration runs below are recorded separately.

## Actual worldwide application results

The coordinator and three independent source processes ran against fresh SQLite
stores. These cities were deliberately outside the original 46-city fixture:

| City | Country code | Registered city ID | Owning source | Saved rows |
| --- | --- | --- | --- | ---: |
| Jijiga | ET | `geo-333795` | `africa` | 72 |
| Thimphu | BT | `geo-1252416` | `eurasia` | 72 |
| Quito | EC | `geo-3652462` | `americas` | 72 |

For each city, actual provider search returned its location ID. Current model
conditions and seven daily forecast entries loaded successfully. Saving history
committed 72 complete past hourly model records, ending at
`2026-12-04T08:00:00Z`; the displayed current model time was 09:00 UTC at that run.
Retrieval timestamps are preserved in the machine-readable receipt.

Centralized queries retained the external origin flag and model-data provenance.
The selective optimized plan contacted only the owning source. Each saved city
could feed the educational local forecast. Repeating the save within the provider
cache window inserted zero duplicate rows and updated the same 72 city/hour keys.

A complete stop and restart preserved all three new city registrations and their
history. The country registry exposed all 250 entries, and coordinate lookup at
latitude 0, longitude 0 returned provider weather. These checks establish the
implemented on-demand workflow; they do not establish that every settlement name
in the world appears in the provider's index.

See [worldwide-e2e-verification.json](worldwide-e2e-verification.json) for all
29 checks, provider IDs, data timestamps, and the measured benchmark response.

## Final executable and frontend results

The final packaged Linux executable served its embedded HTML and JavaScript.
The test compared those assets with the delivered source, then drove the actual
page through happy-dom while using the real provider and source services.

Six complete frontend checks passed:

1. The default World weather page and 250-entry country selector loaded.
2. A country-restricted Ethiopia search returned Jijiga with provider ID 333795.
3. Current model conditions, seven daily summaries, hourly graph data, and fetch
   time rendered in the DOM.
4. The save button committed actual model history to the Africa SQL source.
5. The updated city selector exposed its `geo-` ID; View saved records returned
   a real 72-row federated result.
6. The educational forecast used that saved external history.

Zero JavaScript errors were recorded. The separate focused interaction run used
controlled provider responses for repeatable missing-value, retry, delayed-response,
coordinate, and UI-state cases. Neither set of mocks is used by the delivered
live weather service. Both receipts are bundled as
[worldwide-ui-verification.json](worldwide-ui-verification.json) and
[worldwide-ui-focused-verification.json](worldwide-ui-focused-verification.json).

These were DOM interaction tests. A real Chromium pixel-layout or screenshot
comparison was not available and is not claimed.

## Measured distributed query optimization

Filter: **saved Thimphu**, final 24 stored hours. One warm-up per strategy was
followed by three paired, alternating, cache-bypassed trials. The values below
come from the median-latency trial for each strategy.

| Measurement | Basic sequential fetch-all | Optimized pushdown/pruning |
| --- | ---: | ---: |
| Elapsed time | 266.378 ms | 72.791 ms |
| Sources contacted | 3 | 1 |
| Canonical rows transferred | 3,816 | 24 |
| JSON response-body bytes | 1,493,765 | 12,769 |
| Final observations | 24 | 24 |
| Source cache hits | 0 | 0 |

The strategies returned identical reconciled observations in all measured pairs.
This run produced a **3.66×** latency ratio and **99.15%** fewer transferred JSON
body bytes. The raw response is in [benchmark-example.json](benchmark-example.json).

Intentional 40/70/90 ms per-source delays are included. They make sequential
network-style waiting visible during a local teaching demonstration; they do not
measure intercontinental latency. Hardware, dataset size, selectivity, database
cache state, and networking change the result. This is one observed experiment,
not a general performance guarantee. `scanned` counts records retrieved through
the SQL driver, not physical database page reads.

## Database and concurrency regressions

The automated suite covers transactional source ingestion in each native legacy
schema, round-trip unit conversions, protected fixture identifiers, source/country
ownership, authenticated requests, invalid/null values, duplicate batch keys,
repeated upserts, rollback, and preservation of unrelated data. It also covers
persistent city registration and dynamically resolving city/country filters.

Federation tests exercise source pruning after registration, cache invalidation,
concurrent metadata reads, stale discovery responses, old in-flight cache writes,
and old circuit-breaker failures after a new save. A health-response regression
uses a city catalog larger than 16 KiB so saved locations do not silently break
source status parsing. API tests validate provider identities and source receipts
before publishing a newly registered city.

Existing CSV-import, data-origin separation, forecast minimum-history, holdout,
and partial-source failure tests remained in the full passing suite. A historical
CSV verification receipt from release 2 is retained as
`postgresql-import-verification.json`; it is previous-release evidence, not a new
release-3 execution claim.

## Actual PostgreSQL result

The optional integration gate ran against **PostgreSQL 17.12** using the real Go
driver and isolated test tables. It verified schema/index creation, 1,440 seeded
canonical rows, normalization, parameterized restrictions, fractional query
bounds, validation, and persistence on reopening. It then registered a city
outside the sample catalog, saved its external model history, refreshed the same
keys without duplication, and queried the stored provenance.

The recorded engine output is in
[postgresql-worldwide-verification.txt](postgresql-worldwide-verification.txt).
Its MySQL subtest explicitly reports **SKIP**, because no MySQL test DSN was set.
The temporary integration services were stopped after testing.

## Explicit execution and data limits

- The Windows x64 executable was cross-compiled successfully but was not executed
  on Windows in this environment. Its launcher starts from its extracted folder.
- The exact Docker Compose stack and a MySQL 8.4 server were not run here.
  PostgreSQL integration used 17.12; the supplied Compose definition uses 16.
  All three engines have real drivers and implementation paths, but a skipped
  engine test is not reported as a runtime pass.
- Country selection, worldwide name discovery, and coordinate weather are
  implemented. Weather loads on demand for the selected location, and only saved
  places enter database queries. The ZIP is not a predownloaded weather archive
  for every city or an exhaustive city gazetteer.
- Saved provider history is weather model data, not direct meteorological station
  measurements. Missing hours/values are skipped rather than fabricated. The
  initial teaching fixtures and sample CSVs remain explicitly synthetic.
- No national meteorological organization's private database or credential was
  supplied. The independent regional stores model heterogeneous legacy systems;
  documented CSV integration accepts authorized datasets under its stated rules.
- Local predictions are educational temperature baselines. Tests establish
  algorithmic behavior and holdout separation, not operational forecasting skill
  or calibrated prediction intervals.
- Actual provider calls succeeded at test time. Availability, indexing, rates,
  and model responses can change independently of this application.

## Reproduce

See [TESTING.md](TESTING.md) for commands and external-engine gates,
[WORLDWIDE.md](WORLDWIDE.md) for the user workflow, and
[PROJECT_GUIDE.html](PROJECT_GUIDE.html) for the complete offline report.
The ZIP contains no working test database or provider credentials. New teaching
stores are created on first startup; selected worldwide cities can then be saved.
