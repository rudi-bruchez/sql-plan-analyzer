# sql-plan-analyzer 1.0 Implementation Plan

> For agentic workers: REQUIRED SUB-SKILL: use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task by task. Steps use checkbox (`- [ ]`) syntax for tracking.

Goal: build version 1.0 of sql-plan-analyzer, a local SQL Server plan viewer (Go server on 127.0.0.1, Svelte page) with correct self times, synchronized grids, analysis rules, and text and JSON output.

Architecture: public Go packages `plan`, `plan/sqlserver` and `plan/analysis` read showplan XML into an engine-neutral model and compute everything (self time, executions, costs, segments, tab contents, findings). `internal/layout` places the diagram, `internal/server` serves a JSON API and the embedded Svelte build, `internal/textout` prints text and JSON. The page draws and synchronizes; it computes nothing that a Go test could check.

Tech stack: Go 1.27 toolchain with `go 1.26` in `go.mod`, standard library only; Svelte 5, Vite, TypeScript, Vitest; Deno and Chrome for the end-to-end test; Python 3 only for the script that freezes `extract.py` reference values.

Spec: `docs/SPEC.md` (commit 2d19505 and later). Each implementer reads the spec sections its task names. Version 1.1 (PostgreSQL: section 8.2 and the PostgreSQL parts of sections 9 and 10) gets its own plan after 1.0.

## Global Constraints

