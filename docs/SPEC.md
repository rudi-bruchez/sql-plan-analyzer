# sql-plan-analyzer specification

Working draft of December 4, 2026. To be read by Rudi, then by the review panel (`external-design-review`), before any code is written. Supersedes the French draft of the same day, which described a static HTML report generator.

## 1. Purpose

During audits, Rudi reads dozens of SQL Server execution plans at a time: estimated plans from Query Store, actual plans sent by clients, plans of rewrites compiled on a clone. The tool that reads them best is SolarWinds Plan Explorer, which runs only on Windows. Rudi works on Linux.

sql-plan-analyzer is a local plan viewer in the spirit of Plan Explorer: a Go binary that starts a small HTTP server on the loopback interface and opens a browser on it. The page shows the graphical plan, which you can pan, zoom and click, next to synchronized grids that say where the time went and what every operator did. It reads SQL Server and PostgreSQL plans. It runs on Linux, macOS and Windows. Nothing leaves the machine, so client plans can be opened in it.

Other people than Rudi may use it, always on their own machine.

## 2. Prior art

### Plan Explorer (SolarWinds)

Free, Windows only. The reference for what this tool should feel like. Its features are listed in `docs/plan-explorer-features.md`, from the official documentation. In short: a statements tree, the query text and plan XML, a compact plan diagram with cost labels, color scale, line widths by rows or data size, and tabs of grids synchronized with the diagram (Plan Tree, Top Operations, Query Columns, Join Diagram, Parameters, Expressions, Table I/O, Wait Stats). Selecting an operator anywhere selects it everywhere.

### Performance Studio (Erik Darling)

https://github.com/erikdarlingdata/PerformanceStudio, MIT, C# and Avalonia, cross-platform, active (last push December 2, 2026). Plan diagram with SSMS icons and a minimap, statement grid, operator properties panel with a filter box, 30 analysis rules with severity, plan comparison, Query Store fetch, a `planview` CLI, an MCP server, an SSMS extension, and a browser version. SQL Server only. It is close to this tool's goal; section 15 says how it is used.

### PostgreSQL

pev2 (Dalibo, PostgreSQL license) and explain.depesz.com are the references for exclusive time on PostgreSQL plans. Neither is embedded in this tool, but their rules are the reference for section 8.2.

### extract.py

The `extract.py` script of Erik Darling's `sqlserver-query-plans` plugin (MIT, https://github.com/erikdarlingdata/claude-plugins, version 1.5.4 installed locally) computes per-operator self time on SQL Server plans, including the parallel and batch mode cases. It is the behavioral reference for section 8.1.

## 3. Goals

1. Read a SQL Server plan (`.sqlplan`, showplan XML) or a PostgreSQL plan (`EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON)`) and show it as Plan Explorer would, in a browser, on any platform.
2. Say where the time went: self elapsed and self CPU per operator, computed correctly in row mode, batch mode, mixed and parallel plans.
3. Give one table that shows at a glance which operators and which segments of the plan cost the most, and which ones handle the most data. A segment is a subtree: an operator with everything below it, so that a branch made of many small operators is not hidden behind the single largest one. The table ranks by time, CPU, reads, rows or data volume, at the reader's choice (Top Operations, section 9.7).
4. Let the reader move around a large plan: zoom, pan, fit, minimap, search, collapse a subtree, and jump between the diagram and the grids.
5. Show every attribute of every operator, through a column chooser in the grids and a properties panel.
6. Hold all the plans of an audit at once, in a list, and switch between them.
7. Flag what is likely wrong, with analysis rules attached to operators, phrased as hints.
8. Give the same analysis as text or JSON on the command line, for a model or a script.
9. Expose the plan reading and the self-time computation as a Go package that SQL Auditor can import.

## 4. Non-goals for version 1

These need a connection to a database server. They come in a second part (section 16):

- capturing estimated or actual plans by running a query;
- reading Query Store or the plan cache;
- Index Analysis (indexes and statistics of the tables involved);
- live query profile;
- plan history.

Also out of version 1:

- comparing two plans (planned for the second part);
- editing a plan or a query;
- deadlock graphs;
- any hosted or multi-user mode.

## 5. Anti-goals

The tool has failed, even if it works, if:

- a self time it shows is wrong but plausible (the reason section 8 and the reference tests exist);
- an estimated cost is presented anywhere as a measurement;
- a plan, or any part of one, leaves the machine: no network call by the binary, no CDN, font or script loaded from the internet by the page;
- another page open in the same browser can read or send plans through the local server (section 11.3);
- a missing index is shown as DDL ready to run;
- a crafted plan file can run script in the page.

## 6. Constraints

