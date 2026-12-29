# Presentation and defense guide

## A short introduction you can explain in your own words

“My project is a Global Weather Forecasting Database implemented in Go. It provides worldwide country/city weather search and one query interface over three independently managed regional databases. I can select a city, obtain its provider forecast, and save its past weather model history into the appropriate regional database. The databases have different schemas and units, so source adapters convert them into one canonical record. The coordinator optimizes queries, resolves overlapping records, and supplies stored history to an educational forecast. I can show source failure and compare two query plans with actual measurements.”

Then clarify the deployment and data: “The simple demo uses three independent SQLite databases. The full deployment configuration uses SQLite, PostgreSQL, and MySQL. Fresh databases and supplied CSV examples are synthetic. World weather uses Open-Meteo model data and geocoding; saved history is model output, not station measurements. I can also import permitted legacy exports with explicit origin and provenance. Worldwide search is on demand; all cities are not downloaded at startup.”

## A 7–10 minute demonstration

| Stage | What to show | What it proves |
| --- | --- | --- |
| 1. World weather | Country selector, a city outside the sample catalog, and its forecast | Worldwide provider discovery and weather by coordinates. |
| 2. Save and query | Save that city's model history, then query its returned `geo-` identity | On-demand ingestion, persistent registration, and centralized access. |
| 3. Architecture and mapping | Three source services and Celsius/Kelvin/Fahrenheit schemas | Local autonomy plus syntactic and semantic heterogeneity. |
| 4. Query optimization | The saved city or Dire Dawa under both plans | Dynamic source pruning, less transfer, and equivalent output. |
| 5. Overlap | Query London or Cairo fixtures and inspect conflicts | Deterministic reconciliation with provenance. |
| 6. Failure | Disable a source, query again, and restore it | Explicit partial results and recovery. |
| 7. Prediction | Local forecast, holdout error, and regional temperature outlook | How integrated stored history feeds an educational prediction. |
| 8. Scope | Provider/model labels, saved-city counts, and runtime verification | Honest coverage, data origins, and deployment claims. |

For an import demonstration, prepare a separate database using [IMPORTING.md](IMPORTING.md), then show the native CSV header, import receipt, normalized values, and provenance. Supplied examples remain synthetic even after import.

Choose a location such as Kampala or Kathmandu for the worldwide save demonstration, verify its actual search result, and keep the resulting ID. If internet access is unavailable during the presentation, previously saved histories and the teaching fixtures still demonstrate the database system; explain that current provider lookups require internet access.

Use actual measurements from your run. Never memorize a speedup value from another computer as if it were guaranteed.

## Questions and short answers

### 1. What is a heterogeneous multi-database system?

It integrates autonomous databases that differ in DBMS product, schema, data representation, or semantics. In the full deployment, this project integrates SQLite, PostgreSQL, and MySQL while preserving different local schemas.

### 2. Why is this more than one database with multiple tables?

Each source has its own database, process/service endpoint, connection, and lifecycle. The coordinator sends independent requests and can receive a failure from one source while another still responds.

### 3. Does running all services on one laptop count as distribution?

It demonstrates independently addressable processes and network-mediated query execution on one host. It does not claim geographic distribution. The same interfaces can connect services on multiple hosts, but that deployment must be performed and tested separately.

### 4. What is heterogeneous in the simple demo?

The schemas, attribute names, units, and timestamp formats are heterogeneous. The database engine is SQLite for all three sources in that convenience mode. Use the full Docker deployment to demonstrate heterogeneous DBMS products.

### 5. What integration strategy did you use?

A mediator/wrapper architecture with global-as-view mappings. The canonical record is expressed through local source fields; wrappers normalize those fields and the mediator combines the results at query time.

### 6. Why not copy everything into one database?

A warehouse is a valid alternative, but it introduces a refresh process and a central copy. This project's goal is federated query over autonomous sources, so sample, imported, and saved provider records stay in the regional databases. The coordinator caches responses temporarily and keeps routing metadata rather than a complete authoritative weather copy.

### 7. Give examples of schema and semantic conflicts.

