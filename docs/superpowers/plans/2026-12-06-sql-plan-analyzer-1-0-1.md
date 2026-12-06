# sql-plan-analyzer 1.0.1 Implementation Plan

> For agentic workers: REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

Goal: close the harm findings of the review of 6 December 2026 so that an untrusted plan, a plan folder or another account on the machine cannot exhaust memory, stall the tool for minutes, crash it, read files outside the folder, or obtain the token.

Architecture: two kinds of fix. Size limits in the XML tree builder of plan/sqlserver bound what a plan can hold (elements, attributes, depth, statements, operators per statement), and the registry counts what parsed plans weigh, not only their bytes. Inside those limits, every pass measured quadratic in a dimension the limits leave large is made linear (column sources, statistics marking, batch text offsets, companion matching, predicate formatting); the passes quadratic only in depth stay as they are, because depth is bounded. Folder reads stop following links, at the open itself. The browser is opened on a private local file instead of a URL carrying the token.

Version 2 of this plan, after a five-reader panel showed that version 1's limits alone left four quadratic passes and three memory multipliers open.

Tech stack: Go 1.27 standard library only, as in 1.0.

Spec: docs/SPEC.md. Findings: the plan restates what each task needs.

## Global Constraints

- No new dependency, Go or npm.
- Every new limit is a named exported constant with a comment giving its reason and the corpus maximum it was sized against. Corpus of 128 plans (files ending .sqlplan, .sqplan or .xml under testdata/plans/sqlserver), measured 6 December 2026: at most 7,872 elements and 21,533 attributes in a file, 20 attributes on one element, XML depth 93, 42 statements in a file, 125 RelOp in a statement, 249 columns in an OutputList, 3,999 characters in an attribute value.
- A refused plan gets an error naming the limit and its value, like the 64 MiB refusal ("plan over the 2048 nesting depth limit, refused"), and wrapping `sqlserver.ErrLimit`.
- What the page and the text output show changes only in these cases, each one stated in its task: a predicate over 64 KiB is shown unformatted; predicate indentation stops growing past 32 parenthesis levels; companion matching gives up past its scan budget and the remaining statements keep the plan's text; the self time of task 7's operators becomes "not available". Any other change of output on a corpus plan is a defect: the reference tests against extract.py must stay green without editing an expected file.
- Commit messages: a body in prose explaining why, no attribution trailer of any kind.
- Memory: run every test, binary or crafted input that could use more than a few hundred MB under `systemd-run --user --scope -p MemoryMax=3G -p MemorySwapMax=0 -- <command>`. On 6 December 2026 an unbounded test plan made the kernel OOM killer take the user's terminal. Generated test inputs are built in memory by the test or in t.TempDir(), never committed, and stay under 70 MB.
- A test whose new identifiers do not exist yet fails to compile: that build failure, naming the missing identifier, is the expected red for such a step. Counts of failing tests are given only where the code already compiles.

## Review Focus

1. A legitimate large plan refused: the limits sit far above the corpus maxima, and Task 1 loads every corpus plan under them; a plan of 500 nested operators with run-time counters must load.
2. A crafted plan whose cost moves to a pass no limit bounds: long attribute values, many statements, many attributes, wide OutputLists, many statistics rows, a large companion.
3. Many crafted plans held at once (a folder of small ones): each is small in bytes and large in memory.
4. A link that walks past the folder check: link to a file or directory outside, a regular file replaced by a link between check and open, the reload path, a .sql companion that is a link. A plan named on the command line may be a link (the user named it).
5. Non-finite numbers, from the file or from arithmetic on finite ones, reaching JSON or text.

---

### Task 1: Limits in the XML tree builder

Files: plan/sqlserver/decode.go (constants), plan/sqlserver/parse.go (parseTree, Read), plan/model.go (one field); tests plan/sqlserver/limits_test.go (new, package sqlserver).

Interfaces, produced:
- In decode.go next to MaxPlanBytes: `MaxElements = 1_000_000`, `MaxAttributes = 2_000_000` (total over the file), `MaxDepth = 2048` (XML nesting levels), `MaxStatements = 20_000` (Stmt* elements), `MaxOperatorsPerStatement = 20_000` (RelOp elements under one Stmt* element); `var ErrLimit = errors.New("plan over a size limit")`.
- parseTree counts as it reads and stops at the first limit passed, without building the rest. Elements, attributes, depth and the two counts by name (local name starting with "Stmt" for statements; "RelOp" for operators, the count reset at each new statement element).
- plan.Plan gets `XMLItems int64 \`json:"-"\``: elements plus attributes read, set by Read. Task 4 uses it.