- One static Go binary, no CGO, cross-compiled for `linux_x64`, `linux_arm64`, `osx_x64`, `osx_arm64`, `win_x64`, like sqltop. Go standard library first; a Go dependency needs a reason stated in the commit that adds it.
- The front end is Svelte, built by Vite. The build output is embedded in the binary with `go:embed`. Node is needed to build the front end, never to run the tool.
- Everything is in English: code, comments, commits, interface, documentation. US spelling.
- The page works offline: every script, style sheet, font and icon is served by the binary.
- The server listens on `127.0.0.1` only.
- Plans are read in UTF-16 and UTF-8, including files that declare `encoding="utf-16"` but contain UTF-8 (frequent after re-saving).
- A plan file larger than 64 MiB is refused with a message (extract.py measured 8.5 times the file size in memory on a 414 MB plan).
- No client plan in the repository, its tests or its examples: the repository is public.

## 7. Approaches and decisions

Decided with Rudi on December 4, 2026.

| Question | Options considered | Decision |
|---|---|---|
| Kind of tool | static HTML report; local server with a rich page | local server, no accounts (the HTML report is done by other tools) |
| Diagram | reuse `html-query-plan` (XSLT 1.0 and JS) and graft selection on it; a JS graph library (ELK.js, dagre, Cytoscape); our own SVG | our own SVG: Go computes the layout, the page draws and handles interaction. Synchronization with the grids is ours to control, and the XSLT dependency goes away |
| Front end | hand-written JS without a build, like sqltop; a framework with a build | Svelte with Vite. Compiled, small runtime, close to plain JS, comfortable for a reactive SVG and grids |
| PostgreSQL | same screen; pev2 embedded in a tab; later | same screen, from an engine-neutral model |
| Layout | fixed resizable panels; dockable floating tabs like Plan Explorer | fixed resizable panels, horizontal or vertical arrangement, sizes remembered |
| Several plans | one plan per browser tab; a plan list kept by the server | a plan list in a sidebar |
| Plan input | command line; drag and drop; paste XML; watched folder | command line, drag and drop (and an Open button), watched folder. Pasting XML was not chosen |
| Tabs in version 1 | | all of Plan Explorer's file-based tabs, plus analysis rules (section 9.4) |
| Text and JSON output | | in version 1 |
| SQL Auditor | importable Go package; nothing | importable Go package for parsing and computation |
| Name | | sql-plan-analyzer |
| Performance Studio | evaluate first and maybe shrink the project; use as second reference; skip | second reference and source of ideas, not a gate (section 15) |

## 8. Computation

This is the core of the tool, and the part where a mistake gives numbers that are wrong but believable.

### 8.1 SQL Server self time

Port the algorithm of `extract.py` (version 1.5.4, functions `own_elapsed_ms`, `own_cpu_ms` and their helpers) to Go, citing the source and its MIT license in the code. Summary of its rules, to be checked against the code, which is authoritative:

- Per node, from `RunTimeCountersPerThread`: rows, rows read, executions, CPU and logical reads are summed over threads. Elapsed is the maximum over working threads. In a parallel plan thread 0 is the coordinator and is excluded when other threads exist; in a serial plan the single thread 0 is the worker.
- Row mode: times are cumulative, self = node minus what its children contribute.
- Batch mode: times are standalone, self = node.
- What a child contributes: a batch child contributes the sum of its contiguous batch zone (stopping at exchanges); a pass-through child without runtime counters (Compute Scalar) is looked through to its descendants; an exchange contributes its dominant branch.
- Parallel nodes: subtract within a thread, never across threads, then take the slowest thread.
- Exchanges (`Parallelism`): self time computed from worker threads only, and flagged as unreliable in every view. They are never ranked first in Top Operations without that flag being visible.
- Self CPU follows the same rules as elapsed.
- In a parallel plan the sum of self times can exceed the statement duration. That is shown as is, with a note, never corrected.
- Rows per execution = `ActualRows` / `ActualExecutions`. `EstimateRows` is already per execution. The two are compared, never the total actual against the estimate. The estimate-to-actual ratio is shown as a factor in both directions (10x over, 10x under).
- Measured cost: on a plan with operator times, each operator's measured share of the statement, on a basis chosen by the reader as in Plan Explorer: CPU (self CPU share), I/O (share of logical and physical reads), or CPU and I/O (the mean of the two shares, my call for the combination). It is shown as "actual %" next to the plan's "estimated %" wherever a cost appears: diagram labels and color scale, Top Operations, Plan Tree, properties panel, Overview. It is computed from the counters by the rules of this section, with no cost model, and is labeled as a measurement. Plans without operator times have no measured cost; the I/O basis alone remains available when reads are present. Decided with Rudi on December 4, 2026.
- Segment (subtree) time and CPU: the sum of the self values of the subtree's operators, not the root operator's reported time, so that batch mode zones, pass-through operators and exchanges are counted by the same rules as self time and the two views always agree. In a parallel segment this sum is CPU-like work, not wall clock, and is labeled so.
- Own estimated cost = `EstimatedTotalSubtreeCost` minus the children's subtree costs, floored at zero. Cumulative cost = subtree cost. Both are estimates in every plan, actual or not.