`city_name`, `municipality`, and `place_name` represent the same concept under different names. `air_c`, `temperature_k`, and `temp_f` represent temperature in different units. One source stores Unix seconds while others store UTC timestamp strings.

### 8. What is the global schema?

A canonical observation contains city identity, geographic labels and coordinates, UTC time, Celsius temperature, percent humidity, km/h wind, mm precipitation, source ID, quality, and data provenance.

### 9. How are conflicting observations handled?

Rows are grouped by canonical city ID and exact UTC timestamp. An externally imported row wins over a synthetic fixture. Within one origin, higher quality wins, then lexicographic source ID. The selected source, provenance, and overlap statistics remain visible. The original source records are not overwritten.

Saved provider IDs begin with `geo-` and remain distinct from sample IDs. Equal city names alone do not trigger reconciliation or overwrite a fixture.

### 10. What is predicate pushdown?

It means executing a selection such as “country is ET and time is in this window” at the source database before returning rows. This can reduce records transported to the coordinator.

### 11. What is source pruning?

The coordinator discovers actual source membership through `/cities` and skips databases that cannot contain the requested city or region. It refreshes this metadata at startup and on `/api/meta`; a save immediately registers the committed city and invalidates that source's query cache. Overlapping fixture cities remain included. If metadata is unavailable, unknown locations are handled conservatively rather than pruned because they are absent from the original catalog.

### 12. Why does Go help?

Go's goroutines and HTTP/database libraries make it practical to issue independent requests concurrently and handle cancellation. The program can be compiled into an executable and embed its browser assets.

### 13. What is the difference between the two query plans?

The basic plan fetches all sources sequentially, then filters centrally. The optimized plan prunes irrelevant sources, pushes filters into source SQL, and requests independent sources concurrently. Both must yield equivalent reconciled results when the sources are healthy.

### 14. How do you measure improvement?

The benchmark runs three paired, alternating, cache-free trials. It compares median elapsed time, transferred records, and result equivalence. Artificial source delays are disclosed, and speedup depends on the query and environment.

### 15. Is this a cost-based optimizer?

It is a transparent rule-based optimizer. It does not enumerate arbitrary joins or estimate complete physical execution costs. It demonstrates useful distributed techniques that can later be extended with source statistics and a cost model.

### 16. What happens when a source fails?

The coordinator records the failure, bounds waiting, and returns the healthy portions with warnings. When eligible cached data is used, it is marked as cached or stale. A circuit can temporarily limit repeated attempts until recovery.

### 17. Does it guarantee global ACID transactions?

No. Seeding, CSV import, and each provider-history save use a transaction in one source database. A save validates its full batch and commits the city and its observations together. Federated queries do not implement atomic multi-region writes or a globally synchronized snapshot.

### 18. What forecasting algorithm is used locally?

A 24-hour seasonal baseline with bounded average daily temperature drift. It repeats the previous daily cycle and adjusts for observed day-to-day change. The horizon is 1–48 hours.

The city endpoint uses that city's latest stored period, with an optional historical cutoff. It requires at least 48 consecutive hourly records and rejects mixed synthetic/external training. For the regional outlook, forecasts must end their training history at the common dataset time; future daily means are grouped by continent and origin. Observation, trend, and forecast coverage are reported. This outlook predicts sample-city temperature, not future rainfall.

### 19. How is forecast quality evaluated?

The last 24 hourly observations are withheld. The model uses earlier observations to predict those hours, and the app reports MAE and RMSE. This prevents using the held-out values as training input for that evaluation.

The target's origin matters: a backtest on synthetic data evaluates a teaching sequence, while a backtest on saved provider history evaluates agreement with past model output. Neither alone is independent validation against station observations.

### 20. Can you claim this predicts real global weather accurately?

No. The offline fixtures are synthetic, and saved provider history is external model output, but the local baseline remains educational. Operational weather prediction needs validated observations, atmospheric models, and broader evaluation. A held-out error on one short dataset does not establish operational accuracy. World weather displays the external provider's separate forecast.

