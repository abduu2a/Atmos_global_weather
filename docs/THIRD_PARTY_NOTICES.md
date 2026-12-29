# Third-party software notices

This project includes Go source dependencies and compiled executables. The upstream license texts below accompany those dependencies. Dependency versions are pinned in go.mod/go.sum; the project license does not replace these licenses.

| Module | Version | License text |
| --- | --- | --- |
| filippo.io/edwards25519 | v1.1.0 | [LICENSE](third-party/filippo.io_edwards25519-v1.1.0-LICENSE) |
| github.com/dustin/go-humanize | v1.0.1 | [LICENSE](third-party/github.com_dustin_go-humanize-v1.0.1-LICENSE) |
| github.com/go-sql-driver/mysql | v1.8.1 | [LICENSE](third-party/github.com_go-sql-driver_mysql-v1.8.1-LICENSE) |
| github.com/google/pprof | v0.0.0-20240409012703-83162a5b38cd | [LICENSE](third-party/github.com_google_pprof-v0.0.0-20240409012703-83162a5b38cd-LICENSE) |
| github.com/google/uuid | v1.6.0 | [LICENSE](third-party/github.com_google_uuid-v1.6.0-LICENSE) |
| github.com/lib/pq | v1.10.9 | [LICENSE.md](third-party/github.com_lib_pq-v1.10.9-LICENSE.md) |
| github.com/mattn/go-isatty | v0.0.20 | [LICENSE](third-party/github.com_mattn_go-isatty-v0.0.20-LICENSE) |
| github.com/ncruces/go-strftime | v0.1.9 | [LICENSE](third-party/github.com_ncruces_go-strftime-v0.1.9-LICENSE) |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | [LICENSE](third-party/github.com_remyoudompheng_bigfft-v0.0.0-20230129092748-24d4a6f8daec-LICENSE) |
| golang.org/x/mod | v0.16.0 | [LICENSE](third-party/golang.org_x_mod-v0.16.0-LICENSE) |
| golang.org/x/sys | v0.22.0 | [LICENSE](third-party/golang.org_x_sys-v0.22.0-LICENSE) |
| golang.org/x/tools | v0.19.0 | [LICENSE](third-party/golang.org_x_tools-v0.19.0-LICENSE) |
| modernc.org/cc/v4 | v4.21.4 | [LICENSE](third-party/modernc.org_cc_v4-v4.21.4-LICENSE) |
| modernc.org/ccgo/v4 | v4.19.2 | [LICENSE](third-party/modernc.org_ccgo_v4-v4.19.2-LICENSE) |
| modernc.org/fileutil | v1.3.0 | [LICENSE](third-party/modernc.org_fileutil-v1.3.0-LICENSE) |
| modernc.org/gc/v2 | v2.4.1 | [LICENSE](third-party/modernc.org_gc_v2-v2.4.1-LICENSE) |
| modernc.org/libc | v1.55.3 | [LICENSE](third-party/modernc.org_libc-v1.55.3-LICENSE) |
| modernc.org/mathutil | v1.6.0 | [LICENSE](third-party/modernc.org_mathutil-v1.6.0-LICENSE) |
| modernc.org/memory | v1.8.0 | [LICENSE](third-party/modernc.org_memory-v1.8.0-LICENSE) |
| modernc.org/opt | v0.1.3 | [LICENSE](third-party/modernc.org_opt-v0.1.3-LICENSE) |
| modernc.org/sortutil | v1.2.0 | [LICENSE](third-party/modernc.org_sortutil-v1.2.0-LICENSE) |
| modernc.org/sqlite | v1.34.5 | [LICENSE](third-party/modernc.org_sqlite-v1.34.5-LICENSE) |
| modernc.org/strutil | v1.2.0 | [LICENSE](third-party/modernc.org_strutil-v1.2.0-LICENSE) |
| modernc.org/token | v1.1.0 | [LICENSE](third-party/modernc.org_token-v1.1.0-LICENSE) |

The executable also includes the Go standard library: [Go license](third-party/Go-LICENSE.txt).

SQLite itself is in the public domain; its pure-Go port and supporting libraries retain their own notices above. See https://sqlite.org/copyright.html.

External data attribution: optional weather model data by https://open-meteo.com/ and geocoding from GeoNames through Open-Meteo. The bundled regional observations are generated synthetic fixtures.

## Country and location metadata

The bundled country selector adapts iso-codes country names/codes and GeoNames
continent/capital data. See [DATA_SOURCES.md](../internal/geography/DATA_SOURCES.md)
for exact sources, attribution, transformation notes, snapshot date, and the
documented XK provider extension. The upstream iso-codes copyright and license
files are retained beside that registry. GeoNames data attribution: 
[GeoNames](https://www.geonames.org/),
[download and license information](https://www.geonames.org/export/).