Three plan types are distinguished everywhere (plan list, header, defaults, text output), because they decide what can be measured:

- estimated: no runtime information;
- actual with operator times: `RunTimeCountersPerThread` carries `ActualElapsedms` and `ActualCPUms` (SQL Server 2014 SP2 and later, with the per-operator profile);
- actual without operator times: actual rows and executions, but no per-operator time (lightweight profiling, `sys.dm_exec_query_plan_stats`, older versions). Self time is not shown; the default metric is estimated own cost, with actual rows, executions and reads next to it, and rules that need time fall back on rows and reads. 21 of the 45 plans of the existing corpus have operator times, so this third type is common.

Additional per-node values, all read from the plan: physical and logical operator, object (database, schema, table, index, alias), estimated and actual execution mode, parallel flag, estimated rows, rebinds, rewinds, executions, row size, CPU and I/O cost, rows read, logical, physical, read-ahead, LOB reads, segment reads and skips (columnstore), memory fraction, predicates, seek predicates, output list, outer references, defined values, ordered flag, scan direction, forced index, `NoExpandHint`, row goal (`EstimateRowsWithoutRowGoal`), table cardinality, warnings, and the per-thread counters.

### 8.2 PostgreSQL exclusive time

- `Actual Total Time` is per loop: a node's total time = `Actual Total Time` x `Actual Loops`; exclusive time = that total minus the children's totals.
- `Actual Rows` is already per loop, unlike SQL Server; estimated rows (`Plan Rows`) are per loop too.
- Parallel workers: under `Gather` and `Gather Merge`, a node's times are averages over the processes that ran it. The exact rule (division by the number of processes, which counter, leader participation) must be written down in `docs/postgres-timing.md` from pev2's source and from lab plans before the code is written.
- InitPlan, SubPlan and CTE Scan: their time is counted separately or inside another node depending on the case. Same requirement: documented rule, checked on lab plans, before code.
- Buffers (shared, local, temp: hit, read, dirtied, written) and I/O timings are per node and cumulative like time; exclusive values are computed the same way.
- Input: JSON format. Text format is not read in version 1 (my call: the JSON is what `plans-d-execution` captures, and parsing text `EXPLAIN` is a project of its own).

### 8.3 Data size

Line widths can follow data size: rows x `AvgRowSize` (SQL Server) or rows x `Plan Width` (PostgreSQL), actual rows when known, estimated otherwise. Labeled as an estimate of size.

## 9. The screen

### 9.1 Layout

```
+------------+--------------------------------------------------------------+
| Plans      | Statements (tree, sortable grid)                             |
|            +--------------------------------------------------------------+
| audit/     | Statement header: type, duration, CPU, DOP, CE, warnings ... |
|  q01 *     +----------------------------------+---------------------------+
|  q02       |                                  | Properties of the         |
|  q03       |   Plan diagram (SVG)             | selected operator         |
|  ...       |   zoom, pan, minimap             | (filter box, all          |
|            |                                  | attributes, per thread)   |
|  [Open]    +----------------------------------+---------------------------+
|            | Overview | Top Ops | Plan Tree | Columns | Joins | Params |      |
|            | Expressions | Table I/O | Missing indexes | Analysis | Text | XML|
|            |   (grid of the selected tab)                                 |
+------------+--------------------------------------------------------------+
```

Panels are resizable and collapsible. The diagram and the tab area can be arranged top and bottom (default, suits wide plans) or side by side (suits long queries). Panel sizes, the arrangement, and the column choices of each grid are kept in the browser's local storage.

### 9.2 Plan list

- One entry per file, grouped by folder when a folder was opened. Shows engine, plan type (actual or estimated, in words), statement count, and total duration when actual.
- An entry shows a mark when its file changed on disk; it is reloaded on click.
- Removing an entry removes it from the server's memory, not from the disk.
- Plans are held in memory only. Restarting the tool reopens what the command line named, nothing more (my call: a session file is a feature of its own).

### 9.3 Statements

- A tree of the batch or procedure: statements, `IF` and `WHILE` conditions (`StmtCond`), nested calls when the plan has them. Columns: statement text (first line), estimated cost and its share, duration and CPU when actual, estimated and actual rows, operation count, warning count. Sortable.
- Selecting a statement loads its plan in every panel.
- Statement header, one line always visible: statement text (first line, the full text folds out, syntax colored), plan type in words, elapsed, CPU, DOP, and the count of warnings and spills. Everything else about the statement is in the Overview tab (section 9.6).
- PostgreSQL: one statement per file; the header shows planning and execution time.

