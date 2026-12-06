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

The `extract.py` script of Erik Darling's `sqlserver-query-plans` plugin (MIT, https://github.com/erikdarlingdata/claude-plugins, version 1.6.1 installed locally) computes per-operator self time on SQL Server plans, including the parallel and batch mode cases. It was the starting point of section 8.1 and remains the reference on serial plans; above an exchange it is wrong in the case described in section 8.1.4.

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
- A plan file larger than 64 MiB is refused with a message, and so is a plan over the other limits of section 11.3. The memory the tool may use is bounded by a ceiling (3 GiB by default), not estimated from the file size: the size of what a plan builds depends on its shape (extract.py measured 8.5 times the file size on a 414 MB plan, and a 3.9 KB corpus plan weighs 7.7 times its size here).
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
| Tabs in version 1 | | all of Plan Explorer's file-based tabs (Wait Stats inside the Overview), plus analysis rules (section 10) |
| Text and JSON output | | in version 1 |
| SQL Auditor | importable Go package; nothing | importable Go package for parsing and computation |
| Name | | sql-plan-analyzer |
| Performance Studio | evaluate first and maybe shrink the project; use as second reference; skip | second reference and source of ideas, not a gate (section 15) |

## 8. Computation

This is the core of the tool, and the part where a mistake gives numbers that are wrong but believable.

### 8.1 SQL Server self time

These rules are this project's own. They started from `extract.py` (MIT, version 1.6.1 since December 4, 2026), which is cited in the Go code for the parts taken from it; section 8.1.4 says where it is wrong. The rules below fix that case, and section 13 says how they are validated.

#### 8.1.1 Threads and branches

- `RunTimeCountersPerThread` gives one counter set per thread. In a parallel plan, thread 0 is the coordinator: it carries no rows below the topmost exchange, and it alone runs the serial zone above the topmost Gather Streams. Its elapsed time on the operators of the parallel zones is usually 0 and sometimes not (measured by the second panel: 0 on 18 of 24 lab plans, 137 to 1,132 ms on the others), so it is not used as a wall clock. A serial plan has a single thread 0, which is the worker.
- A branch is a zone of the plan between exchanges (`Parallelism` operators). Thread numbers restart in every branch: thread 3 of the operator above a Repartition Streams and thread 3 of the operator below it are different workers (measured: `ThreadStat Branches="2" UsedThreads="32"` at DOP 16, both branches numbered 1 to 16). Per-thread arithmetic is therefore valid only between operators of the same branch.
- The counters of an exchange are those of its consumer side, so an exchange belongs to the branch of its parent. Its children belong to another branch.
- Execution mode: the actual mode of the operator (`ActualExecutionMode` on its counters), falling back on `EstimatedExecutionMode` when the counters do not have it (older builds). The two differ on real plans (adaptive joins, mode switches), and the actual one decides.
- Operators without `RunTimeInformation` (Compute Scalar and other pass-through operators) are looked through: what they would contribute is what their descendants contribute.

#### 8.1.2 Self elapsed and self CPU

Per thread first, then aggregated:

- Row mode: an operator's per-thread elapsed and CPU are cumulative (they include its children on the same thread). Self value on thread t = its value on t minus the contribution of its children on t, floored at zero.
- What a child contributes on thread t, for elapsed and for CPU alike: a row mode child, its own value on t; a batch mode child, the sum of its contiguous batch zone on t (the batch child and its batch descendants, stopping at exchanges and at row mode operators, whose own cumulative value is added instead); a pass-through child, the contributions of its descendants; an exchange child, its own consumer side value on t, never the values of the branch below it, capped at the parent's own value on t when the parent has a value on t, and left uncapped on a thread the parent lacks, since a Gather Streams on thread 0 above a Repartition Streams on threads 1 to n has no value on their threads and capping at nothing would make its whole elapsed look like waiting (a Gather Streams on thread 0 can report more than its parent and more than the statement, measured on five lab plans, and the excess is not the parent's). Since self values are floored at zero, the cap changes no self value; it matters wherever a contribution is used on its own, as in the exchange wait below.
- Batch mode: per-thread values are standalone. Self value on thread t = its value on t.
- Missing counters: when an operator lacks the value on one of its own threads (a thread entry with no elapsed or no CPU counter), or a child's contribution is unknown for the same reason, the self value of that kind is not computed: it stays unknown, never 0. The values built on it stay unknown too: the share, the segment elapsed, the exchange wait not explained by its branch. No corpus plan has this shape; a crafted or truncated plan can.
- Exchanges: their consumer side counters mix work and waiting on the other branch, and their children run on other threads, so nothing can be subtracted from them. An exchange has no self elapsed; its raw consumer side elapsed is shown instead, flagged as unreliable in every view, and it is never ranked first. Its self CPU is the sum of its consumer side CPU, flagged the same way (on `batch mode.sqlplan` the root Gather Streams has 977 ms on thread 0 while the zone below reports 0 on thread 0, so this is the coordinator's own work, which `extract.py` floors to 0).
- Exchange wait not explained by its branch: for each exchange, its maximum consumer side elapsed minus the largest contribution of the branch below it. Work that no counter records (a Compute Scalar evaluated at the exchange, the producer side) shows up there and nowhere else: on a lab plan at DOP 8 (`serial_above_overshoot2`), 10,086 ms at a Repartition Streams (node 6) whose child contributes at most 1,256 ms on any thread (the Distribute Streams below a Compute Scalar without counters), so 8,830 ms not explained, in a 12,131 ms statement whose largest self elapsed is 1,124. The definition, pinned: the maximum over threads of the exchange's consumer side elapsed, each capped at the statement's elapsed time, minus the maximum over threads of its child's contribution by the rules above (without the cap, the root Gather Streams of `row_par16`, 1,144 ms on thread 0 in a 574 ms statement, would show the whole statement as waiting). Above 10 % of the statement's elapsed it is listed in Top Operations as its own row, "wait at exchange N not explained by its branch", ranked by that value, and noted in the Overview.
- Aggregation: self elapsed = the maximum over worker threads (the slowest thread sets the pace), or the value of thread 0 for an operator that only thread 0 runs (a serial plan, the serial zone above a Gather Streams), and the per-thread values are kept for the skew view. Self CPU = the sum over all threads (CPU adds up across threads). The two are different clocks and are never shown as one.

Unattributed CPU and invariants, on every statement that has `QueryTimeStats` and operator times:

- Unattributed CPU = `CpuTime` minus the sum of self CPU. It is shown as its own row in Top Operations and in the Overview, never spread over the operators. It is labeled "CPU not reported by any operator", without naming a cause: the producer side of exchanges and operators without counters are likely, but neither is measured, and batch plans without a Repartition Streams also leave some. Measured on a prototype of these rules (December 4, 2026): 20 ms of 14,659 on `inequality_index.sqlplan` (DOP 6), 7 ms of 1,822 on a lab plan at DOP 4, 1 ms of 647 on a serial mixed plan, 311 ms of 1,384 and 667 ms of 2,084 on the same query with a Repartition Streams at DOP 4 and DOP 16, and 53,922 ms of 59,699 on a lab plan where a Compute Scalar without counters does the work between two exchanges.
- Inconsistent counters: when one operator's cumulative counters, summed over threads, already exceed `CpuTime` (or, in a serial plan, its elapsed exceeds `ElapsedTime`) by more than rounding, the plan's counters disagree with its `QueryTimeStats` and no rule can reconcile them. Measured on `spilltotempdb.sqlplan` (2017 RTM): the Index Insert alone reports 52,567 ms of CPU against a `CpuTime` of 36,177. The statement is then marked "operator counters exceed the statement totals" in the Overview, unattributed CPU is not shown (never a negative value), and shares use the sum of self CPU as their basis (section 8.1.5).
- Invariant checked by the tests, on every other statement: the sum of self CPU never exceeds `CpuTime` by more than rounding (1 ms per operator), which catches double counting by the rules themselves; in a serial plan, the same holds for self elapsed against `ElapsedTime`. A statement that breaks it is shown with a warning in the Overview saying the tool's arithmetic is at fault.
- In a parallel plan, the sum of self elapsed is neither bounded by `ElapsedTime` nor equal to it, since branches run at the same time and exchanges have no self elapsed. That is shown as is, with a note.

#### 8.1.3 Rows, executions and estimates

- `EstimateExecutions` does not exist in showplan. Estimated executions = 1 + `EstimateRebinds` + `EstimateRewinds`. Estimated total rows = `EstimateRows` x estimated executions.
- Actual total rows = the sum of `ActualRows` over threads. Logical executions are decided by the operator's position, as `extract.py` 1.6.1 does (`rebinds_child`, `thread_local`), not by the pattern of the counters, which cannot tell the cases apart (measured by the second panel: the same "one execution on every thread" is 16 full scans below a per-thread spool and one shared scan elsewhere). In a serial plan, `ActualExecutions`. In a parallel branch, an operator on the inner side of a Nested Loops (or the third input of an Adaptive Join) with no exchange between it and that join runs whole executions on each thread: the sum over threads. Elsewhere threads share each execution, and an exchange is always treated as shared even on the inner side of a Nested Loops (lab plan `batch_hash_table_build`: one outer row, 1 execution on each of 12 threads, one real execution, where `extract.py` gives 12): the maximum over threads, which also gives N, not N x DOP, for a parallel branch rebound N times under a serial Nested Loops. Known miss, inherited from `extract.py`: a shared parallel scan on the inner side of a serial Nested Loops above a Gather Streams gives DOP executions instead of 1 (lab plan `nl_scalar_then_par`); it stays in the corpus as an expected failure until a rule fixes it.
- Actual rows per execution = actual total rows / logical executions. An operator with zero executions was not executed and shows "not executed", never a division.
- The estimate error factor compares actual rows per execution (actual total rows / logical executions) with `EstimateRows`, shown in both directions (10x over, 10x under). Comparing totals reports 16x on `nl_spool_dop16` node 5, whose single estimated execution runs once per thread, with an exact estimate per execution (found by the plan review panel). Both sides are floored at one row per execution before the comparison: SQL Server never estimates below one row in practice, an operator that returned nothing against an estimate of a million rows is the most extreme overestimate and must show as one, and an inner side estimated at 0.3 rows that returned 0.3 is exact. The execution count error (logical executions against estimated executions) is shown next to it, not folded into the factor. Dividing summed rows by summed executions in a parallel branch divides by the DOP and reports exact estimates as 16x errors on a DOP 16 plan (`extract.py` did so before 1.5.7).

#### 8.1.4 Where extract.py is wrong

The review panel ran `extract.py` 1.5.4, the version installed at the time, and found three defects. Two were already fixed upstream: 1.5.6 (October 19, 2026) sums self CPU over threads and subtracts whole batch zones, and 1.5.7 (November 11, 2026) no longer divides parallel operators' rows by the thread count. The installed plugin was updated to 1.6.1 on December 4, 2026, and the reference is now 1.6.1.

One defect remains in 1.6.1, reproduced by the author on December 4, 2026 and reported upstream as issue #89 (https://github.com/erikdarlingdata/claude-plugins/issues/89): `_child_by_thread` looks through an exchange to the per-thread values of the branch below, keyed by thread number, and subtracts them from the operator above, although those threads are other workers. On a lab plan at DOP 16, a Hash Match (Aggregate) above a Repartition Streams gets 549 ms of self elapsed (564 minus 15, the elapsed of thread 15 of the scan in the other branch), 96 % of a 574 ms statement; subtracting the exchange's own consumer side counters on the same thread gives 199 ms on the busiest thread. Its self CPU is affected the same way (498 ms in 1.6.1, 318 ms by the rules of 8.1.2). The same shape at DOP 4: 398 ms against 237 ms.

#### 8.1.5 Segments and measured cost

- Segment (subtree) CPU = the sum of the self CPU of its operators: real work, additive, never more than the statement's CPU when the invariants hold.
- Segment elapsed is shown only in a serial plan, where it is the root's contribution to its parent by the rules of 8.1.2 (cumulative elapsed in row mode, batch zone sum in batch mode), capped at the statement's elapsed. In a parallel plan no counter gives a segment's wall clock: the branches overlap, and a root's own branch can be shorter than a branch it contains (measured: a whole plan worth 25 ms by that definition in a 166 ms statement). Segments mode there ranks by segment CPU and data volume, and says why elapsed is missing.
- Measured cost, on a plan with operator times: each operator's share of the statement, on a basis chosen by the reader as in Plan Explorer. CPU: self CPU divided by `CpuTime`, the unattributed CPU row taking the rest, so the column adds up to 100 % with that row; when the statement has no `QueryTimeStats` or its counters are inconsistent (8.1.2), divided by the sum of self CPU instead, and the column header says so. That sum is not known when an operator with counters has no self CPU (8.1.2), and the missing CPU can be most of the statement's: no operator then gets a CPU or combined share, and the text output says why. I/O: logical reads divided by the sum of logical reads over the statement (physical reads are a subset of logical reads and are shown in their own column, not added). CPU and I/O: the mean of the two shares. A basis whose denominator is zero (a plan with 0 ms of CPU, a columnstore plan whose logical reads are all 0) is shown as not available, never as 0 %; the mean then uses the other share alone, and says so. Every "share" in the interface (9.5, 9.7) is this same number, so the panel, the grid and the color scale never disagree. Shown as "actual %" next to the plan's "estimated %" wherever a cost appears: diagram labels and color scale, Top Operations, Plan Tree, properties panel, Overview. Labeled as a measurement. Decided with Rudi on December 4, 2026; denominators fixed after the review panel.
- Waits are aggregated over threads and can exceed the elapsed time: the Overview shows wait time in milliseconds and, as a ratio, wait time divided by elapsed time, labeled so, never as a share of the elapsed time.
- Own estimated cost = `EstimatedTotalSubtreeCost` minus the children's subtree costs, floored at zero. SQL Server caps every operator's `EstimatedTotalSubtreeCost` at the statement cost in showplan (Rudi's issue #51 on `erikdarlingdata/claude-plugins`, measured on 2022 CU28 and 2025 CU10 and CU11): a node whose subtree cost equals the statement cost and exceeds its parent's is capped, and its own cost is shown as unknown rather than as the whole plan; so is its parent's, which would otherwise subtract a lowered child cost (as `extract.py` 1.6.1 does with `self_cost_unknown`). Cumulative cost = subtree cost. Both are estimates in every plan, actual or not.

#### 8.1.6 Plan types

Three plan types are distinguished everywhere (plan list, header, defaults, text output), per statement, because they decide what can be measured:

- estimated: no runtime information;
- actual with operator times: `RunTimeCountersPerThread` has `ActualElapsedms` and `ActualCPUms` (SQL Server 2014 SP2 and later, with the per-operator profile). Per-operator reads (`ActualLogicalReads` and the others) exist only on this type;
- actual without operator times: `ActualRows` and `ActualExecutions` per thread, but no per-operator time and no per-operator reads (lightweight profiling, `sys.dm_exec_query_plan_stats`, older versions). Self time and measured cost are not shown; the default metric is estimated own cost, with actual rows and executions next to it, and rules that need time or reads fall back on rows.

`QueryTimeStats` is absent from many actual plans of either type (26 actual statements of the corpus). Statement elapsed and CPU are then shown as not available, never replaced by the root operator's counters. 21 of the 56 plan files of the existing corpus have operator times, so the third type is common.

Additional per-node values, all read from the plan: physical and logical operator, object (database, schema, table, index, alias), estimated and actual execution mode, parallel flag, estimated rows, rebinds, rewinds, executions, row size, CPU and I/O cost, rows read, logical, physical, read-ahead, LOB reads, `SegmentReads` and `SegmentSkips` (columnstore, without the Actual prefix), memory fraction, predicates, seek predicates, output list, outer references, defined values, ordered flag, scan direction, forced index, `NoExpandHint`, row goal (`EstimateRowsWithoutRowGoal`), table cardinality, warnings, and the per-thread counters.

### 8.2 PostgreSQL exclusive time

Facts measured on PostgreSQL 18.6 (pagila) by the review panel and the author on December 4, 2026:

- `Actual Total Time` and `Actual Rows` are per loop; estimated rows (`Plan Rows`) are per loop too. A node's total time = `Actual Total Time` x `Actual Loops`; for a node and children in the same process and without the cases below, exclusive time = that total minus the children's totals. This holds for serial nodes, correlated SubPlans (checked at 300 loops) and never-executed nodes (loops 0).
- The rule fails, giving negative or double-counted values, in these cases, each seen on a lab plan: under `Gather` and `Gather Merge`, where a child's loops count the processes (workers plus the leader when it participates) and its time is an average over them (Gather -2,066 ms by the formula); an InitPlan, whose time is also inside the node that uses its result; a materialized CTE, whose subtree is counted again in the first CTE Scan that reads it; Memoize, whose child has fewer loops than it; and per-loop times rounded to 1 microsecond, so that 16,000 loops at 0.001 ms give 16 ms that could be 8 or 24 (a Memoize over 51,805 loops prints 0.000 per loop, which is this case).
- Buffers (shared, local, temp: hit, read, dirtied, written) are totals over all loops, not per loop, and cumulative over children: an inner Index Only Scan with 997 loops reports 2,982 to 2,991 hits depending on the run, about three per loop, and its parent's hits include them. Exclusive buffers = the node's buffers minus its children's buffers, never multiplied by loops, with the same exceptions as time: an InitPlan's and a materialized CTE's buffers are also counted in the node that uses them (measured: -636 to -654 blocks by the plain formula). Under `Gather`, the partial nodes' buffers are already the total of the processes.
- No single check proves the rules: "no negative value" misses a rule that subtracts too little (measured: an InitPlan cheaper than its parent counted twice, all values positive), and the plain sum telescopes to the root whatever the rules. The checks are therefore: no negative value beyond rounding; once the special rules apply, the sum of exclusive times within rounding of the root's total; and hand-checked expected values on each lab plan of the failing cases, written in `testdata` with the reasoning, compared with pev2.

Before any PostgreSQL code (version 1.1), `docs/postgres-timing.md` writes the rule for each failing case from pev2's source and the lab plans above, kept in `testdata`, and states how rounding is shown (a time from a per-loop value under 0.01 ms is marked approximate).

Input: JSON format. Text format is not read (my call: the JSON is what `plans-d-execution` captures, and parsing text `EXPLAIN` is a project of its own).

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

Panels are resizable and collapsible. The diagram and the tab area can be arranged top and bottom (default, suits wide plans) or side by side (suits long queries). Panel sizes, the arrangement, and the column choices of each grid are saved by the server (section 9.2).

### 9.2 Plan list

- One entry per file, grouped by folder when a folder was opened. Shows engine, plan type in words (section 8.1.6), statement count, and total duration when the plan has `QueryTimeStats`.
- An entry shows a mark when its file changed on disk; it is reloaded on click.
- Removing an entry removes it from the server's memory, not from the disk.
- Plans are held in memory only. Restarting the tool reopens what the command line named, nothing more (my call: a session file is a feature of its own).
- Interface settings (panel sizes, arrangement, column choices, chosen metric) are saved by the server in the user's configuration directory (`os.UserConfigDir`, `sql-plan-analyzer/settings.json`), not in the browser's local storage: local storage is per origin, the origin includes the port, and the default port changes at every start. When `os.UserConfigDir` fails (no `HOME`), settings are kept for the session only, with a one-line warning at startup.

### 9.3 Statements

- A tree of the batch or procedure: statements, `IF` and `WHILE` conditions (`StmtCond`), nested calls when the plan has them, cursor statements (`StmtCursor`) with one child per cursor operation (`PopulateQuery`, `FetchQuery`), each with its own operator tree. Columns: statement text (first line), estimated cost and its share, duration and CPU when actual, estimated and actual rows, operation count, warning count. Sortable.
- Selecting a statement loads its plan in every panel.
- Statement header, one line always visible: statement text (first line, the full text folds out, syntax colored), plan type in words, elapsed, CPU, DOP, and the count of warnings and spills. Everything else about the statement is in the Overview tab (section 9.6).
- PostgreSQL: one statement per file; the header shows planning and execution time.

### 9.4 Plan diagram

Drawing:

- Tree laid out by Go (coordinates in the API response), drawn by Svelte as SVG. Root on the left, data flowing right to left, as in SSMS and Plan Explorer; a toggle rotates it to top-down.
- Layout more compact than SSMS: a subtree is packed against its siblings rather than on a grid.
- Node: operator icon, physical operator, logical operator when different, object name (shortened, full name in tooltip and on a toggle), and one metric label above the node (see Metrics and color below). Badges for parallel, batch mode, warning, spill, and a mark on exchanges whose time is unreliable.
- Icons: the Microsoft documentation icons (CC BY 4.0) and the Fat Cow overlays, as prepared by `tools/sprite-microsoft.py` in the `rudi-bruchez/query-plan` fork. Attribution in the About panel and in the repository. PostgreSQL nodes use the same shapes by node type family (scan, index, join, aggregate, sort, other), with no icon of their own in version 1.

Metrics and color:

- Label and color scale by a chosen metric: measured cost (actual %, section 8.1), self elapsed, self CPU, logical reads, estimated own cost, estimated cumulative cost, estimate error factor. Default: self elapsed on an actual plan with operator times, estimated own cost on the two other plan types (section 8.1.6). The legend always says whether the metric is a measurement or an estimate.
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
- Predicates are formatted as SQL: brackets around plain names removed, database and schema prefixes shortened to the alias when it is unambiguous, `AND` and `OR` on separate indented lines, `CONVERT_IMPLICIT` highlighted, literals and parameters colored. The raw text stays one click away. A predicate over 64 KiB (`MaxFormattedPredicate`, corpus maximum 623 bytes) is shown as written, unformatted, and indentation stops at 32 parenthesis levels (`MaxPredicateIndent`): deeper conditions are written at that level.
- `Expr1004` and other defined values are links: hovering shows the expression in full, clicking opens it in the Expressions tab. A column that comes from another operator links to that operator.
- Numbers have thousands separators and units (ms, rows, pages, KB or MB chosen by size); times above a minute also show minutes and seconds.
- Per-thread counters are a small table (one row per thread, coordinator marked, the busiest thread highlighted) with a bar per thread for rows and elapsed, so skew is visible at a glance.
- A filter box finds a property by name or value across all groups.
- Copy: a value, a group, or the whole panel as text.

PostgreSQL nodes use the same structure with their own properties (filters, rows removed, sort method, buffers, workers, loops).

### 9.6 Overview

The first tab, and the one shown when a plan is opened: everything about the statement as a whole, in one place, so that nothing plan-level has to be hunted for in the root node's properties as in SSMS. Same presentation rules as the properties panel (section 9.5): grouped, foldable, values that deserve attention highlighted, every item that concerns a node linked to it.

- Execution (actual plans): elapsed and CPU (`QueryTimeStats`, shown as not available when the plan lacks it), scalar UDF elapsed and CPU, DOP, `ThreadStat` (branches, threads used, threads reserved per NUMA node from `ThreadReservation`; the plan does not give threads per branch), rows returned, and unattributed CPU (section 8.1.2).
- Waits: every wait of `WaitStats` (`WaitType`, `WaitTimeMs`, `WaitCount`; showplan has no signal time), sorted by time, with a bar relative to the longest wait. Waits add up over threads and can exceed the elapsed time (measured: 25 ms of `CXSYNC_PORT` in a 20 ms statement), so their total is shown as a ratio to the elapsed time, labeled as such, never as a share of it. A one-line meaning is given for the common wait types (`PAGEIOLATCH_*`, `CXPACKET`, `CXCONSUMER`, `CXSYNC_PORT`, `RESOURCE_SEMAPHORE`, `LCK_M_*`, `SOS_SCHEDULER_YIELD`, `ASYNC_NETWORK_IO`, `IO_COMPLETION`, `HT*`, `BP*`, `MEMORY_ALLOCATION_EXT`, `WRITELOG`).
- Memory: the whole `MemoryGrantInfo` (serial required and desired, required, desired, requested, granted, max used, max query memory, grant wait time, last requested and feedback adjustment when present), shown as a bar where granted and used can be compared at a glance, with the percentage of the grant actually used, and the verdict when the grant is far too large or too small. Below it, the operators that consume memory (sorts, hashes, exchanges, spools) with their memory fraction and their share of the grant, and every spill with its level, threads, memory granted and used, and tempdb pages written and read.
- Warnings: every warning of the statement in one list, plan-level and operator-level together, grouped by kind (spills, implicit conversions, statistics, memory grant, no join predicate, waits), each linked to its node.
- Statistics used: the `OptimizerStatsUsage` list (table, statistics name, last update, modification count, sampling percent), with old statistics, high modification counts and low sampling highlighted, and the columns without statistics from the warnings.
- Compilation: compile time, compile CPU, compile memory, optimization level and early abort reason, cardinality estimation model version, cached plan size, parameterization (`StatementParameterizationType`), `RetrievedFromCache`, `NonParallelPlanReason`, query hash and plan hash, plan guide, Query Store hints and the parameter sensitive plan dispatcher (`Dispatcher`, SQL Server 2022 and later), `SET` options with the non-default ones highlighted, trace flags, and the SQL Server build that produced the plan. The element and attribute names of the plan guide, the Query Store hints and the dispatcher are taken from a lab plan of each before they are coded, not from the documentation alone. A forced plan is shown from `UsePlan="1"` on `QueryPlan` (measured on CU26 with a plan forced by Query Store), as "plan forced (USE PLAN hint or Query Store)": the XML does not say which, and a forced trivial plan did not carry the attribute. Which mechanism forced it comes from the catalog (second part).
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
- Join Diagram: tables and the columns that join them, from the plan alone: merge joins (`InnerSideJoinColumns`, `OuterSideJoinColumns`), hash joins (`HashKeysBuild`, `HashKeysProbe`), nested loops (`OuterReferences` and the inner side's seek predicates and predicates). A table instance is identified by its alias when the plan has one, otherwise by the operator that reads it, so that a table joined to itself without alias (a CTE or a view used twice) shows two instances. A key that is an expression (`Expr1009`, `Union1046`) is resolved through the defined values when it maps to a column, otherwise shown as the expression. Views are expanded to base tables except an indexed view read with `NOEXPAND`, which is shown as the view. No catalog is read. The work of the tab is budgeted per statement: 10,000,000 units (`MaxJoinWork`: classes compared, ancestor steps, candidate readers, columns compared, nodes and elements visited), against a corpus maximum of 378, and at most 100,000 edges (`MaxJoinEdges`, corpus maximum 16). Past the work budget a reader starts its own class, a key resolves to no instance and a nested loops join gets no edges.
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
- Full text from a companion file: a file with the same name as the plan and the extension `.sql` (`plan.sql` next to `plan.sqlplan`), read when the plan is opened from the command line or a watched folder, or when both files are dropped together. When present it replaces the plan's text in this window, the Text tab and the text output, and the window says where the text comes from (plan, or companion file).
- Limits of the companion: a companion file over 16 MiB (`MaxCompanionBytes`) is refused with an error naming the limit, on every route that reads one (folder, command line, upload). Matching spends at most 4 GiB of scanning (`CompanionScanBudget`, about 2 s), each search charging at least 64 bytes; a script matched in order spends about its own length once, and a legitimate 534 KB script of 5,000 statements beside 5,000 absent ones was charged about 1.1 GB. Past the budget the remaining statements are not found and keep the plan's text.
- Matching statements to the companion text, in statement order, each search starting after the previous match. A plain search fails on real plans (measured by the review panel): an actual plan's `StatementText` of an auto-parameterized statement is normalized (`SELECT [x] FROM [dbo].[t] WHERE [x]=@1` for `select x from dbo.t where x = 12345`); an estimated or cached plan's text includes the comments and the separator before the statement; Query Store's `query_sql_text` drops comments and separators and starts with the parameter list (`(@1 tinyint)SELECT ...`). Both texts are therefore normalized before the search, outside string literals and quoted identifiers only: comments removed (a comment left open by the truncation is removed to the end of the text), all whitespace removed, brackets around plain names removed, case folded, a leading parameter list removed. A statement whose plan text is auto-parameterized (`@1`, `@2` placeholders, `StatementParameterizationType`) is not matched and keeps the plan's text: SQL Server rewrites such text, not only its spacing (measured: `BETWEEN 10 AND 20` becomes `>=@1 AND <=@2`, `x = -5` becomes `=@1`, aliases lose `AS`, `ORDER BY` gains `ASC`), and such simple statements are far below the 4,000-character truncation that this feature exists for. Repeated statements are resolved by order: each search starts after the previous match, so five identical statements take the five occurrences in turn. A statement not found keeps the plan's text, marked, and the next search still starts after the last match.
- The plan's attributes that identify the text elsewhere are shown next to it, for later retrieval or for a manual lookup: `QueryHash`, `StatementSqlHandle`, `ParentObjectId` and `DatabaseContextSettingsId`, each when the plan has it. Measured: actual plans (`SET STATISTICS XML`) and plans from the cache, Query Store or Extended Events have the four; an ad hoc `SHOWPLAN_XML` plan compiled for the first time has only `QueryHash`; a trivial plan has no `QueryHash` at all.

SQLFerret already holds the full text of the queries it imports (Query Store and Extended Events). Having it write the companion `.sql` file when it exports a plan is a change to SQLFerret, made in its own repository, not part of this project.

## 10. Analysis rules

Each rule has an id, a severity (info, warning, critical), the node it is attached to, a one-line message and a longer explanation. Thresholds are constants in one Go file, with the reason for each value. The rules run in Go, so the text and JSON outputs show the same findings.

Version 1 set, SQL Server:

- Plan warnings as SQL Server writes them: spills (sort, hash, exchange, with level and volumes), implicit conversions affecting the plan, no join predicate (marked frequently benign), columns without statistics, unmatched indexes, memory grant warnings, plan-affecting waits.
- Estimate error: estimated and actual total rows (section 8.1.3) differ by a factor of 10 or more on an operator whose self time, rows or reads matter.
- Fixed-guess selectivity: estimated rows divided by table cardinality falls in one of the bands extract.py lists (`CE_GUESS_BANDS`). The finding names the fingerprint, never the guess.
- Key or RID lookup with many executions.
- Scan with a residual predicate that discards most of the rows read (`ActualRowsRead` against rows returned; plans with operator times only, the only type that has rows read).
- Late filter: a Filter operator discarding most of its rows high in the plan.
- Nested loops whose inner side runs many times: actual executions on an actual plan, 1 + `EstimateRebinds` + `EstimateRewinds` on an estimated plan.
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
- Sort, hash or aggregate spilling to disk, with the JSON keys measured on 18.6: a sort with `Sort Method` `external merge` (or `Sort Space Type` `Disk`), a Hash node with `Hash Batches` above 1 (it has no `Disk Usage` key), a HashAggregate with `HashAgg Batches` above 1 or a `Disk Usage` key. `Batches` alone is the text format's label.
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

Engine detection: by extension (`.sqlplan`, `.xml`, `.json`), then by content for any other extension (showplan namespace, or a JSON array whose first object has a `Plan` key), so a misspelled `.sqplan` file opens. A folder is read one level deep (my call; recursive reading on a flag if needed later). Inside a folder, a file that is a symbolic link is skipped, and so is a companion `.sql` that is a link: the folder is opened as a root and every entry is read through it, so a link cannot send the read outside the folder. A watched folder deleted and created again is opened again, by walking the place it resolved to when first opened, one component at a time and following no link, so a link on a parent directory is never followed; when the walk is refused, or that place could not be resolved at the first open, the root kept is used and stderr says the folder is not read again. A file named on the command line is read even when it is a link, since the user named it. A folder of more than 100,000 entries is refused.

The watched folder is polled every two seconds with the standard library (my call: no fsnotify dependency; polling is enough for a folder of plan files). A new or changed file is read only once its size and modification time are the same on two consecutive polls, so a file still being written is not parsed half-way.

### 11.3 HTTP server

- Listens on `127.0.0.1` only, no option to change it. Default port: any free port.
- A random token is created at startup and is part of the opened URL, as in sqltop (`internal/web/server.go`). No cookie: cookies are not scoped by port, so a cookie set here would be sent to every other local server on `127.0.0.1` (reproduced by four reviewers in headless Chrome, with `HttpOnly` and `SameSite=Strict`), and sqltop refuses one for that reason.
- What needs the token: every API route, which takes it in a header (`X-Spa-Token`); the server-sent events stream and the query text window, which take it in the URL (`?t=`), since `EventSource` cannot send a header and a new tab opens from a URL. The page reads the token from its own URL at load and keeps it in memory.
- What does not: the page itself and the built assets (scripts, styles, icons). They contain no plan data, and serving them without the token lets Vite's separate asset files load. Plans and everything derived from them are only reachable through the API.
- The `Host` header must be `127.0.0.1:<port>` or `localhost:<port>`, against DNS rebinding. A request without the token header fails, so a form posted by another site cannot upload.
- Response headers on every response: the Content Security Policy of section 11.4, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` (the token is in the URL), and `Cache-Control: no-store` on every response, the page included since its URL holds the token, as sqltop does.
- Downloads (the raw plan, the companion text) are fetched with the token header and saved through a `blob:` URL, since a plain link cannot send a header (measured to work under the CSP of 11.4 by the second panel).
- JSON API, versioned by path:
  - `GET /api/v1/plans`: the plan list.
  - `POST /api/v1/plans`: upload one or more files (drag and drop, Open button), 64 MiB per file, enforced on the body as it is read (`http.MaxBytesReader`, not `Content-Length`), and the request as a whole refused once it would take the files held past the cap below.
  - `DELETE /api/v1/plans/{id}`.
  - `GET /api/v1/plans/{id}`: statements and plan header.
  - `GET /api/v1/plans/{id}/statements/{n}`: nodes, attributes, layout, findings, tabs.
  - `GET /api/v1/plans/{id}/raw`: the original file, as `application/octet-stream` with `Content-Disposition: attachment`, never rendered by the browser.
  - `GET /api/v1/settings` and `PUT /api/v1/settings`: interface settings (section 9.2).
  - `GET /api/v1/events?t=<token>`: server-sent events for the plan list (watched folders, reloads).
- Plans are parsed once and kept in memory; statements are computed in full when the plan is loaded (simpler, and the limits below bound the cost). Plans are untrusted input, and the bounds are these.
  - Memory ceiling: a watchdog samples the process every 20 ms. Past the ceiling (3 GiB, or `SPA_MEMORY_CEILING_MB` from 128 to 1,048,576 MiB) the tool names the plan being loaded and exits with status 3. No allocation is sized from a number read in a plan: the watchdog cannot stop one large allocation, which overshoots by its whole size (measured: 3 GiB past a 256 MiB ceiling in one step), so every such allocation is bounded by a named constant.
  - Limits of one plan, each a named constant of `plan/sqlserver/decode.go` with its reason and the corpus maximum it was sized against (the 128 corpus files, measured on 6 December 2026): 64 MiB (`MaxPlanBytes`), 2,500,000 XML elements (corpus 7,872), 4,000,000 attributes (21,533), 10,000 attributes on one element (20), 4 MiB in one attribute value (3,999 bytes), nesting depth 1,024 (93), 200,000 operators (125), 300,000 statements (42), 60,000 operators in a statement (125), 16 operations in a cursor, names of 1,024 bytes (37), 3,000,000 expression references and 64 MiB of their names in a statement (135 and 1,488 bytes). A plan over one is refused with an error that names the limit and its value and wraps `sqlserver.ErrLimit`. A companion file is limited to 16 MiB. Out-of-range numbers read as absent, so output stays finite; an `ActualRows` or `EstimateRows` read as absent is shown as not available, never as 0 rows.
  - Analysis in a child process: before the tool loads a plan it runs the same load, the outputs and the per-request passes in a child process (its own binary), under a deadline of 120 s (a legitimate 64 MB plan of 127,340 one-operator statements measured about 29 s) and a memory ceiling of three fifths of the tool's (1,843 MiB). A plan whose analysis passes either is refused without the tool holding it; the child's peak then bounds what the tool does with that plan. Measured on the heaviest legitimate shapes, a plan of 40,000 scans took 9.9 s and 1,381 MiB in the child, 54,000 scans with 7 threads 12.4 s and 1,410 MiB, 140,000 one-operator statements 19.0 s and 1,256 MiB. A reserve check refuses a plan, for now, when the tool's memory plus the child's peak would come near the ceiling; Reload retries it once memory is free.
  - Plans held: the files held add up to at most 128 MiB, and the memory they take (the weight measured in the child) to at most a quarter of the ceiling (768 MiB). Legitimate plans weigh 1.3 to 4.8 times their size when large and up to 7.7 times when small, so a folder of many small plans can reach the weight cap before its size suggests it. The registry holds at most 10,000 entries (`MaxEntries`), loaded or not, since the list marshals every one; a folder is cut at it in name order, and the number skipped is printed on standard error. Beyond a cap a new plan is refused with a message saying which plans to close, and those of a folder past it are listed as not loaded. Files from the command line or a folder load in name order, one plan at a time.
  - Measurements (the figures for the 43.15 MB plan and for the stress set were taken before the child analysis existed, which adds a second load of each plan): a plan of 43.15 MB built to stress the ceiling loaded in 3.0 s with 446 MB at its peak under the default ceiling, and a ceiling of 128 MiB stopped it in 0.17 s with status 3. On a 50 MB plan made of the corpus statements, `-format text` and `-format json` each took 7.4 and 8.1 s and at most 459 MB, the child analysis included (2.6 and 3.4 s, 349 and 370 MB before the child existed). Before the child analysis, with the passes bounded, every case of the stress set (wide plans, deep plans, companions of 16 MiB, a 20,000 node plan) ran under 10 s and 1.3 GB in `-format json`, where the unbounded passes had taken up to 211 s.
  - Browser: the browser is opened on a file (`open.html`, mode 0600, in a directory only the user can read, removed when the server stops) that redirects to the URL, so the token never appears in the launcher's arguments, and so not in the process list.
  - Connections: a connection idle for more than 120 s is closed, a request header must arrive within 5 s, the plan list is written entry by entry, and a response that cannot be encoded gives a 500 and not a truncated body.

### 11.4 Front end

- Svelte, Vite, TypeScript (my call: types across the API boundary are worth the build step already accepted). No CSS framework. No grid library in version 1 (my call: sorting, filtering, a column chooser and a tree grid over a few thousand rows are a few hundred lines of Svelte; revisit if virtual scrolling of very large plans needs more).
- Content Security Policy: `default-src 'self'; img-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`. `frame-ancestors` keeps another local page from framing this one, which `default-src` does not cover. Measured by the panel with Svelte 5 and Vite 8: the build runs under this policy (external module script and style sheet, `style:` directives, transitions), but two things raise violations: images inlined as `data:` URLs, which Vite does by default for small assets and which are blocked (`build.assetsInlineLimit` is set to 0, so icons are files), and static `style="..."` attributes in templates, which raised a violation report in every panel run (whether the style still applied differed between runs), so they are not used: dynamic styles go through `style:` directives or classes.
- Every string from a plan is untrusted and is inserted as text, never as markup. Forbidden in `web/src`, checked by a test that searches the source: `{@html}`, `bind:innerHTML`, `innerHTML`, `outerHTML`, `insertAdjacentHTML`. No plan-derived value is ever placed in a URL attribute (`href`, `src`, `xlink:href`, `action`): links inside the page are built from internal ids only, since a `javascript:` value in an `href` runs on click when the CSP is absent (measured).
- The built files are committed in `internal/server/dist` (Vite with `build.emptyOutDir: true`, since that folder is outside the Vite root and is otherwise not emptied, leaving stale chunks that `all:dist` would embed) and embedded with `//go:embed all:dist` (without `all:`, files whose name starts with `_` or `.` are silently left out, and bundlers emit such chunks). So `go install` and `go build` work without Node (my call).
- Drift between source and committed build: `package-lock.json` is committed and the Node version is pinned (`.nvmrc`, `engines`). A test runs `npm ci` and `vite build` in a temporary directory and compares the result with `internal/server/dist` byte for byte and file list against file list in both directions (measured reproducible across Node 20, 22 and 24 with the same lock file). It needs Node and the network, so it runs when `SPA_CHECK_DIST=1`, which CI sets on linux/amd64 only (the bundler's native binary differs per platform, and the committed build is made there); elsewhere it is skipped with a message saying so, and a skipped run is never reported as a pass.
- Light and dark themes following the system setting.

## 12. Text and JSON output

`-format text` prints, per statement, in this fixed order (this tool's own; extract.py's order differs): plan type, plan warnings, timing, top operators by self time (or by estimated own cost on an estimated plan, saying so), top segments, top operators by data volume, estimate errors, parallelism, parameters, memory grant, waits, analysis findings, missing indexes as hints, and the operator tree. `-format json` gives the same content as the API's statement response, minus layout. Strings from the plan are flattened to one line in text output, every control character removed, newline and tab included (extract.py's `clean`), so a crafted plan cannot forge section headers in what a model reads. The statement text is the one exception: it is printed line by line, each line prefixed by `| `.

## 13. Tests

Corpus, lab plans only:

- `~/Sources/Repos/query-plan/test_plans`: 56 plan files in subfolders (55 `.sqlplan` and one `index_delete.sqplan`), 21 with per-operator times, 6 with an actual batch mode operator. All but one were published by Justin Pealing in the public `html-query-plan` repository between 2011 and 2018, so they are public. `compute_scalar_pass_through.sqlplan` was added by Rudi on October 24, 2026 from a lab (confirmed by Rudi on December 4, 2026). They are copied into the repository (`testdata/plans/sqlserver`) with a provenance file listing each plan's origin, so the tests run on any machine. Tests discover the plans by walking that folder and compare the count with the provenance file, so a plan cannot drop out silently.
- New lab plans to capture on `sql2022` and `pg18` (skill `plans-d-execution`), so the corpus holds at least: an estimated plan; an actual row mode plan; an actual batch mode plan; a mixed plan with a row mode parent above batch mode children; a parallel plan with uneven threads; a nested loop with thousands of inner executions; a non-inlined scalar UDF; a procedure with several statements and an `IF`; a UTF-16 file and a UTF-8 file declaring UTF-16; a plan with parameters whose compiled and runtime values differ; a plan with a spill; a parallel plan with an aggregate or join above a Repartition Streams, at DOP 4 and DOP 16 (section 8.1.4); a serial plan with a row mode Nested Loops above a batch zone; a plan from `sys.dm_exec_query_plan_stats`; a trivial plan; a batch with an auto-parameterized statement, its companion `.sql` and its Query Store text; a table joined to itself without alias, and an indexed view read with `NOEXPAND`; a statement longer than 4,000 characters, with its companion `.sql` file; for PostgreSQL, a plan with loops above 1, a parallel plan, a plan with InitPlan, SubPlan and CTE Scan, a plan with temp buffers, a materialized CTE scanned twice, and a Memoize node. Also the shapes the second panel found decisive: a scan below a per-thread lazy spool at DOP 16 (`nl_spool_dop16`), an inner seek run once on each of 8 threads (`nl_one_per_thread`), a Compute Scalar without counters between two exchanges (`serial_above_overshoot2`), a serial zone above a Gather Streams (`agg_dop8`), and a statement whose operator counters exceed `QueryTimeStats` (`spilltotempdb.sqlplan`, already in the corpus). The lab plans of both review panels (December 4, 2026) are the starting point; they are copied into `testdata` before the scratch area that holds them is cleared.

Kinds of tests:

- Reference, in three layers. First, `extract.py` 1.6.1 on the plans where it is right, every plan without an operator above an exchange (serial plans, and parallel plans whose only exchange is the root Gather Streams): self elapsed and self CPU per node equal to the millisecond, exchange nodes excepted (their self CPU differs by design, section 8.1.2), and statements with inconsistent counters excepted. A script imports `extract.py` and calls `own_elapsed_ms` and `own_cpu_ms` per node (its digest prints only nodes with self elapsed above zero, so its command line cannot supply the numbers) and stores them in `testdata`, so the Go test does not need Python. Second, the invariants of section 8.1.2 on every corpus and lab plan that has `QueryTimeStats` and consistent counters; `spilltotempdb.sqlplan` is the test that the inconsistent case is detected and shown without a negative value. Third, hand-checked expected values for the parallel and mixed lab plans, each written in `testdata` with the per-thread counters that justify it, and compared with Performance Studio during step 0. A disagreement between these sources is investigated, not averaged.
- PostgreSQL: exclusive times checked against pev2 on the corpus, by hand once, then frozen as expected values.
- Parsing: encodings, multiple statements, every tab's content on chosen plans.
- Layout: no overlapping nodes on any corpus plan.
- Security: every API route refuses a missing token and a foreign `Host`; no response sets a cookie; every response carries the CSP, including `frame-ancestors 'none'`; a plan whose strings contain `<script>`, event handler attributes and a value starting with `javascript:` renders as text, and clicking it runs nothing (end-to-end test); the end-to-end test records `securitypolicyviolation` events and fails on any.
- Offline: the served page references no `http://` or `https://` URL for scripts, styles, images or fonts, and the end-to-end test checks that the operator icons load (natural width above zero), since a page whose icons are all blocked passes the first check.
- Front end: Vitest for grid sorting, filtering and formatting; one end-to-end test in a headless browser driven from Go, as sqltop's `e2e_test.go` does (a Deno script over the Chrome DevTools Protocol), covering: open a plan, select a node in the diagram, see it selected in Top Operations, sort, change columns. It needs Deno and Chrome; CI provides both and sets a variable that turns a missing tool into a failure, and elsewhere it is skipped with a message, never reported as a pass.

## 14. Version 1 deliverables

Delivered in two steps (Rudi's choice of December 4, 2026). Version 1.0 is SQL Server complete: screen, tabs, rules, text and JSON output, and the importable package. Version 1.1 adds PostgreSQL. The engine-neutral model of section 11.1 is designed for both from the start, so 1.1 adds a reader and rules, not a new model; the PostgreSQL sections of this document describe 1.1.

The binary for the five platforms with checksums, a README with screenshots, `docs/plan-explorer-features.md`, `docs/postgres-timing.md`, a CHANGELOG, and the license notices.

## 15. Step 0, Performance Studio

Not a gate. Before or alongside the first tasks, on lab plans only:

1. Install `planview` (needs the .NET 10 runtime) and run it on the corpus.
2. Compare its per-operator times with ours and with extract.py's on the row mode, batch mode, mixed, parallel and nested loop plans, the parallel ones above all (section 8.1.4). A disagreement is investigated, not averaged: one of them is wrong, possibly ours.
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
- extract.py logic: MIT (Erik Darling), cited in the Go code for the parts taken from it.
- Operator icons: Microsoft documentation, CC BY 4.0, via the `rudi-bruchez/query-plan` fork; overlays: Fat Cow Farm Fresh icons. Attribution in the About panel and in `NOTICE`.
- Svelte (MIT) and any front-end dependency: notices bundled and shown in the About panel.

## 18. Left to the builder

- The tree layout algorithm, as long as the layout tests pass and it is more compact than SSMS on the corpus.
- The exact visual design, within the layout of section 9.1.
- The thresholds of section 10, each stated with its reason.
- The PostgreSQL timing rules, written in `docs/postgres-timing.md` before the code.
- Virtual scrolling in grids, if a corpus plan shows it is needed.
