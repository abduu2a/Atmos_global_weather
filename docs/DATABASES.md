# Database schemas, integration mappings, and imported data

## Source ownership and membership

| Source ID | Name | Easy demo engine | Full deployment engine | Initial fixture memberships |
| --- | --- | --- | --- | ---: |
| `africa` | Africa hub | SQLite | SQLite | 13 |
| `eurasia` | Eurasia hub | SQLite | PostgreSQL | 20 |
| `americas` | Americas and Pacific hub | SQLite | MySQL | 17 |

Fresh teaching databases contain **46 unique sample cities**. Memberships total 50 because London appears in all three sources, Cairo appears in Africa and Eurasia, and Sydney appears in Eurasia and Americas/Pacific. Geographic pruning must include these overlaps. These counts describe the offline fixture set, not the limit of worldwide weather access or the number of saved cities after ingestion.

The catalog includes 12 African, 8 European, 10 Asian, 6 North American, 6 South American, and 4 Oceanian cities. Each local city receives 72 hourly synthetic observations on first initialization. A deliberately invalid fixture row in each source demonstrates validation; it lies outside the main 72-hour period and does not become a valid canonical observation.

### Worldwide saved-city ownership

World weather exposes 250 country/territory entries: the 249 assigned ISO entries plus the documented `XK` provider extension. Search and coordinate forecasts retrieve provider weather on demand. Saving a selected search result adds a registered city and past model records to one source:

| Canonical continent | Source for newly saved provider cities |
| --- | --- |
| Africa | `africa` |
| Europe, Asia | `eurasia` |
| North America, South America, Oceania, Antarctica | `americas` |

This routing is an application storage policy. Existing teaching overlaps remain valid even when a fixture is stored outside the above primary region. Country metadata and routing are defined in `internal/geography`; its [data-source notes](../internal/geography/DATA_SOURCES.md) explain the registry and provider extension. A country selector entry does not imply that observations for that country are already stored.

Saved cities use `geo-<positive provider ID>`. They are separate identities from sample IDs such as `london`, even when the city names match. Provider identity is revalidated by the coordinator before saving, and a source checks canonical country metadata, ownership, and coordinates. An existing ID cannot be reassigned to another country or materially moved. Each source exposes its actual registered locations through `/cities`; the coordinator refreshes this metadata at startup and on `/api/meta` and uses it for source pruning and city selectors.

## Physical schemas

Each source uses a location table and an observation table. Table and column names are intentionally different. The actual portable DDL and local indexes are defined in `internal/source`; these tables summarize that implementation.

Each source also owns a small `source_metadata(entry_key, entry_value)` table for persistent dataset metadata, including origin, reference time, and import time where applicable. It is a local administrative table, not a shared central catalog or a cross-database relationship.

### Africa: Celsius and meters per second

| Table | Columns |
| --- | --- |
| `station` | `station_id`, `city_name`, `country_name`, `country_code`, `continent`, `latitude`, `longitude` |
| `met_observation` | `station_id`, `observed_utc`, `air_c`, `humidity_pct`, `wind_ms`, `rain_mm`, `quality_score`, `is_synthetic`, `data_provenance` |

`station_id` identifies the location. The observation key combines `station_id` and `observed_utc`. Time is represented as a UTC timestamp string.

### Eurasia: Kelvin and knots

| Table | Columns |
| --- | --- |
| `legacy_site` | `site_code`, `municipality`, `nation`, `iso2`, `region`, `lat`, `lon` |
| `legacy_reading` | `site_code`, `epoch_s`, `temperature_k`, `humidity_fraction`, `wind_knots`, `precipitation_mm`, `reliability`, `simulated`, `data_provenance` |

`site_code` identifies the location. The observation key combines `site_code` and `epoch_s`. Time is a Unix timestamp in seconds.

### Americas and Pacific: Fahrenheit, mph, and inches

| Table | Columns |
| --- | --- |
| `wx_location` | `loc_key`, `place_name`, `country_label`, `country_iso`, `world_region`, `lat_deg`, `lon_deg` |
| `wx_report` | `loc_key`, `valid_utc`, `temp_f`, `rel_humidity`, `wind_mph`, `rain_inches`, `qc_rating`, `simulated`, `data_provenance` |

`loc_key` identifies the location. The observation key combines `loc_key` and `valid_utc`. Time is a UTC timestamp string.

## Entity–relationship diagram