### 9.4 Plan diagram

Drawing:

- Tree laid out by Go (coordinates in the API response), drawn by Svelte as SVG. Root on the left, data flowing right to left, as in SSMS and Plan Explorer; a toggle rotates it to top-down.
- Layout more compact than SSMS: a subtree is packed against its siblings rather than on a grid.
- Node: operator icon, physical operator, logical operator when different, object name (shortened, full name in tooltip and on a toggle), and one metric label above the node (section 9.4, labels). Badges for parallel, batch mode, warning, spill, and a mark on exchanges whose time is unreliable.
- Icons: the Microsoft documentation icons (CC BY 4.0) and the Fat Cow overlays, as prepared by `tools/sprite-microsoft.py` in the `rudi-bruchez/query-plan` fork. Attribution in the About panel and in the repository. PostgreSQL nodes use the same shapes by node type family (scan, index, join, aggregate, sort, other), with no icon of their own in version 1.

Metrics and color:

- Label and color scale by a chosen metric: measured cost (actual %, section 8.1), self elapsed, self CPU, logical reads, estimated own cost, estimated cumulative cost, estimate error factor. Default: self elapsed on an actual plan, estimated own cost on an estimated plan. The legend always says whether the metric is a measurement or an estimate.
- Color scale from pale yellow to red, as Plan Explorer.
- Edge width by actual rows, estimated rows or data size (section 8.3), with the value written on the edge. Default: actual rows when known.
- Edge color by estimate error, as in Performance Studio's minimap view: neutral when estimate and actual are within a factor of 10 (my call for the default), colored beyond.

Interaction:

- Mouse wheel zooms (from 5 % to 400 %), drag pans, a button fits the plan, a minimap shows the viewport on large plans.
- Hover shows a tooltip with the main values; click selects the node in every panel; the selected node is scrolled into view when selected elsewhere.
- Collapse and expand a subtree; a collapsed subtree shows its cumulative metric.
- Search box: by node id, operator, object or predicate text; matches are highlighted, Enter moves to the next.
- Cost filter: nodes below a threshold of the chosen metric fade out.
- Keyboard: arrow keys move to the parent, child and siblings; Escape clears the selection.

### 9.5 Properties panel

Every property of the selected node, as the SSMS Properties window (F4) shows them, nothing left out, but laid out to be read rather than searched. Opened by selecting a node anywhere; it can be widened to take the whole right half of the screen, and pinned so it stays on one node while another is selected (two panels side by side compare two nodes).

Order and grouping:

1. Summary at the top, always visible: operator (physical and logical), object and index in full, execution mode, then the values that matter most for this node in large type: self elapsed and self CPU with their share of the statement, executions, estimated rows per execution against actual rows per execution with the error factor, logical and physical reads. On an estimated plan, the estimated own cost and cumulative cost, labeled as estimates.
2. Warnings and analysis findings for this node, in color, before any other property.
3. Groups, each foldable, in this order: Predicates (seek predicate, residual predicate, probe residual, hash keys, outer references), Rows and executions (estimated and actual side by side in two columns), Time and CPU, I/O, Memory (grant fraction, spill details), Output list and defined values, Parallelism and per-thread counters, Estimated costs, Other attributes (everything else, alphabetical, so nothing is lost).

Readability:

- Estimated and actual values of the same measure are on the same line, never in two places as in SSMS.
- Values that deserve attention are highlighted, with the rule written in one place: an error factor of 10 or more, a residual predicate on a scan, a lookup, a spill, an implicit conversion, rows read far above rows returned, a thread with most of the work. Default and empty values (false flags, zero counters) are shown in a muted color, and can be hidden by a toggle.
- Predicates are formatted as SQL: brackets around plain names removed, database and schema prefixes shortened to the alias when it is unambiguous, `AND` and `OR` on separate indented lines, `CONVERT_IMPLICIT` highlighted, literals and parameters colored. The raw text stays one click away.
- `Expr1004` and other defined values are links: hovering shows the expression in full, clicking opens it in the Expressions tab. A column that comes from another operator links to that operator.
- Numbers have thousands separators and units (ms, rows, pages, KB or MB chosen by size); times above a minute also show minutes and seconds.
- Per-thread counters are a small table (one row per thread, coordinator marked, the busiest thread highlighted) with a bar per thread for rows and elapsed, so skew is visible at a glance.
- A filter box finds a property by name or value across all groups.
- Copy: a value, a group, or the whole panel as text.

PostgreSQL nodes use the same structure with their own properties (filters, rows removed, sort method, buffers, workers, loops).

### 9.6 Overview

The first tab, and the one shown when a plan is opened: everything about the statement as a whole, in one place, so that nothing plan-level has to be hunted for in the root node's properties as in SSMS. Same presentation rules as the properties panel (section 9.5): grouped, foldable, values that deserve attention highlighted, every item that concerns a node linked to it.

