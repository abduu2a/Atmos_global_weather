# Worldwide weather and country coverage

## What changed in release 3

World weather is now the opening screen. The country/territory selector contains
249 assigned ISO 3166-1 entries plus the GeoNames provider code XK. Country codes
are filters for worldwide location search, not a promise of an exhaustive city
list. The provider returns ranked name matches; coordinate lookup handles places
missing from that index. Country membership and continent classification follow
the bundled source metadata described in `internal/geography/DATA_SOURCES.md`.

The original 46 synthetic sample cities remain available in the database views.
They do not limit global name search, coordinate forecasts, or saving identified
places into the source databases. The country registry is bundled; provider
search and weather requests require an internet connection.

## A complete user workflow

1. Start the application and open **World weather**.
2. Select **Ethiopia**, enter **Jijiga**, and search.
3. Inspect the result's region and country to select the intended place.
4. Read current model conditions, the seven-day forecast and hourly chart. UTC
   timestamps, retrieval time and cache expiry distinguish the displayed period
   from the time the server last fetched the provider response.
5. Click **Save history to database**. The server verifies the provider location
   ID and requests up to 72 complete past model hours, excluding future/current
   hourly forecast points. Missing values are never invented to fill gaps.
6. The owning source converts canonical values back into its native legacy units,
   then writes them in one local database transaction. The ID uses `geo-<id>`.
7. Open **View saved records**. The query uses the saved city and archive time.
8. Open **Forecasts** and choose the saved model-history option for that city.
   At least 48 consecutive hourly records are required by the educational model.
9. Stop and restart the program. Stored data and city metadata persist. Save
   again when online to refresh model history; matching keys are updated.

**Examples verified during packaging:** Jijiga (ET), Thimphu (BT), and Quito (EC).
Their history was saved to the Africa, Eurasia, and Americas/Pacific sources
respectively, queried centrally, used for local prediction, and recovered after
restart. Verification describes the exact executed scope.

## Countries contain many weather locations

Choose a country to narrow city searches. Weather is requested for a selected
geographic point; a large country's different regions do not share a single
weather reading. This release does not label one city's temperature as an
entire country's weather. World weather search results are not automatically
stored; use the save button for locations that should enter database queries.

## Coordinate fallback

Enter latitude from −90 to 90 and longitude from −180 to 180. Decimal degrees and
zero coordinates are supported. The provider's grid coordinates can differ
slightly from the requested city point. A place name or country match is not
required to view coordinate weather.

Saving requires a provider-identified place because the source needs a reliable
location ID and country for ownership. Coordinate-only lookup does not invent
an identity or country. If a name is missing, use coordinates for weather and
try an alternate name before saving.

## Data types and provenance

The live service returns weather model output. Saved history is also model data,
not direct weather-station observations. Each saved row carries provider,
retrieval time, `is_synthetic:false`, source ownership and declared provenance.
The fixed import quality convention 0.8 is documented as a routing/reconciliation
value, not a scientific confidence score.

Default teaching records use their original identifiers and synthetic flags.
A saved `geo-` city can have the same human-readable name as a teaching location;
select **saved model history** for the actual provider-backed dataset. Forecast
training does not mix synthetic and external records, and regional summaries
keep their origins separate.

## Availability and limits

- Provider requests are cached for 15 minutes with their original fetch time.
- A name search returns up to 100 provider matches. More-specific spelling or a
  country filter is preferable to interpreting a short result as a full list.
- No request predownloads weather for every city in the world. The design retrieves
  selected locations on demand and stores those the user explicitly saves.
- Each source supports up to 10,000 registered locations; the current academic
  coordinator caps one source query response at 8 MiB. Use selective city/time
  filters for growing datasets. Large production archives need pagination and
  more extensive catalog/query management.
- A live failure is displayed as an error; synthetic weather is not substituted.
- Source failures prevent a successful save receipt. Previously stored history
  remains in the source database and can be queried when the source is restored.
- The Windows binary is supplied. Exact Windows execution and the full Docker/
  MySQL deployment were not exercised in the packaging environment; tests and
  limits are recorded separately.

The optional free provider service is intended for noncommercial use under its
current terms. Provider attribution and license references remain in the UI and
project references. Country metadata sources and their notices are bundled.
