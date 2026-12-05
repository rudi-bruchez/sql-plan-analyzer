# Changelog

All notable changes to this project are documented in this file. Versions follow semantic versioning.

## 1.0.0 (2026-12-05)

First release, for SQL Server plans.

### Added

- A local viewer served on `127.0.0.1` with a random token: plan list, statements tree, statement header, plan diagram with pan, zoom, search and metric coloring, properties panel, and tabs for top operations, plan tree, columns, joins, expressions, parameters, table I/O, analysis findings, missing indexes, text output and XML.
- Self elapsed and self CPU per operator computed from the per-thread counters, across parallel zones, exchanges and batch mode, checked against `extract.py` 1.6.1, invariants and hand-checked values.
- Three plan types (estimated, actual with operator times, actual without operator times), each with its own defaults; estimates are never presented as measurements.
- Analysis rules with stated thresholds.
- Text and JSON output (`-format text`, `-format json`), with plan strings flattened so a crafted plan cannot forge sections.
- Watched folders (`-watch`), drag and drop, companion `.sql` files for truncated statement text.
- Reading of UTF-16 and UTF-8 plans, including UTF-8 files that declare UTF-16.
- Public Go packages `plan`, `plan/sqlserver` and `plan/analysis`, standard library only.
- An About panel and a `NOTICE` file with the licenses of the icons, the `extract.py` logic and the front-end libraries.
- Release binaries for linux_x64, linux_arm64, osx_x64, osx_arm64 and win_x64, built without CGO, with SHA-256 checksums.
