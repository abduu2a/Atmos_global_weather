# Requirements and assignment traceability

## Problem statement

Meteorological organizations retain weather records in different database products and legacy schemas. A user should be able to ask a centralized question without knowing each regional table layout, unit system, or database address. The system must preserve local ownership while integrating data for comparison and prediction.

This Go project combines a worldwide weather interface with a three-source database federation. **World weather** is the opening page: choose a country or territory, search for a city, or enter coordinates to obtain a provider weather forecast. A selected provider city can have its recent weather model history saved into the appropriate regional legacy database, making that city available to the centralized query and local forecasting system. The country selector has 250 entries: 249 assigned ISO country/territory codes and the explicitly identified provider extension `XK`.

Fresh databases also contain 46 clearly labelled synthetic sample cities so the database demonstration works offline. The legacy CSV importer accepts permitted exports in the three documented schemas. No access to national agencies' private systems is claimed. The APIs, SQL stores, integration mappings, concurrent execution, ingestion, provenance, and dashboard are implemented components.

## Assignment mapping

| Assignment requirement | Implementation | Demonstration evidence |
| --- | --- | --- |
| Weather data from countries and cities worldwide | Country/territory selector, international city search, coordinate forecast, and on-demand saving of a selected city's recent model history | World weather, `/api/countries`, `/api/live/search`, `/api/world/save` |
| Legacy-system integration | Three native schemas with different names, units, and timestamps; transactional provider-history ingestion and legacy CSV import | `internal/source`, [DATABASES.md](DATABASES.md), [IMPORTING.md](IMPORTING.md) |
| Centralized query | Go coordinator combines stored records from relevant autonomous sources under one geographic/time filter | `/api/query`, stored database views |
| Predict weather patterns | Live provider forecasts for selected coordinates; educational temperature baseline over stored history; regional outlook grouped by continent and data origin | World weather, Forecasts, regional summaries |
| Heterogeneous multi-database systems | Separate source services; full deployment configures SQLite, PostgreSQL, and MySQL | Compose configuration and native schemas |
| Database integration strategies | Global-as-view mediator, source wrappers, canonical schema, query-time integration, and local ingestion | [ARCHITECTURE.md](ARCHITECTURE.md) |
| Distributed query optimization | Dynamic source discovery, source pruning, SQL predicate pushdown, concurrent requests, basic-plan comparison | `/api/benchmark`, execution plans, transfer measurements |
| Go implementation | Go coordinator and source services, HTTP APIs, SQL drivers, concurrency, embedded dashboard | `go.mod`, source code, tests |

## Functional requirements

1. Open with worldwide country/city selection and allow weather requests for any valid latitude/longitude, subject to the external provider's availability.
2. Expose the complete packaged country/territory selector, country-filtered name search, and a coordinate fallback when a settlement name is absent from search results.
3. Save a verified provider city's latest available complete past hourly model records, up to 72 hours, into one regional source using its native schema and units.
4. Keep saved cities and observations across restart. Rediscover actual source city metadata for routing and query controls.
5. Return normalized stored weather records filtered by city, country, continent, and time. A centralized query reads saved records; it does not implicitly download every place in a country.
6. Make source identity, synthetic status, provenance, quality, timestamps, and failures visible.
7. Seed reproducible fixture data without overwriting an existing source database. Use distinct `geo-<provider ID>` identities for saved provider cities, including when a fixture has the same display name.
8. Preserve local schemas and source ownership. Validate an entire ingestion batch and commit its location and observations in one local transaction.
9. Resolve overlapping city/time observations deterministically: external rows before fixtures, then quality, then source ID.
10. Compare the basic and optimized plans against the same logical query, with result-equivalence and measured transfer/latency statistics.
11. Return explicit partial results when a source fails and recover when it returns. CSV export must reject a degraded query instead of exporting an apparently complete file.
12. Generate an educational temperature forecast from sufficient consecutive stored history, report a holdout error, and aggregate eligible city forecasts by continent and origin.
13. Keep synthetic and external data separate within forecast training and regional averages. A source may contain both origins under distinct identities; a forecast may not mix them into one history.
14. Import legacy CSV data with required origin/provenance, strict unit/range and fixed sample-catalog validation, duplicate-refusing append, and explicit whole-source replacement.