### 21. Is a regional mean the global average temperature?

No. It is an equal-weight summary of the represented cities within one continent and origin. Synthetic and external observations have separate summaries. The future regional value averages eligible city forecasts and reports their coverage; incomplete trends or predictions are not treated as measured zero change. These statistics are not area-weighted and do not represent all land and ocean coverage. Precipitation describes observed mm/hour, not predicted rainfall.

### 22. Are real national legacy systems connected?

No national agency credentials or private systems are included. The three schemas represent legacy systems; their SQL adapters and transactional importer can load permitted external exports with provenance. The network integration retrieves provider forecasts and can save provider model history into those schemas. Direct national database integration would require permission, access, mapping, and validation.

### 23. What makes the project global?

The opening weather interface has 250 country/territory entries: 249 assigned ISO entries plus the documented provider extension `XK`. It searches cities internationally and supports coordinate forecasts. A verified search result can be saved even when absent from the 46-city sample catalog. The database's global query combines records actually stored across the regional sources; it does not imply every city has already been saved.

### 24. What would you improve next?

Connect approved real observation sources, strengthen station identity matching, collect source statistics, add paginated streaming queries, evaluate against real historical observations, add deployment authentication, and test multi-host operation. These are future extensions rather than completed claims.

### 25. How do imported files enter the federation safely?

The CSV command validates native column names, units, ranges, timestamps, and fixed sample-catalog membership before writing. It requires a declared origin and provenance. Append is the default: duplicate keys or mixing origins in one source fail without partial writes. Explicit `replace-source` replaces that source's observations and locations in a local transaction, including saved provider cities if present. The source and coordinator are restarted after a CSV import. Online provider saves use a separate per-city path and refresh their own metadata without a restart.

### 26. Why might two cards show the same continent?

They represent different data origins. Keeping an external dataset separate from synthetic fixtures prevents an invented sample temperature from changing the imported dataset's regional average. Coverage counts also show whether a complete daily trend or a current forecast is available.

### 27. Does “worldwide” mean every city is already downloaded?

No. Countries and territories are packaged selector metadata. City search and weather retrieval happen on demand. The provider's capped search results are not a complete settlement enumeration. Coordinate forecasts cover places that name search cannot find. Save the cities whose historical records you want to query locally; there is no automatic worldwide bulk downloader.

### 28. What is the weather of an entire country?

A country contains many locations with different weather. In this application, choosing a country narrows city search or filters its stored records. It does not assign one country's temperature to every city or represent the whole country using its capital's weather.

### 29. What exactly does saving a city do?

The browser sends only the selected provider location ID. The coordinator resolves it again, obtains up to 72 complete past hourly model records, and routes the batch using canonical country metadata. The source validates it, converts values into its own native units, and upserts city/hour keys in a transaction. Repeat saves update existing keys without duplication. The city is discoverable after restart and its source cache is invalidated immediately after saving. The seven-day future forecast is not inserted as observed history.

### 30. Why can a source contain both origins while forecasts reject mixtures?

The source may hold synthetic sample IDs and distinct external `geo-` IDs safely. Provenance is stored per row. A local forecast requires one city history with a single origin, and regional averages separate origins. The older CSV append command keeps its stricter whole-source policy; it is a different ingestion workflow.

### 31. What are the practical limits?

The online source endpoint accepts 1–168 rows for one city per batch, with a maximum of 10,000 registered locations per source. The dashboard requests up to 72 past hours. A source query response is limited to 8 MiB, so large archives need selective filters. These boundaries make the teaching implementation bounded; a production worldwide archive would need streaming, pagination, retention, access control, and additional capacity planning.

## Before your defense

Start the app in advance and inspect stored dates and data origins. Practice a city search/save, a precise saved-ID query, and a broad stored-data query. Verify that you can explain one SQL mapping and one unit conversion from the source code. Keep the architecture and schema documents open. Use [VERIFICATION.md](VERIFICATION.md) for executed checks: PostgreSQL integration testing is distinct from an executed full Docker/MySQL deployment. Run the latter before claiming it worked in your presentation environment.