- Execution (actual plans): elapsed and CPU (`QueryTimeStats`), scalar UDF elapsed and CPU, DOP, threads reserved and used per branch (`ThreadStat`), rows returned, and the share of elapsed time spent waiting when the waits allow it.
- Waits: every wait of `WaitStats`, sorted by time, with wait count, time, and its share of the statement's elapsed time as a bar; a one-line meaning for the common wait types (`PAGEIOLATCH_*`, `CXPACKET`, `CXCONSUMER`, `RESOURCE_SEMAPHORE`, `LCK_M_*`, `SOS_SCHEDULER_YIELD`, `ASYNC_NETWORK_IO`, `IO_COMPLETION`, `HT*`, `BP*`, `MEMORY_ALLOCATION_EXT`, `WRITELOG`).
- Memory: the whole `MemoryGrantInfo` (serial required and desired, required, desired, requested, granted, max used, max query memory, grant wait time, last requested and feedback adjustment when present), shown as a bar where granted and used can be compared at a glance, with the percentage of the grant actually used, and the verdict when the grant is far too large or too small. Below it, the operators that consume memory (sorts, hashes, exchanges, spools) with their memory fraction and their share of the grant, and every spill with its level, threads, memory granted and used, and tempdb pages written and read.
- Warnings: every warning of the statement in one list, plan-level and operator-level together, grouped by kind (spills, implicit conversions, statistics, memory grant, no join predicate, waits), each linked to its node.
- Statistics used: the `OptimizerStatsUsage` list (table, statistics name, last update, modification count, sampling percent), with old statistics, high modification counts and low sampling highlighted, and the columns without statistics from the warnings.
- Compilation: compile time, compile CPU, compile memory, optimization level and early abort reason, cardinality estimation model version, cached plan size, parameterization (simple, forced, or none), whether the plan came from cache, `NonParallelPlanReason`, query hash and plan hash, plan guide, Query Store hints and forced plan, parameter sensitive plan dispatcher, `SET` options with the non-default ones highlighted, trace flags, and the SQL Server build that produced the plan.
- Parameters: compiled and runtime values, differences highlighted (the Parameters tab has the full grid).
- Missing indexes: their count and impact, linking to their tab.

When the root of the statements tree is selected in a multi-statement plan, the overview covers the whole batch: total elapsed and CPU, waits and warnings of all statements together, and the statements ranked by elapsed time (or estimated cost) with their share.

PostgreSQL (version 1.1): planning and execution time, JIT (functions, timings), triggers, settings that differ from defaults (`SETTINGS` option), buffers totals, workers planned and launched, and every spill to disk.

### 9.7 Tabs

Every grid: sortable on every column, filter per column, column chooser over every attribute of section 8.1 (or the PostgreSQL equivalents), copy cell, row or whole grid as tab-separated text. Selecting a row selects the node everywhere. Numbers right-aligned, with thousands separators and units.

- Top Operations: one row per operator. Default columns: node id, operator, object and index, self elapsed and its share, self CPU and its share, executions, estimated rows per execution, actual rows per execution, error factor, logical reads, physical reads, read-ahead reads, spill and warning marks. Default sort: self elapsed on an actual plan; estimated own cost on an estimated plan, where the tab title and every cost column say "estimated".

  Top Operations has two modes, switched by a toggle above the grid. Operators: one row per operator, with its own values (self time, self CPU, its own reads). Segments: one row per subtree, with cumulative values (time, CPU, reads, rows, data volume of the operator and everything below it); segments contained in a larger segment of nearly the same weight are folded under it, so the list shows the branches that matter rather than every ancestor of the hottest operator. Selecting a segment highlights the whole subtree in the diagram.

  Data volume columns, in both modes: actual rows (total over executions, and per execution), rows read, data size (section 8.3), and their share of the statement. Sorting by data size or rows puts the operators that move the most data on top, which is often where the time is not yet, but where it goes when the data grows. A bar in each sortable numeric cell shows the share at a glance.
- Plan Tree: the same columns as an indented, foldable tree. Estimate errors beyond the threshold, scans with a residual predicate and lookups are highlighted.
- Query Columns: for each column read by the query, the operator that reads it, the index used, whether it comes from a lookup, and estimated rows. Columns of the same operator grouped; lookups and the indexes used highlighted.
- Join Diagram: tables (by alias) and the columns that join them, from the join predicates, hash keys, merge keys and outer references of the plan. Views are already expanded to base tables in the plan, so no catalog is needed.
- Parameters: name, type, compiled value, runtime value, a mark when they differ. On an estimated plan only the compiled value exists, and the tab says so.
- Expressions: every defined value (`Expr1004` and the like): the operator that defines it, the scalar expression in full, the expressions it references and those that reference it.
- Table I/O: reads aggregated per object (logical, physical, read-ahead, LOB, segment reads and skips), actual plans only.
- Missing indexes: impact, table, equality, inequality and include columns, presented as hints about predicates the existing indexes do not serve. No DDL. A note recalls that the optimizer proposes them without weighing write cost or overlap with existing indexes.
- Analysis: the rule findings of section 10, sorted by severity, each linked to its node.
- Text: the full batch text, syntax colored, the selected statement highlighted. A button opens it in its own window (section 9.8).
- XML (or JSON for PostgreSQL): the raw plan, folded, searchable, selected node highlighted.