## Quality requirements

- **Reproducibility:** deterministic offline fixtures, stable reconciliation, repeat saves that update existing city/hour keys.
- **Portability:** packaged executables for the easy demo and container definitions for the full database configuration.
- **Explainability:** visible execution plans, native unit mappings, provider attribution, provenance, validation failures, and observation dates.
- **Resilience:** bounded requests, visible provider errors, safe routing when source metadata is unavailable, and honest partial-result status.
- **Usability:** one dashboard URL, worldwide search, keyboard-accessible controls, useful empty/error states, and clear startup instructions.
- **Integrity:** parameterized queries, finite numeric/range validation, verified provider identity, authenticated source ingestion, local transactions, and immutable city ownership.

## Scope and limits

Worldwide access is **on demand**. The package does not contain a complete city gazetteer or predownloaded weather for every settlement. City search returns provider matches, with a requested limit of at most 100; it is not an exhaustive country enumeration. Coordinate requests support places that name search cannot find. A country selection narrows location search; it does not imply that a large country has one meaningful weather temperature. The registry's provenance and `XK` extension are documented in [country data sources](../internal/geography/DATA_SOURCES.md).

Provider history is external **weather model data, not station measurements**. Its `quality=0.8` is a documented import convention, not a scientific confidence score. The live provider forecast and the project's local baseline are separate prediction methods. Comparing the baseline with held-out provider model history measures agreement with that history, not independently verified forecast skill against ground observations.

The federation performs distributed reads and single-source writes. It does not implement two-phase commit, consensus, global serializability, cross-source atomic writes, or a full SQL parser. Local seeding, CSV import, and provider-history ingestion use local transactions. The optimizer is rule based; its row counters and elapsed times are not physical page-read counts or DBMS cost estimates.

The source ingestion endpoint accepts at most 168 records per batch and at most 10,000 stored locations per source. The dashboard save path requests up to 72 complete past hourly records. A coordinator source-query response is bounded at 8 MiB; explicit query windows are bounded at 90 days. Large worldwide archives would require pagination, retention, stronger deployment controls, and a more extensive planner. Saving every city automatically is not implemented.

## Acceptance criteria

- The normal launcher starts the coordinator and three source services; World weather is the initial dashboard page.
- The country selector exposes 250 documented entries, and search supports a selected country plus locations outside the 46-city sample catalog.
- Valid coordinate weather works without requiring a fixture city ID; provider failures remain visible.
- Saving a searched city validates its provider identity on the server, preserves native source units, and makes the returned `geo-` ID queryable and forecastable when its history is sufficient.
- Saving the same city/hour again updates that key without duplicating it or changing unrelated fixture/import rows.
- Saved city metadata survives restart and participates in optimized source pruning; a successful save invalidates that source's cached query fragments.
- Each source has its own process and persistent database. The full deployment configuration assigns SQLite, PostgreSQL, and MySQL separately.
- A fresh offline fixture set covers all six inhabited continents. A selective optimized query returns equivalent reconciled rows while transferring fewer records than the basic plan.
- An unavailable source produces warnings and explicit partial status. Recovery restores usable source responses.
- The forecast reports its actual data period, origin, provenance, holdout error, and educational limitations; mixed-origin training is rejected.
- Regional outlooks separate origins, disclose observed/trend/forecast coverage, and keep observed precipitation distinct from future temperature predictions.
- CSV validation or duplicate append failures do not partially write observations. CSV append retains its whole-source origin restriction; per-city provider ingestion intentionally permits distinct external `geo-` IDs alongside sample IDs.
- Runtime claims follow [VERIFICATION.md](VERIFICATION.md). Configuration and compiled drivers alone do not demonstrate an executed Docker or MySQL deployment.