- [ ] Step 1: limits_test.go. Helper `showplan(body string) []byte` wrapping body in `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.564" Build="16.0.4265.3"><BatchSequence><Batch><Statements>` ... `</Statements></Batch></BatchSequence></ShowPlanXML>` (5 wrapper elements and 3 attributes), and `stmt(inner string) string` giving `<StmtSimple StatementText="SELECT 1" StatementId="1"><QueryPlan>` + inner + `</QueryPlan></StmtSimple>`. Each test builds its input in memory. Tests:
  - TestLimitDepth: one stmt holding 2,100 nested `<a>`: errors.Is(err, ErrLimit), message contains "2048".
  - TestLimitDepthAllowsDeepOperators: one stmt holding 500 nested Compute Scalar RelOp, each `<RelOp NodeId="i" PhysicalOp="Compute Scalar" LogicalOp="Compute Scalar" EstimateRows="1"><RunTimeInformation><RunTimeCountersPerThread Thread="0" ActualRows="1" ActualExecutions="1" ActualElapsedms="1" ActualCPUms="1"/></RunTimeInformation><ComputeScalar>` ... `</ComputeScalar></RelOp>`: Read succeeds with 500 nodes.
  - TestLimitElements: one stmt holding 1,000,000 `<a/>`: ErrLimit, message contains "1000000".
  - TestLimitAttributes: one stmt holding one `<a` element with 2,000,001 attributes `a0="" a1="" ...`: ErrLimit, message contains "2000000".
  - TestLimitStatements: 20,001 `<StmtSimple StatementText="SELECT 1"/>`: ErrLimit, "20000".
  - TestLimitOperatorsPerStatement: one stmt with 20,001 sibling Table Scan RelOp under one Concatenation RelOp: ErrLimit, "20000"; and two statements of 15,000 RelOp each: Read succeeds (the count is per statement).
  - TestLimitsAllowCorpus: walk testdata/plans/sqlserver for files ending .sqlplan, .sqplan or .xml (case-insensitive); fail unless exactly 128 files are found; each must Read without any error.
  - TestXMLItemsCounted: a corpus plan's XMLItems equals its elements plus attributes as counted by encoding/xml in the test (open the file, Decode, count).
- [ ] Step 2: `go test ./plan/sqlserver -run '^(TestLimit|TestXMLItems)' -v` in the scope. Expected: build failure on ErrLimit, MaxDepth or XMLItems undefined.
- [ ] Step 3: implement.
- [ ] Step 4: same command: 9 tests pass. Any other count means the filter or the tests are wrong.
- [ ] Step 5: break each of the six counters in turn (comparison that never triggers; for the per-statement count, never reset it), printing the mutated line with grep -n before running, and confirm the matching test fails; restore. Reporting that a break did not fail its test is the expected kind of finding, not a failure of the task.
- [ ] Step 6: measure, in the scope, with `/usr/bin/time -f '%e s %M KB'` and `go run ./cmd/sql-plan-analyzer -format text` then `-format json`, on files written to t.TempDir() or the scratch directory: (a) one statement of 20,000 operators flat under a Concatenation, each with two threads of counters; (b) one statement of 680 operators nested as deep as MaxDepth allows, same counters; (c) 20,000 statements of 45 Table Scan operators each (about 900,000 elements, under MaxElements); (d) a file at the attribute limit; (e) a file at the element limit. Write the five times and RSS in the report. If any exceeds 10 s or 1.5 GB, stop and report it: it is a pass this plan does not cover.
- [ ] Step 7: `go test ./...` green; commit.

### Task 2: Numbers stay finite

Files: plan/sqlserver/parse.go (elem.num, elem.numPtr), plan/sqlserver/overview.go (parseNum); whatever computes from them if Step 3 shows it is needed; tests internal/textout/finite_test.go (new, package textout_test).

