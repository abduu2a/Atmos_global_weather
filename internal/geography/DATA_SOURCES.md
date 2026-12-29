# Country registry sources

Snapshot assembled on 4 December 2026. The registry contains the 249 assigned
ISO 3166-1 alpha-2 country and territory entries in the retrieved iso-codes list.
One documented GeoNames/Open-Meteo provider extension, `XK` (Kosovo), is
also included with `iso_assigned: false`, for a total of 250 selectable entries.
`XK` is not represented as an assigned ISO 3166-1 code. This is a location
selector, not a statement about recognition or sovereignty.
GeoNames continent grouping is an application routing convention; transcontinental
places are assigned to one region for database ownership.

- Country codes/names: Debian **iso-codes**, `data/iso_3166-1.json`:
  https://salsa.debian.org/iso-codes-team/iso-codes/-/raw/main/data/iso_3166-1.json
  (Also distributed by pycountry; upstream copyright notice retained in
  `ISO_CODES_COPYRIGHT.txt`.) Names use `common_name` where provided.
- Continents and capital labels: **GeoNames**, `countryInfo.txt`:
  https://download.geonames.org/export/dump/countryInfo.txt
  Data by GeoNames, https://www.geonames.org/ ; attribution terms:
  https://www.geonames.org/export/ . Fields were selected and normalized to JSON.

The country registry does not contain every city. Worldwide location search
uses Open-Meteo's GeoNames-based geocoder on demand; coordinate lookup remains
available for a place missing from that index. Weather data is requested for
selected locations, not predownloaded for the entire world.
