# Release 3.0 — Worldwide Edition — 4 December 2026

- Made World weather the default screen with a complete assigned-country/territory selector and documented provider extension.
- Added country-filtered worldwide city discovery and weather lookup at coordinates.
- Expanded live output to current conditions, seven daily summaries and hourly weather; retrieval and cache timestamps remain explicit.
- Added validated provider-ID lookup and save-history workflow, with native SQL upserts for dynamically registered geo-ID cities.
- Integrated saved cities into source catalogs, centralized query pruning, exports and the educational local forecast.
- Preserved cities, provenance, observations and query routing after source/coordinator restart.
- Added source-revision guards for post-save caches and circuit state, and larger bounded health metadata responses.
- Retained clearly labeled sample fixtures and the three-engine Docker deployment.
- Included fresh binaries, country data notices, source dependencies, reports and executed verification receipts.

Worldwide discovery is on demand. The registry enumerates countries/territories, not every city. Provider model data is distinguished from station measurements and synthetic teaching records.