```mermaid
erDiagram
    direction TB
    STATION ||--o{ MET_OBSERVATION : records
    LEGACY_SITE ||--o{ LEGACY_READING : records
    WX_LOCATION ||--o{ WX_REPORT : records
    STATION {
        string station_id PK
        string city_name
        string country_code
        float latitude
        float longitude
    }
    MET_OBSERVATION {
        string station_id PK,FK
        string observed_utc PK
        float air_c
        float wind_ms
        float rain_mm
        bool is_synthetic
        string data_provenance
    }
    LEGACY_SITE {
        string site_code PK
        string municipality
        string iso2
        float lat
        float lon
    }
    LEGACY_READING {
        string site_code PK,FK
        int epoch_s PK
        float temperature_k
        float wind_knots
        float precipitation_mm
        bool simulated
        string data_provenance
    }
    WX_LOCATION {
        string loc_key PK
        string place_name
        string country_iso
        float lat_deg
        float lon_deg
    }
    WX_REPORT {
        string loc_key PK,FK
        string valid_utc PK
        float temp_f
        float wind_mph
        float rain_inches
        bool simulated
        string data_provenance
    }
```

These are three independent physical schemas. There are no cross-database foreign keys between them. Shared city identifiers allow application-level reconciliation.

## Canonical integration mapping

| Canonical field | Africa | Eurasia | Americas/Pacific |
| --- | --- | --- | --- |
| `city_id` | `station_id` | `site_code` | `loc_key` |
| `city` | `city_name` | `municipality` | `place_name` |
| `country` | `country_name` | `nation` | `country_label` |
| `country_code` | `country_code` | `iso2` | `country_iso` |
| `continent` | `continent` | `region` | `world_region` |
| `latitude` | `latitude` | `lat` | `lat_deg` |
| `longitude` | `longitude` | `lon` | `lon_deg` |
| `observed_at` | Parse `observed_utc` as UTC | Convert `epoch_s` to UTC | Parse `valid_utc` as UTC |
| `temperature_c` | `air_c` | `temperature_k − 273.15` | `(temp_f − 32) / 1.8` |
| `humidity_pct` | `humidity_pct` | `humidity_fraction × 100` | `rel_humidity` |
| `wind_kmh` | `wind_ms × 3.6` | `wind_knots × 1.852` | `wind_mph × 1.609344` |
| `precip_mm` | `rain_mm` | `precipitation_mm` | `rain_inches × 25.4` |
| `quality` | `quality_score` | `reliability` | `qc_rating` |
| `is_synthetic` | `is_synthetic` | `simulated` | `simulated` |
| `source_id` | Adapter ID `africa` | Adapter ID `eurasia` | Adapter ID `americas` |
| `provenance` | `data_provenance` | `data_provenance` | `data_provenance` |

`provenance` records the declared fixture or external origin. Older databases receive a `data_provenance VARCHAR(500) NOT NULL DEFAULT ''` column on opening; existing blank rows receive a transparent adapter fallback label in the canonical output. Imported and saved provider provenance is stored per observation. An `external` declaration identifies nonfixture input, not an independently verified national-agency connection.

Open-Meteo rows are labelled **weather model history, not station measurements**, with a provider URL and retrieval time. Their `quality=0.8` is an import convention, not a scientific confidence score. The canonical field `observed_at` retains the model record's past validity time; the name does not change the underlying data origin.

### A small conversion example

A reading of 86 °F becomes `(86 − 32) / 1.8 = 30 °C`. A wind reading of 10 knots becomes `10 × 1.852 = 18.52 km/h`. Rainfall of 0.1 inch becomes `0.1 × 25.4 = 2.54 mm`. These conversions occur in source adapters before results are merged.

## SQL predicates and indexes

Sources accept canonical city/country/continent filters and UTC interval bounds. City names/IDs and country names/codes are matched against actual registered location metadata, including saved cities outside the sample catalog. The adapter translates those matches into its local column names and bound query parameters. PostgreSQL placeholder syntax differs from SQLite/MySQL, so the adapter uses the selected driver's placeholder convention. Display names can repeat, so use a precise `geo-` or sample ID when only one origin/location is wanted.

The optimized route sends the selection to the database. The basic demonstration route fetches the source's records before central filtering. A local driver-row counter records the rows retrieved; it is not a DBMS execution-plan estimate.