- Module path `github.com/rudi-bruchez/sql-plan-analyzer`, `go 1.26` directive (SQL Auditor's `go.mod` says `go 1.26`).
- Go standard library only. A Go dependency needs a reason in the commit that adds it; none is planned.
- `plan`, `plan/sqlserver` and `plan/analysis` import nothing outside the standard library and nothing under `internal/`.
- No CGO. Targets `linux_x64`, `linux_arm64`, `osx_x64`, `osx_arm64`, `win_x64`.
- Everything in English, US spelling: code, comments, commits, interface, documentation.
- Commit messages: a subject line, then prose saying why. No attribution trailer of any kind (no `Co-Authored-By`, no "Generated with").
- No client plan anywhere in the repository. Plans come only from `~/Sources/Repos/query-plan/test_plans` (public, see provenance) and the lab plans in `/home/rudi/Sources/Repos/sql-plan-analyzer-labplans-2026-12-04`.
- Server: `127.0.0.1` only, no option to change it. Token header `X-Spa-Token`, URL parameter `t`. No cookie, ever.
- CSP, exact string: `default-src 'self'; img-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`.
- Limits: 64 MiB per plan file; 128 MiB of plan files held in total.
- Truncation: a `StatementText` of 3,999 characters or more is "probably truncated by SQL Server".
- Estimate error threshold: factor 10, in both directions.
- No estimated cost is ever labeled or presented as a measurement; every measured value is labeled as one.
- Strings from a plan are text, never markup. Forbidden in `web/src`: `{@html}`, `bind:innerHTML`, `innerHTML`, `outerHTML`, `insertAdjacentHTML`; no plan value in `href`, `src`, `xlink:href`, `action`.
- A test that needs a tool (Deno, Chrome, Node, Python) skips with a message when the tool is missing, and fails instead when `SPA_E2E_REQUIRED=1` or `SPA_CHECK_DIST=1` says the run requires it. A skip is never reported as a pass.
- extract.py 1.6.1, the reference of section 13: `/home/rudi/.claude/plugins/cache/erikdarling/sqlserver-query-plans/1.6.1/skills/query-plan-analysis/scripts/extract.py`. Read only.
- A serial statement is one with no `Parallelism` operator. Statements are computed in full when a plan is loaded (the spec's "computed on first request" is replaced by eager computation, recorded in the spec).
- Front-end test fixtures are produced once, in Task 17, by `go run ./cmd/sql-plan-analyzer -format json` on named plans, and committed under `web/src/lib/fixtures/`; they are regenerated whenever the JSON shape changes.
- If a value this plan asserts (a count, a time, a node id) contradicts what the plan file contains, stop and report the measured value. Never change the code or the assertion to make them agree.

## Review Focus

Inputs the spec implies and no feature test exercises, most likely first. Each has its test in the task named.

1. A file that is not a valid plan (empty, truncated XML, an unrelated XML document, a PostgreSQL JSON before 1.1): its entry shows the error, the server keeps running, the other plans stay usable. Tests `TestReadRejectsNonPlans` (Task 3) and `TestRegistryKeepsBrokenEntry` (Task 13).
2. Statements with no operator tree (`SET`, `DECLARE`, `USE`, a `StmtCond` condition): listed in the statements tree, no diagram, no failure in any tab or in text output. Tests `TestStatementsWithoutRelOp` (Task 3) and `TestTextOutputAllCorpus` (Task 11).
3. A very large plan (thousands of operators): layout stays fast. Test `TestLayoutLargeSynthetic` (Task 12): 5,000 nodes in under one second.
4. The same file opened twice, a watched file deleted or rewritten: one entry per path, a deleted file marks its entry missing, a rewritten one marks it changed. Tests `TestRegistrySamePathOnce` (Task 13) and `TestWatchDeletedFile` (Task 15).
5. Non-ASCII text (object names and query text in Cyrillic, Chinese, accented Latin) in UTF-16 and UTF-8 files: identical in the model, the text output and the page. Tests `TestDecodeNonASCII` (Task 3) and the end-to-end plan of Task 23.

## File map

```
go.mod
cmd/sql-plan-analyzer/main.go          flags, -format mode, serve mode, browser opening
plan/model.go                          Plan, Statement, Node, ThreadCounters, Attribute, Finding, tab types
plan/sqlserver/decode.go               bytes to UTF-8 XML (encoding detection)
plan/sqlserver/parse.go                showplan XML to plan.Plan
plan/sqlserver/executions.go           section 8.1.3
plan/sqlserver/selftime.go             sections 8.1.1 and 8.1.2
plan/sqlserver/cost.go                 sections 8.1.5 and 8.3
plan/sqlserver/tabs.go                 Query Columns, Join Diagram, Expressions, Parameters, Table I/O, Missing indexes
plan/sqlserver/predicate.go            predicate formatting (9.5)
plan/sqlserver/companion.go            companion .sql matching (9.8)
plan/analysis/rules.go, thresholds.go  section 10
internal/testcorpus/corpus.go          corpus discovery for tests
internal/layout/layout.go              diagram coordinates
internal/textout/text.go, json.go      section 12, and Load
internal/server/registry.go            plans held, cap, engine detection
internal/server/watch.go               watched folders
internal/server/server.go              routes, headers, token, host check, SSE
internal/server/settings.go            settings.json
internal/server/browser.go             opening the browser (from sqltop)
internal/server/embed.go, dist/        committed Vite build, embedded
web/                                   Svelte source
scripts/extract-reference.py           freezes extract.py values into testdata
scripts/release.sh                     cross-compiles, checksums
testdata/plans/sqlserver/corpus/       copy of the public corpus
testdata/plans/sqlserver/lab/          lab plans of both review panels
testdata/plans/postgres/lab/           PostgreSQL lab plans, for 1.1
testdata/plans/PROVENANCE.tsv          one line per SQL Server plan file: path, source, date (PostgreSQL files are listed in testdata/plans/postgres/PROVENANCE.tsv)
testdata/expected/extract/             frozen extract.py values (layer 1)
testdata/expected/hand/                hand-checked values (layer 3), with justification
```

Plan files are named below by their path relative to `testdata/plans/sqlserver/` once Task 1 has copied them (for example `lab/panel1/row_par16.sqlplan`, `corpus/.../spilltotempdb.sqlplan`); a test finds a corpus file by name with `testcorpus.Find`, since the corpus has subfolders.

---

## Phase A: the Go core

At the end of phase A, `sql-plan-analyzer -format text plan.sqlplan` prints a correct analysis. Nothing in this phase uses the network or a browser.

### Task 0: Lab plans no file has yet (controller, before Task 1)

Spec: sections 9.6 (plan guide, Query Store hints, dispatcher, forced plan from a lab plan of each), 9.7 (`NOEXPAND`), 9.8 (Query Store text, batch with comments and separators), 10 (scalar UDF), 13 (lab plans to capture). No file of the corpus or the lab contains any of these (measured by the plan review panel).

- [ ] Step 1: on `sql2022`, in a database named `spa_lab_capture`, with the skill `plans-d-execution`, capture actual plans (and, for the forced and hinted cases, the plan from `sys.dm_exec_query_plan_stats` too) into `/home/rudi/Sources/Repos/sql-plan-analyzer-labplans-2026-12-04/capture/`: `scalar_udf.sqlplan` (a non-inlined scalar UDF called per row, `UdfElapsedTime` above 0); `forced_qs.sqlplan` (a plan forced by Query Store); `use_plan.sqlplan` (`OPTION (USE PLAN ...)`); `plan_guide.sqlplan`; `qs_hint.sqlplan` (a Query Store hint); `psp_dispatcher.sqlplan` (parameter sensitive plan, compatibility level 160); `noexpand.sqlplan` (an indexed view read with `NOEXPAND`); `batch_comments.sqlplan` with `batch_comments.sql` (three statements with comments between them and an auto-parameterized one), and `batch_comments_qs.txt` holding the `query_sql_text` of each from Query Store.
- [ ] Step 2: record in `capture/README.md`, per file, the element and attribute names found (plan guide, hints, dispatcher, `UsePlan`, `NoExpandHint`), which Tasks 3, 8, 9, 10 and 21 then use. Drop the database, stop nothing that was running before.

### Task 1: Module, corpus and provenance

Files:
- Create: `go.mod`, `.gitignore`, `internal/testcorpus/corpus.go`, `internal/testcorpus/corpus_test.go`, `testdata/plans/PROVENANCE.tsv`, `testdata/plans/sqlserver/corpus/**`, `testdata/plans/sqlserver/lab/**`, `testdata/plans/postgres/lab/**`

Interfaces:
- Produces: `testcorpus.Files(t testing.TB) []string` (absolute paths of every plan file under `testdata/plans/sqlserver`, sorted; fails the test when the set differs from `PROVENANCE.tsv`); `testcorpus.Path(t testing.TB, rel string) string` (one file, `rel` relative to `testdata/plans/sqlserver`; fails when missing); `testcorpus.Find(t testing.TB, base string) string` (the one file with that base name; fails when zero or several).

- [ ] Step 1: copy `~/Sources/Repos/query-plan/test_plans` with its subfolders (56 files) into `testdata/plans/sqlserver/corpus/`; the `.sqlplan` files of `/home/rudi/Sources/Repos/sql-plan-analyzer-labplans-2026-12-04/panel1/fable` and `txt_est.xml` into `lab/panel1/`, and the `.sqlplan` files of `panel2/fable` into `lab/panel2/`, and every file of `capture/` (Task 0) into `lab/capture/` (the other `.xml` files of `panel1/fable` hold several documents each and are not plans; `txt_cache_qs.txt` goes to `lab/panel1/` as a text fixture); the `.json` files of `panel1/fable` into `testdata/plans/postgres/lab/`. Before copying a lab plan, list the database names it contains (`Database=` attribute values, brackets removed: `[spa_review_fable]` becomes `spa_review_fable`) and stop and report any name that does not start with `spa_` and is not `tempdb`.
- [ ] Step 2: write `PROVENANCE.tsv`, tab-separated columns path, source, date: corpus files "html-query-plan (Justin Pealing), public", except `compute_scalar_pass_through.sqlplan` "Rudi lab", 2026-10-24; lab files "review panel lab, sql2022 CU26 or pg18", 2026-12-04.
- [ ] Step 3: write `TestCorpusMatchesProvenance` (the files on disk and the `.tsv` lines are the same set) and `TestCorpusHasExpectedShapes` (the corpus folder has 56 files, one named `index_delete.sqplan`).
- [ ] Step 4: run `go test ./internal/testcorpus -run '^TestCorpus' -v`. Expected: exactly 2 tests, both PASS. Delete one line of `PROVENANCE.tsv`, rerun, see `TestCorpusMatchesProvenance` fail (that failure is the success of this step), restore.
- [ ] Step 5: commit.

### Task 2: The engine-neutral model

Spec: section 11.1 (the common fields of `Node` and the ordered attribute list).

Files:
- Create: `plan/model.go`, `plan/model_test.go`

Interfaces:
- Produces, in package `plan` (JSON field names in lower camel case, with an explicit `json` tag on every field and acronyms written as words: `selfCpuMs`, `unattributedCpuMs`, `cpuShare`, `ioShare`, `queryHash`, `dop`; they are the API and the `-format json` output):
  - `type Engine string` (`"sqlserver"`, `"postgres"`); `type PlanType string` (`"estimated"`, `"actual"` for actual with operator times, `"actualNoTimes"`).
  - `type Plan struct { Engine Engine; Source string; Statements []*Statement }`.
  - `type Statement struct`: `Index int` (position in the file, from 0); `ID int` (`StatementId`); `ParentIndex int` (-1 at top level, the enclosing `StmtCond` otherwise); `Kind string` (`StmtSimple`, `StmtCond`, `StmtCursor`, or `CursorOperation` for each `Operation` of a cursor plan, which becomes its own statement whose `ParentIndex` is the cursor statement); `Text string`; `TextTruncated bool`; `TextSource string` (`"plan"` or `"companion"`); `Type PlanType`; `ElapsedMs, CPUMs, UdfElapsedMs, UdfCPUMs *float64` (nil means not available); `DOP int`; `EstimatedCost float64` (`StatementSubTreeCost`); `QueryHash, QueryPlanHash, StatementSqlHandle, ParentObjectID, DatabaseContextSettingsID string` (empty when absent); `ParameterizationType string` (`StatementParameterizationType` verbatim, empty when absent); `ParameterizedText string`; `AutoParameterized bool` (type `"2"`, or type absent and `ParameterizedText` present: measured in Task 0, an estimated plan carries no type); `Nodes []*Node` (pre-order, empty without an operator tree); `UnattributedCPUMs *float64`; `CountersInconsistent, ArithmeticWarning bool`; `ShareBasis string` (`"cpuTime"`, `"sumSelfCpu"` or empty); `Attributes []Attribute` (every statement-level value, grouped as the Overview of 9.6); `Waits []Wait`; `Memory *MemoryGrant`; `StatsUsage []StatsUsage`; `Parameters []Parameter`; `MissingIndexes []MissingIndex`; `Warnings []Warning`; `Findings []Finding`; `Tabs Tabs`. Methods `Root() *Node` (nil when no nodes) and `Node(id int) *Node`.
  - `type Node struct`: `ID, ParentID int` (-1 for the root); `ChildIDs []int` (json `children`); `Children []*Node` and `Parent *Node` (json `-`); `PhysicalOp, LogicalOp, Object, Index, Alias string`; `EstimatedMode, ActualMode string`; `Parallel, Exchange bool`; `EstRows, EstExecutions, EstTotalRows float64`; `ActualTotalRows, Executions, ActualRowsPerExecution *float64`; `NotExecuted bool`; `ErrorFactor *float64` (actual over estimated); `SelfElapsedMs, SelfCPUMs, ExchangeRawElapsedMs, UnexplainedExchangeWaitMs *float64`; `EstRebinds, EstRewinds, AvgRowSize, TableCardinality float64`; `EstRowsWithoutRowGoal *float64`; `Lookup bool`; `Predicates []Predicate`; `SubtreeCost float64`; `OwnCost *float64` (nil means unknown); `CPUShare, IOShare, CombinedShare *float64`; `SegmentCPUMs, SegmentElapsedMs, SegmentRows, SegmentDataBytes, DataBytes *float64`; `LogicalReads, PhysicalReads, ReadAheadReads, LobLogicalReads, RowsRead, SegmentReads, SegmentSkips *float64`; `Threads []ThreadCounters`; `Warnings []Warning`; `Attributes []Attribute`.
  - `type ThreadCounters struct { Thread int; Rows, Executions float64; ElapsedMs, CPUMs, LogicalReads, PhysicalReads, ReadAheadReads, LobLogicalReads, RowsRead, SegmentReads, SegmentSkips *float64; Mode string }`.
  - `Predicate{Kind, Raw, Formatted string}` (`Kind`: `seek`, `residual`, `probeResidual`, `hashKeysBuild`, `hashKeysProbe`, `outerReferences`; `Formatted` filled by Task 8).
  - `Attribute{Name, Value, Unit, Group string}`: `Name` is the showplan attribute name verbatim, or `Element.Attribute` for a nested element (`MemoryFractions.Input`); `Group` is one of the groups of 9.5 (`Predicates`, `Rows and executions`, `Time and CPU`, `I/O`, `Memory`, `Output list and defined values`, `Parallelism`, `Estimated costs`, `Other`) for a node, and of 9.6 (`Execution`, `Memory`, `Compilation`, `Statistics`, `Parameters`) for a statement; `Warning{Kind, Message string; NodeID int}`; `type Severity string` (`info`, `warning`, `critical`); `Finding{RuleID string; Severity Severity; NodeID int; Message, Explanation string}` (NodeID -1 for the statement).
  - `Wait{Type string; TimeMs, Count float64}`; `MemoryGrant` with one `*float64` field per `MemoryGrantInfo` attribute listed in 9.6 (KB); `StatsUsage{Table, Name, LastUpdate string; ModificationCount, SamplingPercent *float64}`; `Parameter{Name, Type, Compiled, Runtime string}`; `MissingIndex{Impact float64; Table string; Equality, Inequality, Include []string}`.
  - `Tabs{QueryColumns []QueryColumn; Joins []JoinEdge; Expressions []Expression; TableIO []TableIO}` with `QueryColumn{Column, Table, Alias string; NodeID int; Index string; FromLookup bool; EstRows float64}`; `JoinEdge{LeftInstance, RightInstance, LeftColumn, RightColumn, JoinKind string; NodeID int}` (an instance is the alias, or `table#nodeId` without alias); `Expression{Name string; NodeID int; Text string; References, ReferencedBy []string}`; `TableIO{Object string; LogicalReads, PhysicalReads, ReadAheadReads, LobLogicalReads, SegmentReads, SegmentSkips float64}`. Task 8 fills them.
  - `Plan` also has `CompanionText string` (the whole companion file when one was applied, else empty).
  - Slices marshal as `[]`, never `null` (initialize them).

- [ ] Step 1: write `TestEmptySlicesAreArrays` (a statement with no findings marshals `"findings":[]`, and a node with `SelfCPUMs` set marshals the key `"selfCpuMs"`, a statement the key `"unattributedCpuMs"`), `TestNodeJSONHasNoCycle` (a three-node statement with `Parent` and `Children` set marshals without error; the output has `"children":[1,2]` and no `"Parent"`) and `TestNilMeansNotAvailable` (a nil `SelfElapsedMs` marshals to `"selfElapsedMs":null`, never `0`).
- [ ] Step 2: run `go test ./plan -run '^Test(EmptySlices|NodeJSON|NilMeans)' -v`; expected FAIL (undefined).
- [ ] Step 3: write the types. No behavior beyond `Root` and `Node`.
- [ ] Step 4: rerun; expected exactly 3 tests PASS.
- [ ] Step 5: commit.

### Task 3: Reading showplan XML

Spec: sections 6 (encodings, 64 MiB), 8.1.6, 9.3, 9.6 (what the Overview needs), 9.8 (truncation, identifiers).

Files:
- Create: `plan/sqlserver/decode.go`, `plan/sqlserver/parse.go`, `plan/sqlserver/decode_test.go`, `plan/sqlserver/parse_test.go`

Interfaces:
- Consumes: Task 2 types; `testcorpus`.
- Produces: `const MaxPlanBytes = 64 << 20`; `func Decode(raw []byte) ([]byte, error)` (UTF-8 XML without its prolog); `func Read(r io.Reader, source string) (*plan.Plan, error)` (reads at most `MaxPlanBytes+1` bytes and refuses above, with an error giving the size and "64 MiB"); `var ErrNotShowplan` (wrapped when the root element is not `ShowPlanXML`).

Decisions:
- Encoding detection follows `extract.py` `load_plan` (byte order marks for UTF-16 LE and BE and UTF-8; a zero second byte means UTF-16 LE without mark; a zero first byte, UTF-16 BE) and ignores the declared encoding.
- `encoding/xml` with structs for the elements read. Every attribute of a `RelOp`, of its operator element and of `RunTimeCountersPerThread` that no struct field maps is kept as an `Attribute` in group `Other`, so nothing is lost (9.5).
- Plan type per statement: `estimated` without any `RunTimeInformation`; `actual` when some `RunTimeCountersPerThread` has `ActualElapsedms`; `actualNoTimes` otherwise.
- `TextTruncated` when the `StatementText` has 3,999 runes or more. Execution mode: `ActualExecutionMode`, else `EstimatedExecutionMode`. `Exchange` is `PhysicalOp == "Parallelism"`.
- A `StmtCursor` becomes a statement with no nodes, and each `CursorPlan/Operation` a `CursorOperation` statement under it with its own nodes (node ids repeat between operations).
- The identifiers of 9.8 and `EstimatedCost` are read into their `Statement` fields; the typed `Node` fields of Task 2 (`EstRebinds`, `AvgRowSize`, `TableCardinality`, `EstRowsWithoutRowGoal`, `Lookup`, `Predicates` with `Raw` only) are filled here.
- Later tasks' computations are wired in by those tasks, not here.

- [ ] Step 1: write the tests.
  - `TestDecodeEncodings`: the bytes of `batch mode.sqlplan` re-encoded in the test as UTF-16 LE with mark, UTF-16 LE without mark, UTF-16 BE with mark, UTF-8 with mark, and UTF-8 with the prolog changed to `encoding="utf-16"` all `Decode` to the same bytes as `Decode` of the original file.
  - `TestDecodeNonASCII`: a minimal showplan built in the test, object `[dbo].[Заказы_订单_été]`, encoded UTF-16 LE and UTF-8, reads to the same `Object`.
  - `TestReadRejectsNonPlans`: empty input, the first 1,000 bytes of a corpus plan, `<html/>` and `[{"Plan":{}}]` each return an error; the last two wrap `ErrNotShowplan`; no panic.
  - `TestReadRefusesHugeFile`: a reader of `MaxPlanBytes+1` bytes gives an error containing "64 MiB".
  - `TestReadWholeCorpus`: every file of `testcorpus.Files` reads; node ids are unique per statement; each non-root `ParentID` is a node of the same statement.
  - `TestPlanTypes`: 21 of the 56 corpus files have at least one `actual` statement.
  - `TestStatementsWithoutRelOp`: a corpus or lab plan with a statement that has no operator tree (find one; if none exists, build the minimal showplan in the test) reads with `len(Nodes) == 0` and `Root() == nil` for it.
  - `TestQueryTimeStatsAbsent`: over the corpus, actual statements (`actual` or `actualNoTimes`) with nil `ElapsedMs` number 26.
  - `TestCursorOperations`: corpus `Keyset Cursor.sqlplan` gives a `StmtCursor` statement with two `CursorOperation` children (`PopulateQuery`, `FetchQuery`), each with nodes, and `TestReadWholeCorpus` still holds.
  - `TestIdentifiers`: a statement of `lab/panel1/row_par16.sqlplan` has non-empty `QueryHash` and `StatementSqlHandle`; `lab/panel2/match_1.sqlplan` has `ParameterizationType == "2"` and `AutoParameterized`; `lab/panel2/match_2.sqlplan` has `"0"` and not; statement 1 of `lab/capture/batch_comments.sqlplan` (estimated) has an empty type, a `ParameterizedText`, and `AutoParameterized`.
  - `TestTruncationFlag`: `lab/panel1/long_statement.sqlplan` (a 3,999-character `StatementText`, captured on CU26) is truncated; every statement of `lab/panel1/txt_est.xml` is not.
  - `TestThreadCounters`: `lab/panel1/row_par16.sqlplan` node 11 has 17 thread entries, thread 14 with `Rows == 1440000`.
- [ ] Step 2: run `go test ./plan/sqlserver -run '^Test(Decode|Read|PlanTypes|StatementsWithout|QueryTimeStats|Cursor|Identifiers|Truncation|ThreadCounters)' -v`; expected FAIL (undefined).
- [ ] Step 3: implement `Decode` and `Read`.
- [ ] Step 4: rerun; expected exactly 12 tests PASS.
- [ ] Step 5: commit.

### Task 4: Executions and estimates

Spec: section 8.1.3.

Files:
- Create: `plan/sqlserver/executions.go`, `plan/sqlserver/executions_test.go`
- Modify: `plan/sqlserver/parse.go` (call `computeRows` at the end of `Read`)

Interfaces:
- Produces: `func computeRows(st *plan.Statement)` (fills `EstExecutions`, `EstTotalRows`, `Executions`, `ActualTotalRows`, `ActualRowsPerExecution`, `NotExecuted`, `ErrorFactor`); `func threadLocal(n *plan.Node) bool` (true when `n` is on the inner side of a Nested Loops, or the third input of an Adaptive Join, with no exchange between `n` and that join, and `n` is not itself an exchange).

Decisions: read `extract.py` `rebinds_child`, `Node.__init__` (`thread_local`) and `logical_executions` first, and cite them in the Go comments. Serial plan: `ActualExecutions` of thread 0. Parallel branch: sum over threads when `threadLocal`, maximum otherwise. `ErrorFactor` compares rows per execution: actual total rows / logical executions against `EstRows` (8.1.3 as corrected after the plan review: per-execution, with logical executions decided by position; comparing totals reports 16x on `nl_spool_dop16` node 5, whose one estimated execution is replicated per thread by the lazy spool). Nil when either value is zero or unknown. The execution count error (logical executions against `EstExecutions`) is kept apart and shown next to it, not folded into the factor.

- [ ] Step 1: write the tests.
  - `TestEstimatedExecutions`: `lab/panel2/nl_one_per_thread.sqlplan` node 6 (`EstimateRebinds=7`) has `EstExecutions == 8`.
  - `TestExecutionsByPosition`, table of `Executions`: `lab/panel2/nl_spool_dop16.sqlplan` node 5 = 16; `nl_one_per_thread` node 6 = 8; `nl_two_rows` node 6 = 2; `nl_par_inner` node 5 = 3; corpus `batch_hash_table_build.sqlplan` node 8 = 1.
  - `TestKnownMissSharedScanUnderSerialLoop`: `lab/panel2/nl_scalar_then_par.sqlplan` node 14 gives 4 (the true value is 1). Its comment says it pins the known miss of 8.1.3 and is to be changed when a rule fixes it.
  - `TestNoFalseErrorOnExactEstimate`: `nl_spool_dop16` node 5 has `ErrorFactor` within 1 ± 0.01.
  - `TestNotExecuted`: a node whose threads all report 0 executions has `NotExecuted` and a nil `ActualRowsPerExecution` (find one in the corpus; else build it).
- [ ] Step 2: run `go test ./plan/sqlserver -run '^Test(EstimatedExecutions|ExecutionsByPosition|KnownMiss|NoFalseError|NotExecuted)' -v`; expected FAIL.
- [ ] Step 3: implement.
- [ ] Step 4: rerun; expected exactly 5 tests PASS. Then make `threadLocal` always return false, rerun, see `TestExecutionsByPosition` fail on at least three rows (the success of this step), restore.
- [ ] Step 5: commit.

### Task 5: Self elapsed and self CPU

Spec: sections 8.1.1 and 8.1.2, every bullet. A wrong but plausible number would come from this task (anti-goal 1).

Files:
- Create: `plan/sqlserver/selftime.go`, `plan/sqlserver/selftime_test.go`, `testdata/expected/hand/README.md`, `testdata/expected/hand/*.json`
- Modify: `plan/sqlserver/parse.go` (call `computeSelfTimes` after `computeRows`)

Interfaces:
- Produces: `func computeSelfTimes(st *plan.Statement)`, filling per node `SelfElapsedMs`, `SelfCPUMs`, `ExchangeRawElapsedMs`, `UnexplainedExchangeWaitMs`, and per statement `UnattributedCPUMs`, `CountersInconsistent`, `ArithmeticWarning`; on `actual` statements only (all nil elsewhere). `func contribution(child *plan.Node, parentOwn map[int]float64, key counterKey) map[int]float64`, `counterKey` being `elapsed` or `cpu`.

Decisions (8.1.2, in this order):
- Per-thread values. A child without counters (a pass-through Compute Scalar) is looked through: its nearest descendants with counters contribute in its place, each capped at the value of the operator doing the subtraction, not at the empty values of the pass-through node (on `serial_above_overshoot2`, node 8 under node 7 contributes 1,256 to node 6; capping at node 7 gives a wait of 10,086, which `TestExchangeWait` rejects). A child's contribution on thread t: row mode child, its own value; batch child, the sum of its contiguous batch zone (stopping at exchanges and row mode operators, whose contribution is added); pass-through child (no counters), the merged contributions of its children; exchange child, its own consumer value on t, capped at the parent's own value on t.
- Row mode self = own minus children's contributions, floored at 0. Batch self = own. Exchange: nil self elapsed, `ExchangeRawElapsedMs` = maximum over threads, self CPU = sum over threads.
- Aggregation: self elapsed = maximum over threads other than 0, or thread 0 when it is the only thread with counters; self CPU = sum over all threads.
- Exchange wait, pinned in 8.1.2: maximum over threads of the exchange's consumer elapsed minus the maximum over threads of its child's contribution; stored when positive.
- Inconsistent counters: a node's CPU summed over threads exceeds `CPUMs` by more than 1 ms per operator of the statement, or, in a serial plan, a node's elapsed exceeds `ElapsedMs` by as much. Then `CountersInconsistent` is true and `UnattributedCPUMs` stays nil. Otherwise `UnattributedCPUMs` = `CPUMs` minus the sum of self CPU, and `ArithmeticWarning` is true when it is below minus 1 ms per operator.

- [ ] Step 1: write `testdata/expected/hand/`, one JSON per plan: `{"plan": "<rel path>", "statementId": N, "nodes": {"<id>": {"selfElapsedMs": x, "selfCpuMs": y, "why": "the per-thread counters that give it"}}}`, recomputing each value by hand from the counters: `lab/panel1/row_par16.sqlplan` node 10, elapsed 199 and CPU 318; `lab/panel1/row_par.sqlplan` node 10, elapsed 237; corpus `batch mode.sqlplan` node 0, CPU 977 and elapsed null; `lab/panel1/mixed_cpu2.sqlplan`, every node. `README.md` says how a value is justified. If your hand computation contradicts one of these figures, stop and report it with the counters.
- [ ] Step 2: write the tests.
  - `TestHandCheckedValues`: every value of every file of `testdata/expected/hand` matches within 0.5 ms (null matches nil).
  - `TestExchangeWait`: `lab/panel2/serial_above_overshoot2.sqlplan` node 6 has `UnexplainedExchangeWaitMs` 8,830 ± 1 and nil `SelfElapsedMs`.
  - `TestGatherCappedAtParent`: in the same plan, node 3 (Stream Aggregate above Gather Streams node 4) has `SelfCPUMs` 15 ± 1, and no node's `SelfElapsedMs` exceeds the statement's `ElapsedMs`.
  - `TestInconsistentCounters`: corpus `spilltotempdb.sqlplan` has `CountersInconsistent` and nil `UnattributedCPUMs`.
  - `TestUnattributedCPU`, table: corpus `inequality_index.sqlplan` 20 ± 2; `lab/panel1/batch_over_row_par.sqlplan` 7 ± 2; `lab/panel1/mixed_cpu2.sqlplan` 1 ± 1; `lab/panel1/row_par16.sqlplan` 667 ± 2.
  - `TestCPUInvariant`: on every corpus and lab statement with `ElapsedMs` set and consistent counters, `ArithmeticWarning` is false, and in serial plans the sum of self elapsed is at most `ElapsedMs` plus 1 ms per operator. Failures name plan and statement.
  - `TestNotActualHasNoSelfTime`: on `estimated` and `actualNoTimes` statements every self value is nil.
  - `TestRuleIsolation`, three minimal showplans built in the test, because no plan file distinguishes these rules (measured by the plan review: removing each changes no value on any file): (a) a row mode Hash Match on threads 1 and 2 with two children, an exchange whose consumer elapsed on thread 1 exceeds the Hash Match's, and a scan; the cap gives the Hash Match the self value written by hand in the test; (b) a parallel-zone leaf whose thread 0 has elapsed 500 and threads 1 and 2 have 100 and 120: self elapsed 120; (c) a batch Hash Match above a Repartition Streams above a batch scan: the exchange's consumer value is added to the zone sum on each thread, the scan's is not. Each expected value is written by hand with the counters it comes from.
- [ ] Step 3: run `go test ./plan/sqlserver -run '^Test(HandChecked|ExchangeWait|GatherCapped|InconsistentCounters|UnattributedCPU|CPUInvariant|NotActualHasNoSelfTime|RuleIsolation)' -v`; expected FAIL.
- [ ] Step 4: implement.
- [ ] Step 5: rerun; expected exactly 8 tests PASS. Remove the cap, rerun, see `TestRuleIsolation` fail on (a); restore. Then make an exchange child contribute the branch below it (the `extract.py` 1.6.1 behavior of issue #89), rerun, see `TestHandCheckedValues` fail on `row_par16` node 10 with 549 (the success of this step), restore.
- [ ] Step 6: commit.

### Task 6: Reference layer 1 against extract.py

Spec: section 13, first layer.

Files:
- Create: `scripts/extract-reference.py`, `testdata/expected/extract/*.json`, `plan/sqlserver/reference_test.go`

Interfaces:
- Produces: one JSON per eligible plan: `{"plan": "<rel path>", "extractVersion": "1.6.1", "statements": {"<StatementId>": {"<NodeId>": {"selfElapsedMs": x, "selfCpuMs": y}}}}`.

Decisions:
- The script loads `extract.py` by path (`importlib.util.spec_from_file_location`), parses with `load_plan`, builds `Node` from each `StmtSimple`'s `QueryPlan/RelOp`, and calls `own_elapsed_ms` and `own_cpu_ms` on every node. Run with `python3 -I`.
- Eligible statement: actual, and no exchange has an ancestor with runtime counters. The script writes only eligible statements and prints how many plans and statements it wrote.
- The Go test skips nodes without runtime counters (`extract.py` writes 0 for them, the model nil), exchange nodes, and statements with `CountersInconsistent` (8.1.2 differs from `extract.py` there by design) and logs how many nodes it compared.

- [ ] Step 1: write and run the script over `testdata/plans/sqlserver`; commit its output.
- [ ] Step 2: write `TestExtractReference`: every compared node matches within 0.5 ms; the test fails if it compared fewer than 100 nodes.
- [ ] Step 3: run `go test ./plan/sqlserver -run '^TestExtractReference$' -v`; expected exactly 1 test PASS with the node count logged. A mismatch is investigated against the per-thread counters and reported, never silenced by widening the tolerance or the exclusions.
- [ ] Step 4: commit.

### Task 7: Costs, segments, shares and data size

Spec: sections 8.1.5 and 8.3.

Files:
- Create: `plan/sqlserver/cost.go`, `plan/sqlserver/cost_test.go`
- Modify: `plan/sqlserver/parse.go` (call `computeCosts` last)

Interfaces:
- Produces: `func computeCosts(st *plan.Statement)`, filling `OwnCost`, `SegmentCPUMs`, `SegmentElapsedMs` (serial plans only), `SegmentRows`, `SegmentDataBytes`, `DataBytes`, `CPUShare`, `IOShare`, `CombinedShare` and `Statement.ShareBasis`.

Decisions:
- Own cost and the cap: read `extract.py` `mark_capped_costs`, `capped_child`, `self_cost_unknown` and `own_cost`; a capped node and its parent get a nil `OwnCost`.
- `DataBytes` = rows x `AvgRowSize`, actual total rows when known, else estimated total rows.
- CPU share over `CPUMs` (`ShareBasis = "cpuTime"`) when the statement has `CPUMs` and consistent counters, else over the sum of self CPU (`"sumSelfCpu"`); I/O share over the sum of logical reads; a zero denominator gives nil; combined = mean of the non-nil shares.

- [ ] Step 1: write the tests.
  - `TestCappedCostUnknown`: a statement where a node's subtree cost equals the statement cost and exceeds its parent's (find one; else build it from 8.1.5) gives nil `OwnCost` on that node and on its parent.
  - `TestSharesAddUp`: on `lab/panel1/row_par16.sqlplan` the CPU shares plus `UnattributedCPUMs / CPUMs` sum to 1 ± 0.001, and node 10's `CPUShare` is 318/2084 ± 0.002.
  - `TestShareBasisFallback`: `spilltotempdb.sqlplan` has `ShareBasis == "sumSelfCpu"`.
  - `TestZeroDenominator`: corpus `clustered_index_merge.sqlplan` has nil `CPUShare` everywhere; `lab/panel2/batch_par_agg.sqlplan` has nil `IOShare` everywhere and `CombinedShare` equal to `CPUShare`.
  - `TestSegmentElapsedSerialOnly`: every node of `row_par16` has nil `SegmentElapsedMs`; on `mixed_cpu2` the root's is at most `ElapsedMs`.
  - `TestSegmentCPUAdditive`: on every actual corpus statement, a node's `SegmentCPUMs` is its `SelfCPUMs` plus its children's `SegmentCPUMs` (nil counts as 0).
- [ ] Step 2: run `go test ./plan/sqlserver -run '^Test(CappedCost|SharesAddUp|ShareBasis|ZeroDenominator|SegmentElapsed|SegmentCPU)' -v`; expected FAIL.
- [ ] Step 3: implement.
- [ ] Step 4: rerun; expected exactly 6 tests PASS.
- [ ] Step 5: commit.

### Task 8: Tab contents and predicate formatting

Spec: sections 9.5 (predicate formatting), 9.6 (statement data), 9.7 (Query Columns, Join Diagram, Parameters, Expressions, Table I/O, Missing indexes).

Files:
- Create: `plan/sqlserver/tabs.go`, `plan/sqlserver/predicate.go`, `plan/sqlserver/tabs_test.go`, `plan/sqlserver/predicate_test.go`
- Modify: `plan/model.go`, `plan/sqlserver/parse.go`

Interfaces:
- Produces in `plan`: `QueryColumn{Column, Table, Alias string; NodeID int; Index string; FromLookup bool; EstRows float64}`; `JoinEdge{LeftInstance, RightInstance, LeftColumn, RightColumn, JoinKind string; NodeID int}` (an instance is the alias, or `table#nodeId` without alias); `Expression{Name string; NodeID int; Text string; References, ReferencedBy []string}`; `TableIO{Object string; LogicalReads, PhysicalReads, ReadAheadReads, LobLogicalReads, SegmentReads, SegmentSkips float64}`.
- Produces in `sqlserver`: `func FormatPredicate(raw string, aliases map[string]string) string`, called by `Read` on every `Node.Predicates` entry to fill `Formatted` (`Raw` stays for the "raw text one click away" of 9.5).

- [ ] Step 1: write the tests.
  - `TestFormatPredicate`: `[db].[dbo].[Orders].[CustomerID] as [o].[CustomerID]=[@p1] AND [o].[Status]=(1)` with alias `o` gives two lines, `o.CustomerID=@p1` and `  AND o.Status=(1)`; `CONVERT_IMPLICIT(int,[x],0)` keeps `CONVERT_IMPLICIT` as is.
  - `TestJoinDiagramSelfJoin`: a plan joining a table to itself (find one; else build it) gives two distinct instances.
  - `TestJoinDiagramExpressionKey`: a key `ExprNNNN` that a defined value maps to a column shows the column (find one; else build it).
  - `TestJoinDiagramNoExpand`: `lab/capture/noexpand.sqlplan` shows the indexed view as one instance, not its base tables.
  - `TestParametersCompiledRuntime`: a corpus plan with a `ParameterList` gives both values; an estimated plan has empty `Runtime`.
  - `TestTableIOAggregates`: on an actual plan with operator times, per-object logical reads equal the sum of the nodes' logical reads on that object.
  - `TestMissingIndexNoDDL`: a corpus plan with `MissingIndexes` gives columns by usage, and no string contains `CREATE`.
- [ ] Step 2: run `go test ./plan/sqlserver -run '^Test(FormatPredicate|JoinDiagram|Parameters|TableIO|MissingIndex)' -v`; expected FAIL.
- [ ] Step 3: implement.
- [ ] Step 4: rerun; expected exactly 7 tests PASS.
- [ ] Step 5: commit.

### Task 9: Companion .sql matching

Spec: section 9.8.

Files:
- Create: `plan/sqlserver/companion.go`, `plan/sqlserver/companion_test.go`

Interfaces:
- Produces: `func ApplyCompanion(p *plan.Plan, sqlText string) []CompanionResult`; `type CompanionResult struct { StatementIndex int; Status string }` (`"matched"`, `"not found"`, `"auto-parameterized"`); a matched statement gets `Text` replaced by the companion's statement and `TextSource = "companion"`, and `p.CompanionText` is set to the whole file. A statement is auto-parameterized when `AutoParameterized` is true. `func normalizeSQL(s string) string`.

Decisions: the normalization of 9.8, applied outside string literals (`'...'` with `''` escapes, `N'...'`) and quoted identifiers only; a comment left open by truncation is removed to the end. A match ends at the end of the statement in the companion: the next `;`, a `GO` line, or the start of the next matched statement.

- [ ] Step 1: write the tests.
  - `TestNormalizeKeepsLiterals`: `where name = 'a -- b' and id = 7` keeps the literal and contains `id=7`.
  - `TestNormalizeOpenComment`: `select 1 /* unfinished` normalizes to `select1`.
  - `TestCompanionTruncated`: `lab/panel1/long_statement.sqlplan` with a companion built in the test (its `StatementText` followed by `, 99999)` and a newline) gets `TextSource == "companion"` and the companion's length.
  - `TestCompanionRepeatedInOrder`: five identical statements match five occurrences in order.
  - `TestCompanionSkipsAutoParameterized`: a statement `SELECT [x] FROM [dbo].[t] WHERE [x]=@1` with `StatementParameterizationType` set is `"auto-parameterized"` and keeps its text.
  - `TestCompanionQueryStoreForm`: a companion made of the `batch_comments_qs.txt` texts of Task 0 (leading parameter list included) matches the non-parameterized statements of `lab/capture/batch_comments.sqlplan`.
  - `TestCompanionNotFoundContinues`: statement 2 absent from the companion is `"not found"` and statement 3 still matches.
- [ ] Step 2: run `go test ./plan/sqlserver -run '^Test(Normalize|Companion)' -v`; expected FAIL.
- [ ] Step 3: implement.
- [ ] Step 4: rerun; expected exactly 7 tests PASS.
- [ ] Step 5: commit.

### Task 10: Analysis rules

Spec: section 10, SQL Server set. Thresholds are left to the builder (section 18), each with its reason.

Files:
- Create: `plan/analysis/rules.go`, `plan/analysis/thresholds.go`, `plan/analysis/rules_test.go`

Interfaces:
- Consumes: a computed `*plan.Statement`.
- Produces: `func Run(st *plan.Statement) []plan.Finding` (by severity, then node id). Rule ids, one per bullet of section 10: `plan-warning`, `estimate-error`, `fixed-guess`, `lookup-many`, `residual-scan`, `late-filter`, `nl-inner-many`, `eager-index-spool`, `parallel-skew`, `memory-grant`, `scalar-udf`, `param-mismatch`, `row-goal`, `serial-plan`. `sqlserver.Read` does not call `Run`; `textout.Load` (Task 11) does.

Decisions: every threshold is a named constant in `thresholds.go` with a comment giving its reason; estimate error is 10 (spec); `CEGuessBands` copies `extract.py` `CE_GUESS_BANDS` (0.29 to 0.31, 0.155 to 0.175, 0.098 to 0.102, 0.088 to 0.092, 0.009 to 0.011) and cites it. Rules needing time or reads fall back on rows for `actualNoTimes` (8.1.6). Messages are hints, never DDL.

- [ ] Step 1: for each rule, find a corpus or lab plan where it fires (`scalar-udf`: `lab/capture/scalar_udf.sqlplan` from Task 0; the review panel found candidates for the 13 others, among them `index_spool.sqlplan` for the eager spool, `batch_over_row.sqlplan` node 6 for a fixed guess, `row_par16` node 11 for skew) and one where it does not; write `TestRule` with one subtest per rule id asserting the node of the finding on the first and no finding on the second. A rule no plan fires: stop and report; do not build a fixture without saying so.
- [ ] Step 2: write `TestNoFindingOnExactEstimate` (`nl_spool_dop16` node 5 has no `estimate-error`, per-execution factor 1) and `TestFindingsNoDDL` (no finding text in the whole corpus contains `CREATE INDEX`).
- [ ] Step 3: run `go test ./plan/analysis -run '^Test(Rule|NoFinding|FindingsNoDDL)' -v`; expected FAIL.
- [ ] Step 4: implement.
- [ ] Step 5: rerun; expected exactly 3 top-level tests PASS, `TestRule` with 14 subtests.
- [ ] Step 6: commit.

### Task 11: Text and JSON output, and the command line without server

Spec: sections 11.2 and 12.

Files:
- Create: `internal/textout/load.go`, `internal/textout/text.go`, `internal/textout/json.go`, `internal/textout/text_test.go`, `cmd/sql-plan-analyzer/main.go`

Interfaces:
- Consumes: `sqlserver.Read`, `sqlserver.ApplyCompanion`, `analysis.Run`.
- Produces: `func DetectEngine(name string, data []byte) plan.Engine` (`.sqlplan`, `.sqplan` and `.xml` SQL Server, `.json` PostgreSQL; any other extension by content: showplan namespace, or a JSON array whose first object has a `Plan` key; empty when neither); `func LoadBytes(name string, data, companion []byte, engine plan.Engine) (*plan.Plan, error)` (`engine` empty means detect) (reads, applies the companion when non-nil, runs the rules on every statement); `func Load(path string) (*plan.Plan, error)` (reads the file and `<same base name>.sql` when present, then `LoadBytes`); `func Text(w io.Writer, p *plan.Plan, top int) error`; `func JSON(w io.Writer, p *plan.Plan) error`: `{"engine", "source", "statements": [...]}` where each element is exactly the `statement` member of the API's statement response (Task 14), so the CLI gives the API content minus layout (section 12). The command `sql-plan-analyzer -format text|json [-top N] file ...`.

Decisions: sections in the order of section 12 exactly. Every plan-derived string goes through `clean`, which, like `extract.py` `clean`, flattens it to one line (all C0 and C1 control characters removed, newline and tab included), so an attribute holding `&#xA;` cannot forge a section header. The one exception is the statement text block, printed line by line with every line prefixed by `| `, so no line of it can start like a header. A truncated statement shows "probably truncated by SQL Server" in the text output (9.8); on an estimated plan the top operators section title contains "estimated". A PostgreSQL file or `-engine postgres` prints "PostgreSQL plans are supported from version 1.1" and exits with status 2.

- [ ] Step 1: write the tests.
  - `TestTextSectionOrder`: on `row_par16` the section titles appear in the order of section 12.
  - `TestTextEstimatedSaysEstimated`: on an estimated corpus plan the top operators title contains "estimated".
  - `TestTextStripsControls`: an object name containing the ESC character (0x1B) followed by `[2J`, the NEL character (U+0085), and a newline followed by `## Timing` prints on one line without any control character; a statement text containing a newline followed by `## Timing` prints that line as `| ## Timing`.
  - `TestTextTruncationMark`: `long_statement.sqlplan` prints "probably truncated by SQL Server".
  - `TestTextOutputAllCorpus`: `Text` succeeds on every corpus and lab plan.
  - `TestJSONRoundTrip`: the JSON of `row_par16` unmarshals into `plan.Plan` with the same node count and node 10's `selfElapsedMs`.
  - `TestDetectEngine`: `index_delete.sqplan` is SQL Server; a `.txt` copy of a corpus plan is SQL Server; `testdata/plans/postgres/lab/pg_loops.json` is PostgreSQL; a `.sql` file is neither.
  - `TestCompanionLoaded`: `Load` on a temp copy of `long_statement.sqlplan` with a `long_statement.sql` beside it (built as in `TestCompanionTruncated`) gives `TextSource == "companion"`.
- [ ] Step 2: run `go test ./internal/textout -run '^Test(Text|JSON|Companion|DetectEngine)' -v`; expected FAIL.
- [ ] Step 3: implement `textout` and the `-format` path of `main.go` with the flags of 11.2 (serve mode prints "server not built yet" until Task 14).
- [ ] Step 4: rerun; expected exactly 8 tests PASS. Then `go run ./cmd/sql-plan-analyzer -format text testdata/plans/sqlserver/lab/panel1/row_par16.sqlplan` shows node 10 first with 199 ms.
- [ ] Step 5: commit.

## Phase B: the server

### Task 12: Diagram layout

Spec: sections 9.4 (drawing) and 18 (algorithm left to the builder, more compact than SSMS).

Files:
- Create: `internal/layout/layout.go`, `internal/layout/layout_test.go`

Interfaces:
- Produces (JSON names in lower camel case, as in `plan`): `type Orientation string` (`"rtl"`: root on the left, data flowing right to left; `"ttb"`: top-down); `Box{ID int; X, Y, W, H float64}`; `Edge{From, To int; Points [][2]float64}`; `Result{Boxes []Box; Edges []Edge; Width, Height float64}`; `func Compute(st *plan.Statement, o Orientation) Result`; constants `NodeW = 140`, `NodeH = 92`.

- [ ] Step 1: write the tests.
  - `TestNoOverlapCorpus`: every statement of every corpus and lab plan, in both orientations, has no two intersecting boxes.
  - `TestMoreCompactThanGrid`: over the corpus, the summed `Width x Height` is below that of an SSMS-like grid layout computed in the test with the same `NodeW`, `NodeH` and gaps (column = depth, row = rank of the node's first leaf in pre-order).
  - `TestLayoutLargeSynthetic`: a random tree of 5,000 nodes (fixed seed) lays out in under one second, without overlap.
  - `TestEmptyStatement`: no nodes gives an empty `Result`.
- [ ] Step 2: run `go test ./internal/layout -run '^Test(NoOverlap|MoreCompact|LayoutLarge|EmptyStatement)' -v`; expected FAIL.
- [ ] Step 3: implement (tidy tree packing subtrees against their siblings).
- [ ] Step 4: rerun; expected exactly 4 tests PASS.
- [ ] Step 5: commit.

### Task 13: Plan registry

Spec: sections 6, 9.2, 11.2 (engine detection, folders one level deep), 11.3 (cap and load order).

Files:
- Create: `internal/server/registry.go`, `internal/server/registry_test.go`

Interfaces:
- Consumes: `textout.LoadBytes`, `textout.DetectEngine`.
- Produces: `var MaxHeldBytes int64 = 128 << 20` (a variable so tests can lower it); `type Entry struct { ID, Path, Folder, Name string; Size int64; Engine plan.Engine; Plan *plan.Plan; Raw, Companion []byte; Err string; Changed, Missing, NotLoaded bool }` (`Raw` is what `/raw` and the XML tab serve, and counts toward the cap with `Companion`; JSON omits `Raw` and `Companion`); `func NewRegistry(engine plan.Engine) *Registry` (`engine` is the `-engine` override; empty means detect) and methods `AddFile(path string) (*Entry, error)` (reads `<base>.sql` beside it as the companion when present), `AddFolder(dir string) ([]*Entry, error)` (one level, name order, entries beyond the cap marked `NotLoaded`; files with a plan extension are always listed, a broken one with its error; files with another extension only when `DetectEngine` recognizes them; `.sql` files are never listed, they are companions), `AddUpload(name string, data, companion []byte) (*Entry, error)`, `Remove(id string) bool`, `List() []*Entry`, `Get(id string) (*Entry, bool)`, `MarkChanged(path string)`, `MarkMissing(path string)`, `Reload(id string) error`, `Subscribe() (<-chan struct{}, func())` (a signal after every change).

- [ ] Step 1: write the tests.
  - `TestRegistryCompanion`: a folder holding `long_statement.sqlplan` and a `long_statement.sql` lists one entry, whose statement has `TextSource == "companion"`.
  - `TestRegistryKeepsBrokenEntry`: a folder with a good plan and a truncated one gives two entries, the broken one with `Err`, the good one with a `Plan`.
  - `TestRegistrySamePathOnce`: `AddFile` twice on one path returns the same ID; `List` has one entry.
  - `TestRegistryCap`: with `MaxHeldBytes` lowered, a folder exceeding it loads in name order and marks the rest `NotLoaded`; `AddUpload` beyond the cap returns an error naming plans to close.
  - `TestRegistryPostgresBefore11`: a PostgreSQL file gives an entry whose `Err` mentions version 1.1.
  - `TestSubscribeSignals`: `Remove` signals a subscriber.
- [ ] Step 2: run `go test ./internal/server -run '^Test(Registry|Subscribe)' -v`; expected FAIL.
- [ ] Step 3: implement.
- [ ] Step 4: rerun; expected exactly 6 tests PASS.
- [ ] Step 5: commit.

### Task 14: HTTP server, security and serve mode

Spec: sections 9.2 (settings), 11.2, 11.3, 11.4 (CSP), 13 (security).

Read first and reuse the shapes of sqltop `internal/web/server.go` (`requireToken`, `hostAllowed`, `securityHeaders`, `Listen`, `gracefulShutdown`) and `internal/web/browser.go`.

Files:
- Create: `internal/server/server.go`, `internal/server/settings.go`, `internal/server/browser.go`, `internal/server/embed.go` (`//go:embed all:dist`), `internal/server/dist/index.html` and `internal/server/dist/text.html` (placeholders until Task 16), `internal/server/server_test.go`, `internal/server/settings_test.go`
- Modify: `cmd/sql-plan-analyzer/main.go`

Interfaces:
- Consumes: `Registry`, `layout.Compute`.
- Produces: `func New(reg *Registry, st *Settings) (*Server, error)` (random 32-byte token, hex); `func (s *Server) Handler() http.Handler`; `func (s *Server) Listen(port int) (url string, err error)` then `func (s *Server) Serve(ctx context.Context) error` (blocks until `ctx` ends). Routes as in 11.3, plus `POST /api/v1/plans/{id}/reload` (9.2: a changed entry is reloaded on click), `GET /api/v1/plans/{id}/text` (the companion text when there is one, else the statement texts joined in order with a blank line; served as `text/plain; charset=utf-8` for the Text tab and the `.sql` download), and `GET /text` (the query text window page, served from `dist/text.html`, `?t=` required). `GET /api/v1/plans/{id}` returns `PlanSummary{ID, Name, Engine; Statements []StatementSummary}` with, per statement, `Index, ParentIndex, Kind, FirstLine, Type, ElapsedMs, CPUMs, EstimatedCost, EstRows, ActualRows, OperationCount, WarningCount`, and the `Waits` and `Warnings` that the batch Overview (9.6) adds up. Upload: `multipart/form-data`, one part per file under the name `file`; a `.sql` part is paired with the plan part of the same base name; each part is limited to 64 MiB as it is read (413 beyond), and the request is refused as a whole when its plans would take the held files past the cap. Every JSON type uses lower camel case names. `type StatementResponse struct { Statement *plan.Statement; Layout layout.Result; Orientation string }` (`?orient=rtl|ttb`). `func LoadSettings(warn io.Writer) *Settings` (in-memory with a one-line warning when `os.UserConfigDir` fails), `(*Settings).Get() json.RawMessage`, `(*Settings).Put(json.RawMessage) error` (a JSON object of at most 64 KiB, stored in `<UserConfigDir>/sql-plan-analyzer/settings.json`).

- [ ] Step 1: write the tests.
  - `TestEveryAPIRouteNeedsToken`: every `/api/v1/*` route except `/api/v1/events` answers 401 without `X-Spa-Token`, with a wrong one, and with the token only in `?t=`; separately, `/api/v1/events` and `/text` answer 401 without `?t=` and 200 with it.
  - `TestForeignHostRefused`: `Host: evil.example:<port>`, `Host: 127.0.0.1:<other port>` and an empty `Host` get 403 on `/`, on an asset and on an API route; `127.0.0.1:<port>` and `localhost:<port>` pass. (sqltop answers 401 and accepts any port; this project does not.)
  - `TestHeadersOnEveryResponse`: every response, errors included, has the exact CSP of the Global Constraints, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`, and no `Set-Cookie`.
  - `TestPageWithoutToken`: `/` and an asset answer 200 without token.
  - `TestRawIsAttachment`: `/raw` has `Content-Type: application/octet-stream` and `Content-Disposition: attachment`.
  - `TestUploadLimits`: a chunked upload with one part over 64 MiB without `Content-Length` gets 413 without the whole body being read; with `MaxHeldBytes` lowered, a request of two plans that would pass the cap is refused as a whole and the registry is unchanged.
  - `TestJSONMatchesAPI`: for `row_par16`, the `statement` member of the API statement response equals the first element of `textout.JSON`'s `statements`.
  - `TestStatementResponse`: the `row_par16` statement response has node 10 with `selfElapsedMs` 199 ± 0.5, one layout box per node, and a `findings` field (an array, possibly empty).
  - `TestEventsStream`: an SSE client gets an event after `DELETE /api/v1/plans/{id}`.
  - `TestSettingsFallback` (skipped on Windows, where `os.UserConfigDir` reads `%AppData%`): with `HOME` and `XDG_CONFIG_HOME` set empty (`t.Setenv`), `LoadSettings` warns, and `Put` then `Get` round-trips.
  - `TestSettingsRejectsNonObject`: `Put` of `[1]` and of 65 KiB fail.
- [ ] Step 2: run `go test ./internal/server -run '^Test(EveryAPIRoute|ForeignHost|HeadersOnEvery|PageWithoutToken|RawIs|UploadLimits|JSONMatchesAPI|StatementResponse|EventsStream|Settings)' -v`; expected FAIL.
- [ ] Step 3: implement; `main.go` serve mode loads the command-line files and folders, listens on `127.0.0.1:<port>`, prints the URL, opens the browser unless `-no-browser`.
- [ ] Step 4: rerun; expected exactly 11 tests PASS. Remove the host check, rerun, see `TestForeignHostRefused` fail, restore.
- [ ] Step 5: commit.

### Task 15: Watched folders

Spec: section 11.2.

Files:
- Create: `internal/server/watch.go`, `internal/server/watch_test.go`
- Modify: `cmd/sql-plan-analyzer/main.go` (`-watch`)

Interfaces:
- Produces: `type Watcher struct` with `NewWatcher(reg *Registry, dir string) *Watcher`, `(*Watcher) Poll()` (one polling pass) and `(*Watcher) Run(ctx context.Context, every time.Duration)` (calls `Poll` on a ticker); the command passes `2 * time.Second`.

- [ ] Step 1: write the tests, calling `Poll` by hand (no timing, so they cannot be flaky).
  - `TestWatchNewFileOnceStable`: write the first half of a plan, `Poll`; append the second half and move its modification time one second later (`os.Chtimes`), `Poll`: not added yet (size and time differ from the previous pass); `Poll` again with nothing changed: added once, and it parses. A file is added only when two consecutive passes see the same size and modification time.
  - `TestWatchChangedFile`: rewriting a loaded file marks it `Changed`.
  - `TestWatchDeletedFile`: deleting a loaded file marks it `Missing`.
- [ ] Step 2: run `go test ./internal/server -run '^TestWatch' -v`; expected FAIL.
- [ ] Step 3: implement.
- [ ] Step 4: rerun; expected exactly 3 tests PASS; `go test -race ./internal/server` passes (a test of `Run` with a 20 ms ticker checks only that it calls `Poll` and stops with `ctx`).
- [ ] Step 5: commit.

## Phase C: the page

Each front-end task ends with `npm --prefix web run build` writing to `internal/server/dist`, the build committed with the source, and `go test ./...` passing. Vitest runs with `npm --prefix web test -- --run`. The "check by hand" steps are done by running `go run ./cmd/sql-plan-analyzer -no-browser <plans>` and opening the printed URL; report what was seen.

### Task 16: Front-end scaffold, embedding and source checks

Spec: sections 9.4 (icons), 11.4, 13 (offline, dist drift).

Files:
- Create: `web/package.json` (with `engines.node` `>=22` and Vitest's `happy-dom` environment, needed for `location` and `history` in tests), `web/text.html` and `web/src/text/main.ts` (second Vite entry, an empty page for now, so `dist/text.html` exists from this task on), `scripts/split-icons.go` (cuts `qp_icons.png` into one PNG per icon with `image/png`, from the positions in `qp.css`, which are in the 240 x 216 space of its `background-size` while the PNG is 320 x 288, so every position and size is scaled by 4/3; run once, output committed), `web/package-lock.json`, `web/.nvmrc` (`22`), `web/vite.config.ts`, `web/tsconfig.json`, `web/index.html`, `web/src/main.ts`, `web/src/App.svelte`, `web/src/lib/api.ts`, `web/src/lib/api.test.ts`, `web/src/lib/types.ts`, `web/public/icons/*.png` (one file per icon, shown with `<img>`, so the end-to-end test can read `naturalWidth`), `internal/server/dist_test.go`, `internal/server/websource_test.go`

Interfaces:
- Produces: `api.ts`: `token(): string` (read once from the `t` parameter, kept in memory, removed from the address bar with `history.replaceState`); `api<T>(path: string, init?: RequestInit): Promise<T>` (adds `X-Spa-Token`); `download(path: string, filename: string): Promise<void>` (fetch with the header, `blob:` URL); `events(onChange: () => void): () => void` (`EventSource` on `/api/v1/events?t=`). `types.ts` mirrors `plan.Plan`, `plan.Statement`, `plan.Node`, `layout.Result` and `StatementResponse` field for field.

Decisions: Vite `build.outDir = '../internal/server/dist'`, `build.emptyOutDir = true`, `build.assetsInlineLimit = 0`; no static `style="..."` attribute in any template.

- [ ] Step 1: write the Go tests.
  - `TestWebSourceHasNoRawHTML`: walks `web/src` and fails on `{@html`, `bind:innerHTML`, `innerHTML`, `outerHTML`, `insertAdjacentHTML`, and on a static `style="` in a `.svelte` file, naming file and line.
  - `TestDistIsOffline`: no file of the embedded `dist` references `http://` or `https://` in a `src` or `href` attribute, a CSS `url(`, or an `import` / `import(` specifier; other occurrences (`https://svelte.dev/e/...` in error strings, XML namespace URIs) are allowed, since a real Svelte 5 build contains them.
  - `TestDistMatchesSource`: when `SPA_CHECK_DIST=1`, runs `npm ci` and `vite build` in a temp copy of `web` with its own output folder, then compares file lists in both directions and bytes; otherwise `t.Skip("SPA_CHECK_DIST not set: dist drift not checked")`.
- [ ] Step 2: write `api.test.ts`: `token()` reads `?t=abc` and `api` sends `X-Spa-Token: abc`.
- [ ] Step 3: build the scaffold; run `go test ./internal/server -run '^Test(WebSource|DistIs)' -v` (expected exactly 2 PASS), `SPA_CHECK_DIST=1 go test ./internal/server -run '^TestDistMatchesSource$' -v` (expected 1 PASS), and `npm --prefix web test -- --run api` (PASS). Add `innerHTML` to a component, see `TestWebSourceHasNoRawHTML` fail, remove it.
- [ ] Step 4: commit, with the build.

### Task 17: App shell, plan list, statements and selection

Spec: sections 9.1, 9.2, 9.3.

Files:
- Create: `web/src/lib/fixtures/*.json` (from `go run ./cmd/sql-plan-analyzer -format json` on `row_par16`, `serial_above_overshoot2`, `compute_scalar_pass_through`, `spilltotempdb`, `Keyset Cursor`, `forced_qs`, plus the raw XML of `row_par16` for Task 22), `web/src/lib/stores.ts`, `web/src/lib/format.ts`, `web/src/lib/format.test.ts`, `web/src/components/PlanList.svelte`, `StatementTree.svelte`, `StatementHeader.svelte`, `Panels.svelte`
- Modify: `web/src/App.svelte`

Interfaces:
- Produces: stores `plans`, `currentPlanId`, `currentStatementIndex`, `statement` (the loaded `StatementResponse`), `selectedNodeId`, `pinnedNodeIds`, `metric`, `settings` (loaded from `/api/v1/settings`, saved 500 ms after the last change); `format.ts`: `ms(v: number | null): string`, `count(v: number | null): string`, `bytes(v: number | null): string`, `share(v: number | null): string`.
- Drag and drop and the Open button post to `POST /api/v1/plans` (multipart, Task 14); a `.sql` dropped with a plan of the same base name is sent as its companion. The list refreshes on every SSE event; a changed entry reloads through `POST /api/v1/plans/{id}/reload` on click. Light and dark themes follow `prefers-color-scheme` (11.4).

- [ ] Step 1: write `format.test.ts`: `ms(1234567)` is `"1,234,567 ms (20 min 34 s)"`; `ms(null)` is `"n/a"`; `bytes(2048)` is `"2 KB"`; `share(null)` is `"n/a"`, never `"0 %"`.
- [ ] Step 2: run `npm --prefix web test -- --run format`; expected FAIL; implement; expected PASS.
- [ ] Step 3: build the shell. Check by hand on `testdata/plans/sqlserver/lab/panel1`: plans listed with their type in words, a statement selected loads the header, the arrangement toggle survives a restart on another port.
- [ ] Step 4: commit, with the build.

### Task 18: Plan diagram

Spec: section 9.4.

Files:
- Create: `web/src/components/Diagram.svelte`, `Minimap.svelte`, `NodeBox.svelte`, `web/src/lib/colorScale.ts`, `web/src/lib/colorScale.test.ts`

Interfaces:
- Consumes: `StatementResponse.layout`, Task 17 stores.
- Produces: `colorScale(value: number | null, max: number): string` (pale yellow to red; a neutral color for null). Clicking a node sets `selectedNodeId`.

Decisions: labels and colors follow `metric` (the metrics of 9.4, shares of 8.1.5); exchanges carry the "unreliable" mark and are never colored by a self elapsed they do not have; edge width by rows or data size; edge color beyond an error factor of 10 either way; zoom 5 % to 400 %, drag panning, fit button, minimap, hover tooltip, the value written on each edge, the parallel, batch, warning and spill badges, cost filter, search, collapse and keyboard as in 9.4.

- [ ] Step 1: write `colorScale.test.ts`: null gives the neutral color; 0 and `max` give the two ends.
- [ ] Step 2: run, see FAIL, implement, see PASS.
- [ ] Step 3: build. Check by hand on `row_par16`: node 10 is the hottest by self elapsed and the root Gather is not; fit; the cost filter fades nodes; collapse a subtree; search "Hash"; arrow keys move the selection.
- [ ] Step 4: commit, with the build.

### Task 19: Grid, Top Operations and Plan Tree

Spec: sections 9.7 (grid behavior, Top Operations in both modes, Plan Tree), 8.1.2 (unattributed CPU row, exchange wait rows), 8.1.5 (segments).

Files:
- Create: `web/src/components/Grid.svelte`, `ColumnChooser.svelte`, `web/src/lib/grid.ts`, `web/src/lib/grid.test.ts`, `web/src/lib/topops.ts`, `web/src/lib/topops.test.ts`, `web/src/lib/fixtures/*.json`, `web/src/tabs/TopOperations.svelte`, `web/src/tabs/PlanTree.svelte`

Interfaces:
- Produces: `grid.ts`: `sortRows<T>(rows: T[], key: keyof T, dir: 'asc' | 'desc'): T[]` (nulls last both ways), `filterRows<T>(rows: T[], filters: Record<string, string>): T[]`, `toTSV<T>(rows: T[], columns: (keyof T)[]): string`. `topops.ts`: `operatorRows(st: Statement): Row[]` (one row per node; plus "CPU not reported by any operator" when `unattributedCpuMs` is set; plus "wait at exchange N not explained by its branch" for each exchange whose wait exceeds 10 % of `elapsedMs`); `segmentRows(st: Statement): Row[]` (a child segment is folded under its parent segment when the parent's value of the current sort metric is at most 1.1 times the child's: the parent adds almost nothing of that metric; my call for "nearly the same weight", written in a comment).

- [ ] Step 1: commit fixtures made with `go run ./cmd/sql-plan-analyzer -format json` for `row_par16` and `serial_above_overshoot2`, and write the tests.
  - `grid.test.ts`: nulls sort last ascending and descending; `filterRows` with `{operator: "hash"}` keeps only rows whose operator contains "hash" case-insensitively; `toTSV` replaces tabs and newlines inside cells by spaces.
  - `topops.test.ts`: `row_par16` sorted by self elapsed has node 10 first among operator rows and no exchange first, and an unattributed row of 667 ± 2 ms; its only exchange wait row is node 11 (503 ms), and it ranks above node 10 when wait rows are included (node 0's wait is 4 ms since the cap at the statement elapsed of 8.1.2, below the 10 % threshold, so it has no row), which is what 8.1.2 asks (the waits are where that statement's time went); in segments mode sorted by rows, a high-volume branch with little CPU is not folded; `serial_above_overshoot2` has an exchange wait row for node 6 ranked above the Sort (node 12); `row_par16` segment rows have no elapsed value.
- [ ] Step 2: run, see FAIL, implement, see PASS.
- [ ] Step 3: build. Check by hand: a grid row selects the node in the diagram; the column chooser lists every attribute; Segments mode says why elapsed is missing on a parallel plan.
- [ ] Step 4: commit, with the build.

### Task 20: Properties panel

Spec: section 9.5.

Files:
- Create: `web/src/components/Properties.svelte`, `web/src/lib/properties.ts`, `web/src/lib/properties.test.ts`, `web/src/lib/sqlHighlight.ts`, `web/src/lib/sqlHighlight.test.ts`

Interfaces:
- Produces: `groupProperties(node: Node, st: Statement): Group[]` in the order of 9.5; `highlight(node: Node): Set<string>` (the property names to highlight, from one rule list); `tokenize(sql: string): Token[]` (kinds `keyword`, `string`, `number`, `param`, `ident`, `comment`, `function`, `other`), rendered as text spans.

- [ ] Step 1: write the tests: every attribute of a fixture node is in exactly one group; estimated and actual rows are on one line; `highlight` marks an error factor of 10 and not 9.9; `tokenize` gives `CONVERT_IMPLICIT` as a `function` token and `'a -- b'` as one `string` token.
- [ ] Step 2: run, see FAIL, implement, see PASS.
- [ ] Step 3: build. Check by hand: pin a node and compare it with another; the filter finds `EstimateRebinds`; copy a value, a group and the whole panel; an `Expr` link opens the Expressions tab; the per-thread table marks the coordinator and the busiest thread.
- [ ] Step 4: commit, with the build.

### Task 21: Overview tab

Spec: section 9.6, including the batch view.

Files:
- Create: `web/src/tabs/Overview.svelte`, `web/src/lib/overview.ts`, `web/src/lib/overview.test.ts`, `web/src/lib/waits.ts`

Interfaces:
- Produces: `overviewGroups(st: Statement): Group[]`; `waitMeaning(type: string): string | null` (the types listed in 9.6, prefixes for `PAGEIOLATCH_`, `LCK_M_`, `HT`, `BP`); `waitRatio(st: Statement): number | null` (total wait time over elapsed); `batchOverview(sts: StatementSummary[]): Group[]` for the root of a multi-statement plan (totals, waits and warnings added up, statements ranked by elapsed or estimated cost). The Compilation group uses the names recorded in `lab/capture/README.md` (Task 0) for the plan guide, Query Store hints, dispatcher and `UsePlan`.

- [ ] Step 1: write the tests on fixtures: `compute_scalar_pass_through` has a wait ratio of 25/20 and no label containing "share"; `spilltotempdb` shows "operator counters exceed the statement totals" and no unattributed CPU; `waitMeaning("PAGEIOLATCH_SH")` is not null; on `forced_qs` the Compilation group shows "plan forced (USE PLAN hint or Query Store)"; `batchOverview` on three `StatementSummary` values built in the test ranks them by elapsed and adds up their waits.
- [ ] Step 2: run, see FAIL, implement, see PASS.
- [ ] Step 3: build. Check by hand on a plan with a memory grant and on the root of a multi-statement plan.
- [ ] Step 4: commit, with the build.

### Task 22: Remaining tabs and the query text window

Spec: sections 9.7 (Query Columns, Join Diagram, Parameters, Expressions, Table I/O, Missing indexes, Analysis, Text, XML) and 9.8.

Files:
- Create: `web/src/tabs/QueryColumns.svelte`, `Joins.svelte`, `Parameters.svelte`, `Expressions.svelte`, `TableIO.svelte`, `MissingIndexes.svelte`, `Analysis.svelte`, `Text.svelte`, `Xml.svelte`, `web/src/text/TextWindow.svelte`, `web/text.html` (second Vite entry, served at `/text`), `web/src/lib/xmlFold.ts`, `web/src/lib/xmlFold.test.ts`

Interfaces:
- Consumes: `Statement.tabs`, `findings`, `/api/v1/plans/{id}/raw`.
- The Text tab and the text window read `GET /api/v1/plans/{id}/text`; the `.sql` download saves it through `download`.
- The text window opens with `window.open('/text?t=' + token() + '&plan=' + id, '_blank', 'noopener')`; it shows where the text comes from, the truncation banner and the identifiers of 9.8, and follows the selected statement through a `BroadcastChannel` named `spa-selection`. `xmlFold.ts`: `foldXml(text: string): Line[]` (with depth) and `findNode(lines: Line[], statementId: number, nodeId: number): number` (the line of `<RelOp NodeId="N"` inside the `StatementId` statement, since node ids restart in every statement).

- [ ] Step 1: write `xmlFold.test.ts`: depths of a three-level document; `findNode` finds node 10 of `row_par16`'s raw XML fixture, and in a two-statement document finds node 1 of the second statement, not of the first.
- [ ] Step 2: run, see FAIL, implement, see PASS.
- [ ] Step 3: build. Check by hand: a tab without content is hidden; Missing indexes shows no DDL; the text window on `long_statement.sqlplan` shows the banner, and with a `long_statement.sql` beside it, the companion text.
- [ ] Step 4: commit, with the build.

### Task 23: End-to-end test

Spec: section 13 (security, offline, front end).

Read first: sqltop `internal/web/e2e_test.go` (`launchChromium`, `lookChromium`), `internal/web/filter_logic_test.go` (`findDeno`) and `internal/web/testdata/e2e-driver.js`.

Files:
- Create: `internal/server/e2e_test.go`, `internal/server/testdata/e2e-driver.js`, `internal/server/testdata/hostile.sqlplan` (built from a small corpus plan: object name `<script>alert(1)</script>`, a predicate with `<img src=x onerror=alert(1)>`, an alias `javascript:alert(1)`, a statement text with Cyrillic and Chinese characters)

- [ ] Step 1: write `TestE2E`: starts the server on `hostile.sqlplan` and `row_par16.sqlplan`, drives Chrome over the DevTools protocol through Deno, and asserts: no `securitypolicyviolation` event; no `alert` dialog, including after clicking every node and every link; the hostile strings appear as text; every operator icon has `naturalWidth > 0`; selecting node 10 in the diagram selects its row in Top Operations; sorting and changing columns work; the non-ASCII text is unchanged. It skips when Deno or Chrome is missing, unless `SPA_E2E_REQUIRED=1`.
- [ ] Step 2: run `SPA_E2E_REQUIRED=1 go test ./internal/server -run '^TestE2E$' -v`; expected exactly 1 test PASS. Then render one plan string with `{@html}` (skipping `TestWebSourceHasNoRawHTML` for this run only), rebuild, rerun, see `TestE2E` fail (the success of this step), restore both and rebuild.
- [ ] Step 3: commit.

## Phase D: release

### Task 24: Release, documentation and notices

Spec: sections 6, 14, 17.

Files:
- Create: `scripts/release.sh`, `NOTICE`, `CHANGELOG.md`, `web/src/components/About.svelte`, `.github/workflows/ci.yml` (on push: `go test ./...` on Linux, macOS and Windows; on ubuntu, also `SPA_CHECK_DIST=1` and `SPA_E2E_REQUIRED=1` with Node 22, Deno and Chrome installed, which is what sections 11.4 and 13 rely on)
- Modify: `README.md`, `.gitignore` (`dist-release/`)

- [ ] Step 1: `scripts/release.sh <version>` builds with `CGO_ENABLED=0` for the five targets into `dist-release/`, named `sql-plan-analyzer_<version>_<target>` (`.exe` on Windows), and writes `SHA256SUMS`. Run it: five binaries, and `sha256sum -c SHA256SUMS` OK.
- [ ] Step 2: `NOTICE` and the About panel: MIT (this project); `extract.py` logic (MIT, Erik Darling); Microsoft icons (CC BY 4.0); Fat Cow overlays; Svelte and every production front-end dependency with its license (from `npm ls --omit=dev --all`).
- [ ] Step 3: README (what it is, install, usage with the flags of 11.2, the three plan types, a screenshot of `row_par16`) and a CHANGELOG entry for 1.0.0.
- [ ] Step 4: rebuild the front end (the About panel is new) and commit `dist` with it; `go vet ./... && go test ./...` pass; `SPA_CHECK_DIST=1 go test ./internal/server -run '^TestDistMatchesSource$'` passes; commit.

### Task 25: Step 0, Performance Studio (controller, not a subagent)

Spec: section 15. Not a gate; any time after Task 5.

- [ ] Step 1: install `planview` (.NET 10 runtime), run it on the corpus and the lab plans.
- [ ] Step 2: compare its per-operator times with ours and with `extract.py` on the row mode, batch, mixed, parallel and nested loop plans; investigate each disagreement against the per-thread counters.
- [ ] Step 3: write `docs/performance-studio.md` (results, rule ideas, whether its browser version processes plans locally); commit.