PostgreSQL shows the tabs that make sense for it: Overview, Top Operations, Plan Tree, Analysis, Text, JSON, and buffers in place of Table I/O. Parameters, Expressions and Missing indexes are hidden when the plan has nothing for them.

### 9.8 Query text window

Opened from the Text tab, the statement header or the statements tree, in a new browser tab, so it can sit on a second screen next to the plan.

- The text of the whole batch, syntax colored, with each statement marked and linked to its plan in the main window; the statement selected there is highlighted here.
- Copy, and download as `.sql`.
- Truncation: SQL Server cuts `StatementText` at about 4,000 characters without saying so (measured on SQL Server 2022 CU26 on December 4, 2026: an 11,350-character query gave a 3,999-character `StatementText`). A statement whose text reaches that length is shown with a banner saying it is probably truncated by SQL Server, and the same mark appears in the statements tree and the text output.
- Full text from a companion file: a file with the same name as the plan and the extension `.sql` (`plan.sql` next to `plan.sqlplan`), read when the plan is opened from the command line or a watched folder, or when both files are dropped together. When present it replaces the plan's text in this window, the Text tab and the text output, and the window says where the text comes from (plan, or companion file). Statements are matched to the companion text by searching each `StatementText` (its truncated start when truncated) in it; a statement that cannot be matched keeps the plan's text, marked.
- The plan's attributes that identify the text elsewhere are shown next to it, for later retrieval or for a manual lookup: `QueryHash`, and `StatementSqlHandle`, `ParentObjectId` and `DatabaseContextSettingsId` when the plan has them (plans from the cache, Query Store or Extended Events; an ad hoc `SHOWPLAN_XML` plan has only `QueryHash`).

SQLFerret already holds the full text of the queries it imports (Query Store and Extended Events). Having it write the companion `.sql` file when it exports a plan is a change to SQLFerret, made in its own repository, not part of this project.

## 10. Analysis rules

Each rule has an id, a severity (info, warning, critical), the node it is attached to, a one-line message and a longer explanation. Thresholds are constants in one Go file, with the reason for each value. The rules run in Go, so the text and JSON outputs show the same findings.

Version 1 set, SQL Server:

- Plan warnings as SQL Server writes them: spills (sort, hash, exchange, with level and volumes), implicit conversions affecting the plan, no join predicate (marked frequently benign), columns without statistics, unmatched indexes, memory grant warnings, plan-affecting waits.
- Estimate error: actual rows per execution differ from the estimate by a factor of 10 or more on an operator whose self time or reads matter.
- Fixed-guess selectivity: estimated rows divided by table cardinality falls in one of the bands extract.py lists (`CE_GUESS_BANDS`). The finding names the fingerprint, never the guess.
- Key or RID lookup with many executions.
- Scan with a residual predicate that discards most of the rows read (rows read against rows returned).
- Late filter: a Filter operator discarding most of its rows high in the plan.
- Nested loops whose inner side runs many times.
- Eager index spool (the optimizer built an index for lack of one). Eager table spools are not reported.
- Parallel skew: one thread does most of the rows of a parallel operator.
- Memory grant: granted far above used, or grant wait.
- Non-inlined scalar UDF with time spent (`UdfElapsedTime`).
- Compiled and runtime parameter values differ.
- Row goal in effect where actual rows far exceed the estimate.
- Serial plan with a reason that blocks parallelism.

Version 1 set, PostgreSQL:

- Estimate error by a factor of 10 or more.
- Rows removed by filter far above rows returned.
- Sort, hash or aggregate spilling to disk (`Sort Method: external`, `Batches` above 1, `Disk Usage`).
- Nested loop with many loops on the inner side.
- Workers planned but not launched.
- Temp buffers read or written.

Performance Studio's rule list is read during step 0 (section 15) for ideas; any rule taken from it cites it.

## 11. Architecture

### 11.1 Go packages