Indexes cover location identity, geographic selection, and observation timestamps as defined in the DDL. An index allows a DBMS to choose a more selective access path, but its existence alone does not prove that every query will use it. For an engine-specific plan, execute `EXPLAIN` against that engine and the exact generated SQL.

## Initialization and persistence

Each service connects to its configured DB, checks readiness, creates missing schema objects, and seeds an empty observation table using a transaction. Existing observations are preserved on restart. The common reference time is truncated to an hour for aligned source fixtures.

CSV import opens the same schema with seeding disabled. It validates the entire file before opening the database, then commits all data changes in a single local transaction. CSV append rejects duplicate city/time keys and a different origin from existing data. `replace-source` explicitly replaces the selected source's observations and locations, including any previously saved `geo-` cities in that source; another source is not affected. Data validation and transactional guarantees do not imply that portable schema creation itself is transactional across all DBMS products.

The CSV contains the seven native identity, time, weather, and quality fields; origin and provenance are command options, not inferred CSV values. Header names enforce the documented units. That importer still accepts only the fixed sample source-city memberships in `internal/catalog`; dynamic provider identities use the separate ingestion path. CSV limits are 32 MiB and 100,000 observations per file. See [IMPORTING.md](IMPORTING.md) for headers, examples, and commands.

### Transactional provider-history ingestion

The dashboard save path fetches up to 72 complete past hourly model records for a verified search result. Its source request contains one canonical `model.City` and an array of canonical `model.Observation` values. Source `/ingest` requires a configured admin token, validates every record before writing, and accepts at most 168 records in a 1 MiB JSON body. Numeric fields must be present, non-null, finite, and within validation bounds; all rows must declare external origin, the same city metadata, and nonempty provenance. Future timestamps and duplicate times within a batch are rejected.

The adapter converts canonical Celsius, humidity percent, km/h, and mm back into its native units before storage. It registers the location and upserts the observations inside one local transaction. Repeating a save updates existing city/time keys rather than duplicating them. A failed write rolls back the complete batch, including a new location. Only the chosen city's supplied timestamps are upserted; older hours, other imported cities, and sample records remain intact.

Per-source writes are serialized, and a metadata snapshot is built within the transaction and published under a lock after commit. The receipt reports inserted/updated counts, the city's total rows, and its latest stored time. The coordinator registers that committed identity, invalidates the affected source's cached query fragments, and refreshes its dataset anchor. No source restart is needed for this path.

Provider ingestion permits distinct external `geo-` cities and synthetic sample IDs to coexist in one source. Health can therefore report `data_kind: mixed` while any one saved city's history remains external. The CSV command's stricter whole-source origin policy is unchanged. A forecast still rejects a mixed-origin history, and regional summaries group by both continent and origin.

Quick demo files live under `data/`; the three databases are separate files, not three tables hidden in one central database. Full deployment stores SQLite, PostgreSQL, and MySQL data in separate named volumes.

Source health exposes overall and per-city latest timestamps, stored origin, city count, and synthetic/external record counts. These values refresh after provider ingestion and are reconstructed from persistent tables on restart. Broad queries use the latest dataset timestamp; a city forecast uses that city's own last observation. This keeps older archives usable without relabelling their dates. For command-line CSV imports, stop the source and coordinator, import, then restart them to refresh metadata and query caches.

The source permits at most 10,000 registered locations for this ingestion path. The coordinator bounds a source catalog response at 4 MiB and a source query response at 8 MiB; oversized responses produce visible errors rather than truncated weather. Explicit query intervals can cover at most 90 days. The basic fetch-all benchmark is intended for small demonstration datasets; broad archives need selective filters and future streaming/pagination work.

## Consistency and conflict policy

Duplicate normalized rows share a city ID and exact UTC timestamp. The federation chooses an external row over a synthetic fixture, then higher quality within the same origin, then lexicographic source ID. It does not average disagreements without reporting that choice or rewrite the underlying organizations' records. Imported records may use whole-second timestamps, but the educational model requires consecutive observations exactly one hour apart.

Matching names alone do not make sample and `geo-` identities duplicates. A saved provider city remains distinct from its teaching counterpart. The global query reads the records actually stored in these databases; it does not materialize weather for all cities simply because the country selector covers the world.

A concurrent user query can observe sources at slightly different execution times. No global read transaction coordinates all three DBMS engines. For immutable demonstration fixtures this is stable; with continually changing real sources, snapshot age and consistency would need explicit policy.