- A parsed number that is NaN, ±Inf, or of absolute value above `MaxNumber = 1e19` (a constant in decode.go; ActualRows is a bigint, at most 9.2e18) is treated as absent: num returns 0, numPtr and parseNum return nil. Sums of at most MaxElements values below 1e19 stay finite.
- Ratios divide by values that can be tiny (an EstimateRows="1e-300" is finite and below 1e19): every division whose result reaches the model must stay finite; Step 3 finds them.
- [ ] Step 1: TestNoNonFiniteInOutput: take testdata/plans/sqlserver/corpus/batch mode.sqlplan (actual plan with per-thread counters), and produce four variants by replacing, in every numeric attribute of the RelOp and RunTimeCountersPerThread elements, the value with: "NaN"; "1e308"; "-1e308"; "1e-300". For each, `textout.LoadBytes` then `textout.JSON` must return no error, and `textout.Text` output must not contain "NaN" or "Inf" (case-sensitive, as Go formats them).
- [ ] Step 2: `go test ./internal/textout -run '^TestNoNonFiniteInOutput$' -v` in the scope: 1 test, it fails (the reviewers saw "+Inf", "NaN bytes" and a JSON "unsupported value" on such inputs).
- [ ] Step 3: implement the parse change; rerun; for each remaining NaN or Inf, find the computation and make it finite (a ratio over an estimate below a floor is absent, not huge). Report each place changed.
- [ ] Step 4: green; break the parse guard and see the test fail; commit.

### Task 3: Linear passes

Files: plan/sqlserver/parse.go (computeOutputSources, outputSource), plan/analysis/overview.go (MarkStatistics), internal/server/text.go (batchText), plan/sqlserver/companion.go (ApplyCompanion, wholeOccurrence, normalized), plan/sqlserver/tabs.go (instanceOf, subtree), plan/sqlserver/predicate.go (FormatPredicate, breakLines), internal/textout/load.go and internal/server/registry.go (companion size); tests in the matching _test.go files.

- computeOutputSources: memoize the source per (node, column) and look columns up in a per-node set built once, so the work is linear in the total number of OutputList entries times children. Same results.
- MarkStatistics: build once per statement a map from table name to the largest TableCardinality, keyed by n.Object and by each suffix of n.Object that follows a "." (the current match is `n.Object == s.Table || strings.HasSuffix(n.Object, "."+s.Table)`); look each statistics row up in it. Same results.
- batchText: compute the UTF-16 offsets in one pass over the text (spans in increasing byte order, or a running count), not utf16Len(text[:at[0]]) per statement. Same results.
- ApplyCompanion: a scan budget `CompanionScanBudget = 256 << 20` bytes, summed over every strings.Index call of the matching (the length of the text searched). When it is spent, every remaining statement gets CompanionNotFound and keeps the plan's text. Corpus companions use far less (measure the largest in the report).
- Companion size: `MaxCompanionBytes = 16 << 20` in plan/sqlserver/decode.go. A companion .sql over it is not applied, wherever it comes from (folder, command line, upload): the plan loads with its own text, and the entry's companion status says "companion over the 16 MiB limit, not applied". normalized.pos and normalized.end become []int32 (a companion under 16 MiB fits), which halves normalize's memory per byte (measured 18 bytes per companion byte, 2.16 GB for 60 MB).
- instanceOf (tabs.go): readers of each table are indexed once per statement by lowered table name, in statement order; "is in scope's subtree" is a pre-order and post-order interval test computed once, instead of subtree(scope) built per call. A per-statement budget `MaxJoinKeyChecks = 10_000_000` counts candidate nodes examined by instanceOf; past it, remaining keys resolve to no instance (the edge is dropped, as it already is when no reader matches). Same results on the corpus.
- FormatPredicate: a raw string longer than `MaxFormattedPredicate = 64 << 10` bytes (corpus maximum 3,999) is returned unchanged, before shortenNames. breakLines trims trailing spaces before a line break by truncating its own byte slice, never by copying what it has written; indentation stops at 32 levels.
- [ ] Step 1: tests, each building its input in memory, each with a wall-clock bound checked with time.Since and generous for CI (the old code is at least ten times slower on the same input, as noted):
  - TestOutputSourcesWide (parse_test.go): a statement of 100 nested Compute Scalar RelOp each with the same OutputList of 2,000 columns: Read completes in under 3 s (old code: 26 s). Plus TestOutputSourcesUnchanged: every corpus plan's OutputSources are identical before and after: compute them with the old function kept as `outputSourceSlow` in the test file only.
  - TestMarkStatisticsManyRows (plan/analysis): a statement of 15,000 nodes and 35,000 statistics rows: under 2 s (old: 13 s); and on a hand-built statement, a row matching an object by suffix and one matching exactly get the same flags as before.
  - TestBatchTextManyStatements (internal/server): 20,000 statements of 100-character text: under 2 s (old: 30 s by extrapolation of 10.9 s at 12,000), and spans identical to the old computation kept in the test.
  - TestCompanionBudget (companion_test.go): 10,000 statements `SELECT 1` against a companion of 50,000 times "SELECT 1x ": under 3 s (old: 14 s), and every statement NotFound; plus all existing companion tests unchanged.
  - TestCompanionOverLimit: a plan with a companion of 16 MiB + 1 byte, through LoadBytes and through AddUpload: statements keep the plan's text, the status message names the limit.
  - TestJoinKeysMany (tabs_test.go): a Hash Match with 20,000 ColumnReference in each of HashKeysBuild and HashKeysProbe over 20,000 filler RelOp in the statement: Read under 3 s (old: 3.7 s at this size, about 90 s at the element budget; take 40,000 keys if 20,000 is not at least ten times slower on the old code, and say which in the report). Plus every corpus plan's join tab identical before and after (compare JSON of the Joins tab against the old function kept in the test file).
  - TestFormatPredicateLong: a 1 MiB predicate comes back byte for byte, and the bytes allocated (runtime.ReadMemStats TotalAlloc before and after) are under 4 MiB.
  - TestBreakLinesAllocatesLinearly: a 60 KiB predicate of 10,000 "a=1 AND " terms: TotalAlloc under 2 MiB (the copying version allocates hundreds of MB).
  - TestBreakLinesIndentCapped: 40 "(" then "a=1 AND b=2" then 40 ")": no line has more than 66 leading spaces (2 per level, 32 levels, plus the 2 of the AND line).