```
cmd/sql-plan-analyzer/     main: flags, opening files, starting the server, opening the browser
plan/                      engine-neutral model: Plan, Statement, Node, Attribute, Finding
plan/sqlserver/            showplan XML reader, encoding detection, self time (section 8.1)
plan/postgres/             EXPLAIN JSON reader, exclusive time (section 8.2)
plan/analysis/             rules (section 10)
internal/layout/           layout of the diagram (coordinates)
internal/server/           HTTP API, plan registry, watched folders, embedded assets
internal/textout/          text and JSON output
web/                       Svelte source, built by Vite into internal/server/dist
```

`plan` and its subpackages are public so SQL Auditor can import them; they depend on nothing outside the standard library. SQL Auditor reads estimated plans from Query Store and the plan cache, so what it needs is parsing, estimates and rules, not layout, which stays internal. The module declares `go 1.26`, the version of SQL Auditor's `go.mod`, so it can import the packages. No API stability is promised before the `v1.0.0` tag; SQL Auditor pins a version. The engine-neutral `Node` has the common fields (id, operator, object, estimated rows, actual rows per execution, executions, self elapsed, self CPU, own and cumulative estimated cost, reads, warnings, children) and an ordered list of engine-specific attributes (name, value, unit, group) that feeds the column chooser and the properties panel.

The diagram layout lives in Go so it is tested in Go and identical for every client (my call: it could live in the page; Go is easier to test against the corpus).

### 11.2 Command line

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

Engine detection: by extension (`.sqlplan`, `.xml`, `.json`), then by content (showplan namespace, or a JSON array whose first object has a `Plan` key). A folder is read one level deep (my call; recursive reading on a flag if needed later).

The watched folder is polled every two seconds with the standard library (my call: no fsnotify dependency; polling is enough for a folder of plan files).

### 11.3 HTTP server

- Listens on `127.0.0.1` only, no option to change it.
- A random token is created at startup and is part of the opened URL, as in sqltop (`internal/web/server.go`): every API route requires it (cookie set on first load, or header). The `Host` header must be `127.0.0.1:<port>` or `localhost:<port>`, against DNS rebinding. Uploads require the token in a header, so a form posted by another site fails.
- JSON API, versioned by path:
  - `GET /api/v1/plans`: the plan list.
  - `POST /api/v1/plans`: upload one or more files (drag and drop, Open button), 64 MiB per file.
  - `DELETE /api/v1/plans/{id}`.
  - `GET /api/v1/plans/{id}`: statements and plan header.
  - `GET /api/v1/plans/{id}/statements/{n}`: nodes, attributes, layout, findings, tabs.
  - `GET /api/v1/plans/{id}/raw`: the original file.
  - `GET /api/v1/events`: server-sent events for the plan list (watched folders, reloads).
- Plans are parsed once and kept in memory; statements are computed on first request and cached.

### 11.4 Front end

- Svelte, Vite, TypeScript (my call: types across the API boundary are worth the build step already accepted). No CSS framework. No grid library in version 1 (my call: sorting, filtering, a column chooser and a tree grid over a few thousand rows are a few hundred lines of Svelte; revisit if virtual scrolling of very large plans needs more).
- Every string from a plan is untrusted. It is inserted as text, never as HTML: `{@html}` is forbidden in the code base, checked by a test that greps the Svelte source. A strict Content Security Policy is sent by the server (`default-src 'self'`, no inline script).
- The built files in `internal/server/dist` are committed, so `go install` and `go build` work without Node (my call; a test checks that a fresh Vite build gives the same files, so they cannot drift from the source).
- Light and dark themes following the system setting.

## 12. Text and JSON output

`-format text` prints, per statement, in this fixed order (that of extract.py): plan type, plan warnings, timing, top operators by self time (or by estimated own cost on an estimated plan, saying so), top segments, top operators by data volume, estimate errors, parallelism, parameters, memory grant, waits, analysis findings, missing indexes as hints, and the operator tree. `-format json` gives the same content as the API's statement response, minus layout. Strings from the plan are stripped of control characters in text output (extract.py's `clean`), so a crafted plan cannot forge section headers in what a model reads.

## 13. Tests

Corpus, lab plans only:

- `~/Sources/Repos/query-plan/test_plans` (45 plans, 21 with per-operator times, 6 in actual batch mode). All but one were published by Justin Pealing in the public `html-query-plan` repository between 2011 and 2018, so they are public. `compute_scalar_pass_through.sqlplan` was added by Rudi on October 24, 2026 from a lab (confirmed by Rudi on December 4, 2026).
- New lab plans to capture on `sql2022` and `pg18` (skill `plans-d-execution`), so the corpus holds at least: an estimated plan; an actual row mode plan; an actual batch mode plan; a mixed plan with a row mode parent above batch mode children; a parallel plan with uneven threads; a nested loop with thousands of inner executions; a non-inlined scalar UDF; a procedure with several statements and an `IF`; a UTF-16 file and a UTF-8 file declaring UTF-16; a plan with parameters whose compiled and runtime values differ; a plan with a spill; a statement longer than 4,000 characters, with its companion `.sql` file; for PostgreSQL, a plan with loops above 1, a parallel plan, a plan with InitPlan, SubPlan and CTE Scan, and a plan with temp buffers.

