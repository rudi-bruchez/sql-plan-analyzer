# sql-plan-analyzer

sql-plan-analyzer is a local viewer of SQL Server execution plans, in the spirit of SolarWinds Plan Explorer. It is a single Go binary: it starts a small HTTP server on `127.0.0.1`, opens your browser on it, and shows the graphical plan next to synchronized grids that say where the time went and what every operator did. It runs on Linux, macOS and Windows. Nothing leaves your machine, and the page works offline.

It also prints the same analysis as text or JSON, for a terminal, a script or a language model.

![The row_par16 lab plan in sql-plan-analyzer: the diagram colored by self elapsed time, the properties of the selected Hash Match, and the Top Ops grid](docs/images/row_par16.png)

What it shows:

- self elapsed and self CPU per operator, computed from the per-thread counters, with parallel zones, exchanges and batch mode handled (see `docs/SPEC.md`, section 8.1);
- the plan diagram, which you can pan, zoom, search and color by a chosen metric;
- the properties of the selected operator, and tabs for top operations, the plan tree, columns, joins, expressions, parameters, table I/O, analysis findings, missing indexes, the query text and the XML;
- analysis rules (estimate errors, plan warnings such as spills, skewed threads, nested loops whose inner side runs many times, memory grants and more), with their thresholds and the reason for each in `plan/analysis/thresholds.go`.

An estimated cost is never presented as a measurement: every measured value is labeled as measured, every estimate as estimated.

PostgreSQL plans are planned for version 1.1.

## Install

Download the binary for your platform from the release page and check it against `SHA256SUMS`:

```
sha256sum -c SHA256SUMS --ignore-missing
```

The binaries are `sql-plan-analyzer_<version>_linux_x64`, `linux_arm64`, `osx_x64`, `osx_arm64` and `win_x64.exe`. Rename the one you need to `sql-plan-analyzer` and put it on your `PATH`. On macOS, a downloaded binary may need `xattr -d com.apple.quarantine sql-plan-analyzer` before its first run.

With Go 1.26 or later, you can also install from source:

```
go install github.com/rudi-bruchez/sql-plan-analyzer/cmd/sql-plan-analyzer@latest
```

The front end is committed already built and embedded in the binary, so Node is not needed to build or run the tool.

## Usage

```
sql-plan-analyzer [flags] [file or folder ...]
  -port N          default 0 (any free port); the URL is printed
  -no-browser      print the URL without opening a browser
  -watch           watch the folders given for new and changed plans
  -engine E        sqlserver | postgres, overrides detection
  -format F        text | json: print the analysis and exit, no server
  -top N           rows of Top Operations in text output (default 15)
  -version
```

Open plans in the browser:

```
sql-plan-analyzer query.sqlplan
sql-plan-analyzer -watch ~/audit/plans
```

The server prints its URL, which holds a random token, and opens it. You can add plans later by dropping files on the page or with the Open button. A `.sql` file with the same name as a plan, dropped or found next to it, supplies the full query text when SQL Server truncated it. A folder is read one level deep; files ending in `.sqlplan`, `.sqplan`, `.xml` and `.json` are read, and a file named on the command line is read whatever its extension. Symbolic links inside a folder, and companion .sql files that are links, are skipped; a file named on the command line is read even when it is a link. With `-watch`, a folder is polled every two seconds, and a new or rewritten plan appears in the list.

On a shared machine any account can reach the port, and the token is the only barrier: do not share the printed URL. The browser is opened through a private file (mode 0600, in a directory only you can read, removed when the server stops), so the token stays out of the process list. A stop at the memory ceiling (exit status 3) leaves that directory in the temporary folder; its token opens nothing once the server is gone. A browser that cannot read the system temporary directory (Firefox installed as a snap on Ubuntu) shows a missing file: the printed URL is the way in.

Print the analysis instead of serving it:

```
sql-plan-analyzer -format text query.sqlplan
sql-plan-analyzer -format json plans/ > plans.jsonl
```

`-format json` writes one JSON document per plan, one per line (JSON Lines). The exit status is 0 on success, 1 when a file could not be read, 2 for a usage error or a PostgreSQL plan, and 3 when the tool stopped at its memory ceiling (see Security). With `-format`, each file is analyzed in a child process before it is read, so a folder costs about two loads per file.

Limits: a plan file larger than 64 MiB is refused, and the plan files held add up to at most 128 MiB, taking at most a quarter of the memory ceiling (768 MiB) once loaded (the Security section lists the other limits). The interface settings (panel sizes, chosen columns) are saved in `sql-plan-analyzer/settings.json` under your user configuration folder.

## Plan types

