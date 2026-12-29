# Architecture and DDBMS design

## 1. System boundary

The system contains a central Go coordinator, three independent Go source services, and three regional databases. A browser communicates only with the coordinator. Every source translates a canonical filter into its own SQL schema, executes it locally, validates the rows, and returns normalized observations. The coordinator plans the distributed work, reconciles overlaps, and exposes the result and its provenance.

The opening **World weather** page adds international country/city search and coordinate weather through Open-Meteo. The packaged selector has 249 assigned ISO country/territory entries plus the documented `XK` provider extension. A selected search result can be saved: the coordinator independently verifies its provider identity, obtains recent past model history, and writes it through the owning source's authenticated ingestion endpoint. A normal forecast lookup is read-only; saving makes that city's history part of the federation.

In easy demo mode, the source processes each own a separate SQLite file. In the full deployment, Africa uses SQLite, Eurasia uses PostgreSQL, and the Americas/Pacific source uses MySQL. Both modes exercise network requests and independent service failure. Different DBMS products are demonstrated by the full deployment.

```mermaid
flowchart TB
    UI["Browser dashboard"] --> C["Go coordinator"]
    C --> P["Planner, concurrent execution, reconciliation"]
    P --> A["Africa adapter service"]
    P --> E["Eurasia adapter service"]
    P --> M["Americas and Pacific adapter service"]
    A --> AS["SQLite: station and met_observation"]
    E --> ES["PostgreSQL: legacy_site and legacy_reading"]
    M --> MS["MySQL: wx_location and wx_report"]
    C --> F["Local forecast and sampled-region analysis"]
    C --> L["Open-Meteo search, forecast and past model data"]
```

The diagram shows the full deployment configuration. Replace the PostgreSQL and MySQL storage nodes with separate SQLite files for quick demo mode; their legacy schemas and units remain different. Source wrappers serve both normalized reads and validated single-city ingestion. See [VERIFICATION.md](VERIFICATION.md) for the distinction between executed integration tests and an unexecuted full Docker/MySQL runtime.

## 2. Integration strategy

The architecture is a **mediator/wrapper federation using global-as-view mappings**. The global weather record is defined in terms of the source schemas, and each adapter implements that mapping. Users work with canonical fields such as `temperature_c`, while the local sources retain `air_c`, `temperature_k`, or `temp_f`.

This is primarily query-time integration. There is no central warehouse containing a complete copy of all source observations. Fresh regional databases receive labelled teaching fixtures. Provider-history saves register arbitrary supported geocoded cities and write external model data into one regional native schema. The CSV command separately loads a permitted legacy export for cities in the fixed sample catalog, with declared origin and provenance. The coordinator's transient response cache is not an authoritative global database.

| Strategy | Role in this project |
| --- | --- |
| Schema integration | Map table/column names into one canonical observation type. |
| Semantic integration | Standardize units, country identity, timestamp interpretation, and quality. |
| Virtual integration | Query autonomous sources when a user asks a question. |
| Record reconciliation | Resolve shared city/time rows deterministically. |
| Local file ingestion | Validate a legacy CSV and commit its records to one source database; preserve the native units and declared provenance. |
| On-demand provider ingestion | Verify one provider city, fetch complete past model records, convert canonical units into its regional native schema, and upsert by city/time. |
| Materialized integration/ETL | Local ingestion is supported; there is no central global historical warehouse. |

## 3. Autonomy and distribution

The regional services own their database connections, seed transactions, and local ingestion/import transactions. The coordinator cannot directly bypass the wrapper to read its tables. A source can be stopped independently, and its database remains separate. Source addresses can be changed in coordinator configuration without changing the canonical query API.

CSV imports retain fixed sample memberships. Provider-city ingestion uses the embedded country registry: Africa belongs to `africa`; Europe and Asia to `eurasia`; North America, South America, Oceania, and Antarctica to `americas`. This is storage routing, not a claim of national agency ownership. Source validation prevents a saved ID from moving to a different country or materially different coordinates. The metadata endpoint returns actual registered locations for query routing.

Running several services on one computer does not create geographical separation. It does exercise distributed execution over HTTP, independently addressable services, separate process lifecycles, and partial-failure behavior. Docker provides the additional heterogeneity of three distinct database engines. The architecture can be deployed on several machines, but this package does not claim that such a deployment has been performed.

The federation performs distributed reads and single-source writes. It does not implement an atomic write spanning sources, global locks, a global transaction log, two-phase commit, consensus, or a cross-source ACID guarantee. Each response represents independently read source data, not a globally synchronized snapshot.

## 4. Query path

