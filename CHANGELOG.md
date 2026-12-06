# Changelog

All notable changes to this project are documented in this file. Versions follow semantic versioning.

## 1.0.1 (2026-12-06)

Hardening: a crafted plan could exhaust memory or make the tool read files it should not.

### Security

- A memory ceiling (3 GiB, `SPA_MEMORY_CEILING_MB`) stops the tool with exit status 3 and names the plan it was loading.
- Plans over stated limits (elements, attributes, nesting depth, operators, statements, names, expression references) are refused with an error that names the limit and its value.
- Numbers in a plan that are out of range read as absent, so output stays finite.
- The plan passes (output sources, statistics marking, companion matching, join tab, predicate formatting, batch text) are linear or budgeted, and companion files over 16 MiB are refused.
- The registry keeps running totals, parses one plan at a time and holds at most 10,000 entries.
- Folders no longer follow symbolic links, and an entry that failed to load serves nothing.
- The browser is opened through a private file, so the token stays out of the launcher's command line and the process list.
- A self time is left unknown when a thread lacks its time counter, instead of being computed from the threads that have one.
- Idle connections are closed after 120 s, and the plan list and JSON output are streamed.
- Each plan is analyzed first in a child process under a 120 s deadline and three fifths of the memory ceiling, and the plans held are capped at a quarter of the ceiling.
- Without a usable statement CpuTime, an operator whose self CPU is unknown leaves every operator without a CPU or combined share, instead of a share of a partial sum.
- An `ActualRows` or `EstimateRows` that cannot be read is shown as not available instead of 0 rows.

### Changed

- With `-format`, each file is analyzed in a child before it is read, so a folder costs about two loads per file.
- The plans held are limited by their memory weight (768 MiB at the default ceiling) as well as by their files (128 MiB).
- The child process is listed as `sql-plan-analyzer (probe)` by `ps`.

### Fixed

- A watched folder deleted and created again under the same name is read again; one replaced by a link, on itself or on a parent directory, is still not followed, and stderr says so once.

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