Each statement is one of three plan types, and the type decides what can be measured. The plan list, the statement header and the text output always say which one it is.

| Plan type | What the plan contains | What the viewer shows |
| --- | --- | --- |
| Estimated | No runtime information | Estimated costs and rows, labeled as estimates |
| Actual, with operator times | Per-thread actual rows, executions, elapsed and CPU time, and reads per operator (SQL Server 2014 SP2 and later, with the per-operator profile) | Self elapsed and self CPU per operator, measured cost, reads |
| Actual, without operator times | Per-thread actual rows and executions, no time or reads per operator (lightweight profiling, `sys.dm_exec_query_plan_stats`, older versions) | Actual rows and executions next to the estimated own cost; no self time |

Many actual plans have no `QueryTimeStats`; the statement elapsed and CPU are then shown as not available, never replaced by the root operator's counters.

## Security

The server listens on `127.0.0.1` only. Every API route needs the token of the printed URL, requests with a foreign `Host` header are refused, no cookie is ever set, and the page runs under a strict Content Security Policy. Strings read from a plan are always shown as text, never as markup.

> [!WARNING]
> Plan files are untrusted input. The tool refuses plans over its limits (64 MiB, 2,500,000 XML elements, 4,000,000 attributes, 10,000 attributes on one element, 4 MiB in one attribute, nesting depth 1,024, 200,000 operators, 300,000 statements, 60,000 operators in a statement, 16 operations in a cursor, names of 1,024 bytes, a 16 MiB companion, 3,000,000 expression references or 64 MiB of their names in a statement, 10,000 entries, folders of 100,000 entries), analyzes each plan first in a child process and refuses one whose analysis takes more than 120 s or three fifths of the 3 GiB memory ceiling, keeps at most a quarter of that ceiling of plans in memory (a folder of many small plans can reach it before its size suggests: a small plan weighs up to about 8 times its file) and at most 10,000 entries, stops itself past the ceiling, and skips symbolic links in folders (the settings file, read from your own configuration directory, is not guarded the same way: keep that directory private). On a shared machine any account can reach the local port: keep the printed URL to yourself.

The ceiling is 3 GiB, or the value of `SPA_MEMORY_CEILING_MB` (from 128 to 1,048,576, in MiB). A tool that passes it prints the plan it was loading and exits with status 3. A value that is not an integer or lies outside 128 to 1,048,576 is ignored with a warning, and the ceiling stays 3 GiB. While many plans are held, the memory reserve can refuse a large legitimate plan for now: the message says so, and Reload tries again once memory is free. A 64 MiB batch of more than 300,000 statements is refused by the statement limit. On a 50 MB plan made of the corpus statements, `-format text` and `-format json` each took about 7 to 8 s and 450 MB at most, the child analysis included.

Out of scope:

- Requests that carry the token are not limited in concurrency: only your browser has the token.
- A folder whose parent another account can write, and hard links (see `fs.protected_hardlinks` on Linux).
- The time a load may take is up to the child's 120 s plus the parent's own load, so a folder of N such plans delays the start by up to N times that. The per-request passes in the parent run without a deadline: the child measured them on the same bytes, but elapsed time also depends on the machine's load.
- The load time read by statistics marking (statistics older than a threshold) can differ by the seconds between the child's load and the parent's, which changes one flag and no memory or time.
- Engine detection of a file with another extension decodes it in the parent before the child runs: 64 MiB at most, about 240 MiB transient for ASCII text in UTF-16 and more for other text, one file at a time.

## Using the packages from Go

The packages `plan`, `plan/sqlserver` and `plan/analysis` are public and depend only on the standard library. `sqlserver.Read` reads a showplan document into the engine-neutral model of `plan`, and `analysis.Run` returns the findings of a statement.
## Building

```
go vet ./... && go test ./...
```

The front end is in `web/` (Svelte, Vite, TypeScript). After changing it, rebuild with `npm ci && npm run build` in `web/`, using Node 22, and commit `internal/server/dist` with the source. `SPA_CHECK_DIST=1 go test ./internal/server -run '^TestDistMatchesSource$'` checks that the committed build matches the source. The end-to-end test needs Deno and Chrome; `SPA_E2E_REQUIRED=1` makes a missing tool a failure instead of a skip.

`scripts/release.sh <version>` builds the five release binaries into `dist-release/` and writes `SHA256SUMS`.

The design is described in `docs/SPEC.md`.

## License

MIT, see `LICENSE`. The operator icons come from the Microsoft documentation (CC BY 4.0) and the overlays from the Fat Cow Farm Fresh icons; the self time logic follows parts of Erik Darling's `extract.py` (MIT). `NOTICE` and the About panel of the page give the details and the licenses of the front-end libraries.