```mermaid
sequenceDiagram
    actor User
    participant API as Coordinator
    participant Source as Relevant source service
    participant DB as Local legacy database
    User->>API: Filter by city, region and time
    API->>API: Validate filter and select candidate sources
    par Concurrent request for each selected source
        API->>Source: Canonical predicate and time range
        Source->>DB: Parameterized SQL using local names
        DB-->>Source: Local rows in legacy units
        Source->>Source: Validate and normalize
        Source-->>API: Canonical observations and source statistics
    end
    alt Source fails or times out
        API->>API: Record failure and expose partial status
    else Source succeeds
        API->>API: Reconcile duplicate city and time keys
    end
    API-->>User: Rows, execution plan, statistics and warnings
```

## 5. Optimization

The basic plan intentionally contacts every source sequentially and fetches its available records before central filtering. The optimized plan uses dynamically discovered source city metadata to avoid irrelevant sources, sends the geographic/time predicates to the selected sources, and executes independent requests concurrently. Country and city filters match all registered source locations, including `geo-` IDs outside the original 46-city fixture catalog.

| Optimization | Implementation effect | How to observe it |
| --- | --- | --- |
| Source pruning | Use discovered source membership to skip sources that cannot contain the selected location. Fixture overlaps and saved cities are included. | Fewer contacted sources in a city query. |
| Predicate pushdown | Parameterized SQL filters at the regional DB before transfer. | Fewer returned source records and transferred rows. |
| Concurrent requests | Independent regional HTTP requests overlap in time. | Lower elapsed latency for suitable multi-source requests. |
| Local indexes | Location/time indexes support selective local SQL. | Inspect schema/index definitions; engine plans can be inspected separately. |
| Short-lived cache | Reuse eligible recent query responses; show cache status. | Repeated normal queries may report cache hits. |

The coordinator refreshes source `/cities` catalogs at startup and on `/api/meta`. A successful save registers the committed city immediately and invalidates cached query fragments for that source. Source revisions prevent an older request from repopulating that cache after a save. If catalog retrieval fails, prior knowledge is retained and a warning is returned. On a cold start, fixture metadata is a fallback; unknown worldwide locations are queried conservatively instead of being pruned merely because they are absent from the sample catalog.

The benchmark disables query-cache effects and runs three paired trials with alternating plan order. It reports median timings, transfer reduction, and an equivalence check. Source services include intentional 40/70/90 ms request delays in the supplied demo configuration so network-style latency is visible on one machine. These delays are part of the experiment and are not real intercontinental network measurements.

Elapsed time can change with CPU load, process scheduling, database cache warmth, and network conditions. Fewer transferred rows are a separate measurement from latency. A speedup near or below one is a valid result; the UI must not fabricate an improvement.

The optimizer is rule-based. It does not estimate arbitrary join orders, exchange all database histograms, or claim globally optimal execution. The `scanned` source field counts rows fetched through the driver, not storage pages scanned internally by the DBMS.

## 6. Reconciliation and provenance

The global observation key is `(city_id, observed_at UTC)`. More than one source can hold that key. Each candidate carries a source ID, normalized values, quality score, synthetic-data flag, and provenance. An externally imported row takes precedence over a synthetic teaching fixture. Among rows of the same origin, higher quality wins; lexicographic source ID breaks a quality tie. The selected source and provenance remain visible, and the response counts resolved overlaps. This policy prevents a fixture's invented quality score from displacing an imported observation.

Quality scores in the sample are fixture metadata, not confidence levels from a meteorological agency. A higher fixture score supplies a deterministic demonstration policy. A real deployment would agree on authoritative station identifiers, quality-control semantics, source priority, and time tolerance with each organization.

Provider cities use `geo-<positive provider ID>`, separate from fixture IDs such as `tokyo`. The same display name can therefore identify two records with different origins; it is not automatically fused. A precise saved ID selects external model history without replacing the synthetic city. Saved provider rows include provenance and `is_synthetic: false`; their `quality=0.8` is an import convention, not meteorological confidence.

A CSV import requires `synthetic` or `external` origin and a provenance string; the application does not independently certify those declarations. CSV append refuses duplicate city/time keys and any whole-source origin mixture. Explicit source replacement deletes and inserts records in one transaction after the full file passes validation. Stop the source and coordinator for CSV import, then restart them. The separate provider ingestion path intentionally permits distinct external `geo-` identities alongside synthetic fixture identities, while preserving per-row provenance and forecast/aggregate origin guards. See [IMPORTING.md](IMPORTING.md).

## 7. Failure and recovery

The coordinator bounds remote calls so one unavailable database does not hold every query indefinitely. It records source-specific errors and exposes warnings and partial-result status. Circuit state and cache state are reported separately where applicable; a cached record must not be silently relabelled as a fresh observation.

The source failure control deliberately returns a failure from one wrapper without deleting its database. It is available only when demonstration administration is enabled and protected on the source service by a token. Restoring the source allows the coordinator to reach it again. This demonstrates degraded reads and recovery, not full replication or automatic database failover.

For a demonstration, first run a global query; disable one source in the Sources page; run it again and inspect the per-source errors; restore the source; then rerun after the recovery interval if a circuit is still open.

## 8. Forecasting and patterns