Kinds of tests:

- Reference: for every SQL Server plan of the corpus, self elapsed and self CPU per node equal extract.py's to the millisecond. A script runs extract.py and stores its numbers in `testdata`, so the Go test does not need Python. extract.py can be wrong too: when a lab plan shows it is (from step 0, or from reading the per-thread counters by hand), the expected value is changed in a separate exceptions file, one entry per node with the reason and the evidence, and the case is reported upstream. The port does not wait for step 0. (My call: matching extract.py blindly would freeze its errors, which is the failure section 5 rules out.)
- PostgreSQL: exclusive times checked against pev2 on the corpus, by hand once, then frozen as expected values.
- Parsing: encodings, multiple statements, every tab's content on chosen plans.
- Layout: no overlapping nodes on any corpus plan.
- Security: every API route refuses a missing token and a foreign `Host`; a plan whose strings contain `<script>` and event handler attributes renders as text (end-to-end test); the response carries the CSP header.
- Offline: the served page references no `http://` or `https://` URL for scripts, styles, images or fonts.
- Front end: Vitest for grid sorting, filtering and formatting; one end-to-end test in a headless browser driven from Go, as sqltop's `e2e_test.go` does, covering: open a plan, select a node in the diagram, see it selected in Top Operations, sort, change columns.

## 14. Version 1 deliverables

Delivered in two steps (Rudi's choice of December 4, 2026). Version 1.0 is SQL Server complete: screen, tabs, rules, text and JSON output, and the importable package. Version 1.1 adds PostgreSQL. The engine-neutral model of section 11.1 is designed for both from the start, so 1.1 adds a reader and rules, not a new model; the PostgreSQL sections of this document describe 1.1.

The binary for the five platforms with checksums, a README with screenshots, `docs/plan-explorer-features.md`, `docs/postgres-timing.md`, a CHANGELOG, and the license notices.

## 15. Step 0, Performance Studio

Not a gate. Before or alongside the first tasks, on lab plans only:

1. Install `planview` (needs the .NET 10 runtime) and run it on the corpus.
2. Compare its per-operator times with extract.py's on the row mode, batch mode, parallel and nested loop plans. A disagreement is investigated, not averaged: one of the two is wrong, possibly ours.
3. Read its rule list and its properties panel for ideas.
4. Read the code of its browser version to know whether plans are processed locally. This matters for what Rudi tells clients, not for this tool.

Results go in `docs/performance-studio.md`.

## 16. Second part

Planned after version 1, not specified here. Plan comparison and re-estimated cost do not need a server but come in the same part:

- connection to SQL Server and PostgreSQL, with read-only credentials from a `.env` file (`internal/dotenv`, as in Rudi's other Go projects);
- capturing estimated and actual plans from a query typed in the tool;
- Query Store and plan cache browsing;
- Index Analysis as Plan Explorer does it (indexes and statistics of the tables, histogram, coverage colors);
- plan comparison (per operator and per measure, two plans of the same query);
- re-estimated cost: each operator's estimated CPU and I/O cost recomputed with actual rows and executions, to judge whether the optimizer's choice would have held with the right estimates. The SQL Server cost model is not published (Plan Explorer does not publish its own recalculation either), and its formulas are known by reverse engineering for a few operators only (scans, seeks, sorts). The feature is built only for operators whose formula is validated in the lab, against plans recompiled so that their estimates are right, and it is labeled as an approximation. Decided with Rudi on December 4, 2026.
- full query text from the server when the plan's text is truncated: Query Store by `query_hash` (`sys.query_store_query_text`), plan cache by `StatementSqlHandle` (`sys.dm_exec_sql_text`), module definition by `ParentObjectId` (`OBJECT_DEFINITION`);
- live query profile.

## 17. Licenses

- This repository: MIT.
- extract.py logic: MIT (Erik Darling), cited in the Go code that ports it.
- Operator icons: Microsoft documentation, CC BY 4.0, via the `rudi-bruchez/query-plan` fork; overlays: Fat Cow Farm Fresh icons. Attribution in the About panel and in `NOTICE`.
- Svelte (MIT) and any front-end dependency: notices bundled and shown in the About panel.

## 18. Left to the builder

- The tree layout algorithm, as long as the layout tests pass and it is more compact than SSMS on the corpus.
- The exact visual design, within the layout of section 9.1.
- The thresholds of section 10, each stated with its reason.
- The PostgreSQL timing rules, written in `docs/postgres-timing.md` before the code.
- Virtual scrolling in grids, if a corpus plan shows it is needed.