- [ ] Step 2: `go test ./plan/... ./internal/server -run '^(TestOutputSources|TestMarkStatisticsManyRows|TestBatchTextManyStatements|TestCompanionBudget|TestCompanionOverLimit|TestJoinKeysMany|TestFormatPredicateLong|TestBreakLines(AllocatesLinearly|IndentCapped))' -v -skip '^TestE2E$'` in the scope: expected build failure if a constant is referenced, otherwise 10 tests of which TestOutputSourcesUnchanged passes and the other 9 fail (TestJoinKeysMany's corpus comparison is part of that test and may pass alone).
- [ ] Step 3: implement, one pass per commit.
- [ ] Step 4: same command, 10 pass; `go test ./...` green, the reference tests unchanged.
- [ ] Step 5: break each fix (restore the old loop or the copy, raise the budget to infinity, move the predicate guard after shortenNames) and see its own test fail.

### Task 4: The registry counts parsed weight and parses one plan at a time

Files: internal/server/registry.go; tests internal/server/registry_test.go.

- `MaxHeldItems = 4_000_000` (about 1.2 GB at the 300 bytes per attribute measured; a real plan held at the 128 MiB byte cap costs about as much): the sum of Plan.XMLItems over loaded entries may not exceed it, checked where MaxHeldBytes is (addPath, AddUpload, Reload, fitsLocked); an entry over it is stored NotLoaded exactly as an entry over the byte cap is, with the same message naming the cap. A PostgreSQL plan has XMLItems 0 and only the byte cap applies.
- A package-level semaphore of one (`chan struct{}` of capacity 1) around the call to textout.LoadBytes in Registry.parse: whatever the route (folder, file, upload, reload, watcher), one plan is parsed at a time, so peak memory is that of one parse. Requests wait; none is refused.
- [ ] Step 1: TestHeldItemsCap: a folder (t.TempDir()) of three generated plans of 1,500,000 items each (one stmt of 750,000 `<a b=""/>`): AddFolder loads two and stores the third NotLoaded with the cap message. TestParseSerialized: replace LoadBytes by a package variable `loadBytes = textout.LoadBytes` that the test wraps to record the maximum number of concurrent calls; five concurrent AddUpload calls: maximum 1.
- [ ] Step 2: `go test ./internal/server -run '^(TestHeldItemsCap|TestParseSerialized)$' -v` in the scope: build failure (MaxHeldItems, loadBytes undefined).
- [ ] Step 3-5: implement, 2 pass, break each (remove the items check; remove the semaphore) and see its test fail, `go test ./...` green, commit.

### Task 5: Folders do not follow links; failed entries serve nothing

Files: internal/server/registry.go (AddFolder, load, Reload), internal/server/watch.go (Poll), internal/textout/load.go (LoadEngine), internal/server/server.go (getRaw), README.md; tests registry_test.go, watch_test.go, server_test.go, internal/textout/load_test.go.

- New `func openRegular(path string) (*os.File, error)` in internal/textout/load.go (exported as `OpenRegular` so the server package uses it): os.Lstat must say regular file; then os.Open; then f.Stat and os.SameFile with the Lstat result, else close and return an error "not a regular file". This closes the window between the check and the open: a file replaced by a link after Lstat is refused at the open.
- Every read of a file found in a folder (AddFolder, Watcher.Poll, Registry.Reload and load for an entry whose Folder is set) and every read of a companion .sql (registry.load, textout.LoadEngine) goes through OpenRegular plus the existing MaxPlanBytes+1 limit. A file named on the command line (AddFile, Load of its argument) is opened with os.Open: the user named it, a link is allowed. A directory entry that is a link is skipped, as cmd's expand already does.
- Hard links are out of scope: on Linux fs.protected_hardlinks (default 1) stops an account from hard-linking a file it cannot write; README says so.
- Content detection of files without a plan extension is unchanged (whole file up to the 64 MiB limit; version 1's 4 KiB sniff is dropped: it would stop detecting PostgreSQL plans over 4 KiB).
- getRaw answers 409 "plan not loaded" when e.Plan is nil, for raw bytes and ?as=text alike.
- README, folder paragraph: "Symbolic links inside a folder, and companion .sql files that are links, are skipped; a file named on the command line is read even when it is a link."
- [ ] Step 1: tests, folders in t.TempDir(), links made with os.Symlink (skip on Windows when it fails with a privilege error): TestFolderSkipsLinkedPlan (x.sqlplan linking to a valid plan outside: not listed), TestFolderSkipsLinkedCompanion (q.sql linking to a file holding "SECRET", beside a real q.sqlplan: the plan loads, no statement text and no CompanionText contains SECRET), TestWatchSkipsLink (same as the first, through two Poll calls), TestReloadRefusesLinkReplacement (a loaded folder entry whose file is then replaced by a link to a file outside: Reload leaves the entry with an error, its Raw does not hold the outside bytes), TestOpenRegularRefusesSwap (OpenRegular on a path that is a link: error; on a regular file: opens), TestRawRefusedForFailedParse (a .sqlplan holding "SECRET": GET raw answers 409 and the body lacks SECRET, same with ?as=text), TestCommandLineLinkAllowed (AddFile on a link to a valid plan loads it), TestLoadEngineSkipsLinkedCompanion (textout, plan named directly with a linked .sql beside it: no SECRET in the result).
- [ ] Step 2: `go test ./internal/server ./internal/textout -run '^(TestFolderSkips|TestWatchSkipsLink|TestReloadRefusesLinkReplacement|TestOpenRegularRefusesSwap|TestRawRefusedForFailedParse|TestCommandLineLinkAllowed|TestLoadEngineSkipsLinkedCompanion)' -v -skip '^TestE2E$'`: build failure on OpenRegular first; once it exists as a stub returning os.Open(path), 8 tests of which TestCommandLineLinkAllowed passes and 7 fail.
- [ ] Step 3-5: implement, 8 pass, break each guard (os.Open instead of OpenRegular at each call site in turn, the SameFile comparison, the 409) and see the right test fail; commit.

### Task 6: The token stays off command lines

Files: internal/server/browser.go, cmd/sql-plan-analyzer/main.go, internal/server/browser_test.go (new), README.md.

Interfaces:
- `var launcher = browserCommand` (package variable, tests replace it); `func OpenBrowser(url string) (name string, cleanup func(), err error)`: makes a directory with os.MkdirTemp("", "sql-plan-analyzer-") (mode 0700), writes open.html in it with mode 0600 holding `<!doctype html><meta http-equiv="refresh" content="0; url=URL"><a href="URL">Open sql-plan-analyzer</a>` (URL escaped with html.EscapeString), and runs launcher with that file's path in place of the URL. No argument passed to the launcher contains the token. cleanup removes the directory; main defers it to server shutdown (no timer: the browser may start late, and a file left by a killed process holds the token of a dead server). It is safe to call twice.
- The URL printed on stdout is unchanged. README: on a shared machine any account can reach the port and the token is the only barrier, so do not share the printed URL; the browser is opened through a private file so the token does not appear in the process list; with a browser that cannot read the system temporary directory (Firefox installed as a snap on Ubuntu has its own /tmp), the page shows a missing file and the printed URL is the way in.
- [ ] Step 1: TestOpenBrowserKeepsTokenOffArgv (the fake launcher records its arguments; none contains the token; one of them is the path of an existing file named open.html, whatever the platform's argument shape), TestOpenBrowserFileIsPrivate (file 0600 and directory 0700; skipped on Windows), TestOpenBrowserFileRedirects (content holds the escaped URL), TestOpenBrowserCleanup (directory gone after cleanup; a second call does not panic).
- [ ] Step 2: `go test ./internal/server -run '^TestOpenBrowser' -v`: build failure (launcher, new signature).
- [ ] Step 3-5: implement, 4 pass, break (URL to the launcher again; 0644) and see the right test fail; build and run `go run ./cmd/sql-plan-analyzer testdata/plans/sqlserver/corpus/<any>.sqlplan` once on this Linux desktop to check the browser opens the page, then stop it; commit.

### Task 7: A self time the counters do not support is not shown as measured

Files: plan/sqlserver/selftime.go; plan/sqlserver/selftime_test.go.

- In selfPerThread, the children's contributions are collected through contribution, which walks through operators without counters (pass-through) and batch zones. When any operator whose value would be subtracted has counters (Threads not empty) but no value for the key on any thread, the subtraction is unknown: selfPerThread reports it (a second return value), and computeSelfTimes leaves SelfElapsedMs (for the elapsed key) or SelfCPUMs (for the CPU key) nil. No statement flag changes: CountersInconsistent keeps its spec 8.1.2 meaning, and the page and text already show a nil self time as not available.
- [ ] Step 1: TestSelfTimeChildWithoutTime: an actual plan, Sort with one thread ActualElapsedms="1000" ActualCPUms="1000" over a Table Scan with a thread holding ActualRows but no time attribute: Sort SelfElapsedMs and SelfCPUMs nil, CountersInconsistent false. TestSelfTimeThroughPassThrough: the same with a Compute Scalar without RunTimeInformation between them: same result. TestSelfTimeChildWithTimeUnchanged: scan with ActualElapsedms="400" ActualCPUms="400": Sort self 600 and 600.
- [ ] Step 2: `go test ./plan/sqlserver -run '^TestSelfTime(ChildWithoutTime|ThroughPassThrough|ChildWithTimeUnchanged)$' -v`: 3 tests, the first two fail.
- [ ] Step 3-5: implement; `go test ./...` green with the reference tests unchanged (no corpus plan has this shape: if one changes, stop and report which); break and see the two tests fail; commit.

### Task 8: Server timeouts and JSON errors

Files: internal/server/server.go (Serve, writeJSON); tests server_test.go.

- http.Server gets IdleTimeout: 120 * time.Second, built in `func (s *Server) httpServer() *http.Server` that Serve uses. No ReadTimeout or WriteTimeout (the events stream is long-lived).
- writeJSON encodes into a bytes.Buffer first; on an encoding error it answers 500 "internal error: cannot encode the response", never a 200 with a cut body.
- [ ] Step 1: TestIdleTimeoutSet (httpServer().IdleTimeout == 120 s), TestWriteJSONEncodeError (a value holding math.NaN(): status 500, body names the error).
- [ ] Step 2: `go test ./internal/server -run '^(TestIdleTimeoutSet|TestWriteJSONEncodeError)$' -v`: build failure on httpServer.
- [ ] Step 3-5: implement, 2 pass, break each, commit.

### Task 9: Documentation and release notes

Files: README.md, docs/SPEC.md, CHANGELOG.md.

- README, security section, an admonition written `> [!WARNING]` (no bold, no em dash): "Plan files are untrusted input. The tool refuses plans over its limits (64 MiB, 1,000,000 XML elements, 2,000,000 attributes, nesting depth 2,048, 20,000 statements, 20,000 operators in a statement) and skips symbolic links in folders, but on a shared machine any account can reach the local port: keep the printed URL to yourself."
- SPEC 11.3: replace the memory reasoning ("about 8.5 times the file size") by the limits of tasks 1 and 4 and the five measurements of Task 1 Step 6 and the companion limit (copy them from that task's report in .superpowers/sdd); the browser opened through a 0600 file. SPEC 11.2: links in folders and linked companions skipped, command-line links read. SPEC 8.1.1: an operator whose subtracted child has counters without the value gets no self value. SPEC 9.8: the companion scan budget. Wherever the spec describes predicate formatting: the 64 KiB and 32-level bounds.
- CHANGELOG 1.0.1: one sentence per task.
- [ ] Commit.