The local temperature baseline uses a **24-hour seasonal lag plus the average daily drift** estimated from the available training history. Daily drift is clamped to ±3 °C per day, and the requested horizon is 1–48 hours. The forecast endpoint locates the selected city's latest stored observation through source health metadata and fetches its last 72 hours; an optional `until` caps that history. It requires at least 48 consecutive hourly records of one declared origin, rejecting gaps, duplicates, invalid temperatures, and mixed synthetic/external training. The last 24 historical hours form a holdout: the backtest uses earlier records to predict those withheld values, then reports MAE and RMSE.

The displayed temperature band is a heuristic based on backtest RMSE and increasing horizon. It is not a calibrated statistical confidence interval. Synthetic data can make a simple model look accurate, so its reported error must not be generalized to real weather.

Saved provider history is weather model output for past hours, not a station observation feed. A local baseline backtest on it measures agreement with the held-out model history. It does not validate the local model or provider forecast against independent physical observations.

Regional patterns query 72 hours ending at the common dataset anchor. They report the last 24 hours' observed sample means and compare temperature with the preceding 24-hour period only for cities with both complete hourly windows. Summaries are grouped by **continent and origin**, so synthetic and imported observations never share a regional average. A continent can therefore appear twice. Coverage includes observed points, cities with a complete final day, cities eligible for a daily trend, and cities eligible for forecasting.

For each city with sufficient consecutive history ending exactly at the common anchor, the same seasonal baseline predicts the next 24 hourly temperatures. The app averages the predicted daily mean of each eligible city within its continent/origin group using equal city weights. Predicted change compares each forecast city's future mean with its own observed final-day mean, then averages those matched differences. If no city in a group has usable current history, prediction and change are null. An older archive can still be forecast individually because the city endpoint uses its own final timestamp.

These regional summaries are not weighted by land area, station coverage, population, or uncertainty. The displayed precipitation mean is observed **mm per hour**; the regional outlook does not predict future precipitation. The outputs illustrate centralized analysis and forecasting of the represented sample cities, not a global climate forecast. If forecast coverage is incomplete, consider the forecast-city count before comparing future and observed means.

World weather obtains current, hourly, and seven-day daily provider model weather for a searched location or valid coordinates. This remains separate from the local baseline. A country filter narrows place search; it does not represent one temperature for that whole country. The application does not operate or train the provider's numerical models, and a centralized database query summarizes saved records rather than every location in the world.

## 9. Logical component model

```mermaid
classDiagram
    class Query {
        string City
        string Country
        string Continent
        time Since
        time Until
    }
    class Observation {
        string CityID
        time ObservedAt
        float TemperatureC
        float HumidityPct
        float WindKmh
        float PrecipMM
        string SourceID
        float Quality
        bool IsSynthetic
        string Provenance
    }
    class SourceService {
        string ID
        string Engine
        Handler()
        Close()
    }
    class Federation {
        plan()
        querySources()
        reconcile()
    }
    Query --> Federation : input
    Federation --> SourceService : HTTP queries
    SourceService --> Observation : normalizes
    Federation --> Observation : resolves overlaps
```

This is a UML-style logical component view. Go uses structs, interfaces, and functions rather than class inheritance; the diagram's operation labels summarize responsibilities rather than promising those exact function spellings.

## 10. Worldwide save and persistence

`POST /api/world/save` accepts only a positive `location_id`. The coordinator re-resolves that identity through the provider, looks up canonical country metadata, and requests the latest available 72 complete past hourly model records. Coordinate ownership and country routing do not come from an untrusted browser payload. The coordinator sends the canonical city and records to the chosen source with its configured administration token.

The source validates the whole batch, rejects future timestamps and missing/nonfinite values, and commits the city and native-unit upserts in one database transaction. Existing city/hour keys are updated, new keys are inserted, and unrelated records remain unchanged. Source writes are serialized; counts, latest timestamps, and location metadata are published through locked snapshots after a successful commit. A failed batch leaves neither a partial city registration nor partial observations.

Saved metadata lives in the source location table and is recovered on restart. The coordinator keeps routing metadata rather than a second authoritative weather database. The source endpoint accepts at most 168 records per batch and 10,000 registered locations; its catalog response is bounded at 4 MiB by the coordinator, and a source query response at 8 MiB. Large archives require selective queries and eventually streaming/pagination rather than an unbounded fetch-all benchmark.

## 11. Extending the system

To add a real organization, define its permitted connection and data-use agreement, implement a wrapper mapping its schema into the canonical record, expose its actual location coverage, and validate its timestamps and quality rules. The supplied wrappers now expose dynamic `/cities` metadata; new adapters must keep that discovery contract accurate so source pruning remains valid.

To scale beyond this teaching dataset, consider paginated result streams, bounded query concurrency, source statistics, monitoring, authentication, rate limits, data retention, and durable query/audit storage. Such extensions should be demonstrated and measured before they are described as implemented capabilities.
