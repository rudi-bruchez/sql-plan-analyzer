# sql-plan-analyzer 1.0.1 Implementation Plan

> For agentic workers: REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

Goal: close the harm findings of the review of 6 December 2026. An untrusted plan, a plan folder or another account on the machine must not be able to take the machine's memory, crash the tool, read files outside the folder, or obtain the token. Passes measured slow on crafted plans are made linear or given a budget.

Architecture: three layers, the first one carrying the guarantee.
1. A memory ceiling for the whole process: a watchdog goroutine reads the heap size from runtime/metrics every 50 ms and, past `MemoryCeiling` (3 GiB), stops the process with a message naming the plan being loaded. It protects the machine against every memory multiplier, including any no reviewer has found yet. Two panels found new multipliers each time, so the guarantee cannot rest on enumerating them.
2. Size limits in the XML tree builder and in the plan builder, so a plan cannot hold more than a legitimate large plan does, and so recursive passes cannot overflow the stack (depth).
3. Inside those limits, the passes measured slow on crafted plans are made linear or given a work budget (listed in Task 4), and the registry keeps running totals and counts parsed weight.

Folder reads stop following links, at the open itself. The browser is opened on a private local file instead of a URL carrying the token.

Version 3 of this plan. Version 1 relied on the tree limits alone; its panel measured passes and memory multipliers the limits do not count. Version 2 fixed those; its panel measured more of them (cursor operations multiplying attributes 12,000 times, the join tab's instance naming cubic, whole-plan JSON at 1.3 KB per operator), which is why layer 1 exists. Time is not under a ceiling: a crafted plan can still make one load slow (each pass measured above 10 s is fixed), and the user can stop the tool.

Tech stack: Go 1.27 standard library only, as in 1.0.

Spec: docs/SPEC.md.

## Global Constraints

- No new dependency, Go or npm.
- Every new limit or budget is a named exported constant with a comment giving its reason and the corpus maximum it was sized against. Corpus: the 128 files ending .sqlplan, .sqplan or .xml under testdata/plans/sqlserver. Measured 6 December 2026: at most 7,872 elements and 21,533 attributes in a file, 28,024 elements plus attributes, 20 attributes on one element, XML depth 93, 42 statements in a file, 125 RelOp in a file and in a statement, 95 columns in an OutputList, 3,999 characters in an attribute value.
- A plan refused by a limit gets an error naming the limit and its value, like the 64 MiB refusal ("plan over the 2048 nesting depth limit, refused"), wrapping `sqlserver.ErrLimit`.
- Output changes only in the cases each task states: a predicate over 64 KiB shown unformatted; predicate indentation stopping at 32 parenthesis levels; companion matching or the join tab giving up past their budgets; a companion over 16 MiB refused; the self time of Task 8's operators not available. Any other change of output on a corpus plan is a defect: the reference tests against extract.py stay green without editing an expected file.
- Every new test is named `TestHarm<Something>`, so the filters given below match only this plan's tests.
- Memory: run every test, binary or crafted input that could use more than a few hundred MB under `systemd-run --user --scope -p MemoryMax=3G -p MemorySwapMax=0 -- <command>`. On 6 December 2026 an unbounded test plan made the kernel OOM killer take the user's terminal. Generated inputs are built in memory or in t.TempDir() (or the scratch directory for Step-6-style measurements), never committed, and stay under 70 MB.
- A test whose new identifiers do not exist yet fails to compile: that build failure, naming the identifier, is the expected red. Counts of failing tests are given only where the code compiles.
- Out of scope, written in the README by Task 10: requests carrying the token (only the user's browser has it), so authenticated requests are not limited in concurrency; a folder whose parent another account can write; hard links (Linux fs.protected_hardlinks); time (a crafted plan can make a load slow; the measured cases are fixed).
- Commit messages: a body in prose explaining why, no attribution trailer of any kind.

## Review Focus

1. A legitimate large plan refused, or a legitimate load stopped by the ceiling: a 50 MB actual plan saved from SSMS must load (Task 1 Step 6 builds a synthetic one from corpus plans and measures it).
2. A crafted plan whose cost moves to a pass nothing bounds: the ceiling stops it cleanly; the test is that the process exits with the message, never that the machine swaps.
3. Many crafted plans held at once (a folder of small ones).
4. A link or swap that walks past the folder check: a link, a file swapped for a link or a FIFO between check and open, the reload path, a companion .sql that is a link, the folder itself replaced.
5. Non-finite numbers, from the file or from arithmetic, reaching JSON or text.

---

### Task 1: The memory ceiling

Files: internal/memguard/memguard.go (new package), internal/memguard/memguard_test.go, cmd/sql-plan-analyzer/main.go, internal/server/registry.go (Registry.parse), internal/textout/load.go (LoadBytes).

Interfaces, produced:
- `const MemoryCeiling = 3 << 30`: above what Task 5's held cap can reach (4,000,000 items at the 300 to 500 bytes per item measured) plus one parse, and about five times the 550 MB the spec measured for a legitimate 64 MiB plan.
- `func Start(ceiling uint64, exit func(msg string)) (stop func())`: starts the watchdog goroutine. Every 50 ms it reads "/memory/classes/heap/objects:bytes" with runtime/metrics; past ceiling it calls exit once with "memory ceiling of 3 GiB passed while " + Current() + ": the plan is refused and the tool stops". It also calls debug.SetMemoryLimit(ceiling * 3 / 4), so the garbage collector works harder before the ceiling.
- `func Loading(name string) (done func())` and `func Current() string`: what is being loaded ("loading plan x.sqlplan"), or "processing" when nothing is. Registry.parse and textout.LoadBytes call Loading around the parse.
- main starts it before anything else with an exit function that prints the message to stderr and calls os.Exit(3). Server and -format modes alike.

- [ ] Step 1: TestHarmCeilingStops: Start with a ceiling of 64 MiB and an exit function writing to a channel; allocate and keep 128 MiB in 1 MiB slices; the channel receives a message containing "64 MiB" and the name given to Loading within 1 s. TestHarmCeilingQuiet: same with a 1 GiB ceiling and 16 MiB allocated: nothing received in 500 ms. TestHarmCeilingProcess: build the binary (go build into t.TempDir()), run it with `-format text` on a crafted plan (one StmtCursor with 5,000 attributes and 5,000 Operation children, built in the test; it measured 2.8 GB on the 1.0 code) with env `SPA_MEMORY_CEILING_MB=256` (the only way to set the ceiling, for tests: main reads it and otherwise uses MemoryCeiling): exit status 3, stderr contains "memory ceiling" and the file name, and the run takes under 30 s. Run this one only after Task 2 if Task 2's cursor fix makes the input too cheap: then use a 30 MB predicate plan instead and say so.
- [ ] Step 2: `go test ./internal/memguard ./cmd/... -run '^TestHarmCeiling' -v` in the scope: build failure (package or Start missing).
- [ ] Step 3: implement.
- [ ] Step 4: same command: 3 tests pass.
- [ ] Step 5: break: never call exit; read the wrong metric (a constant 0); and see the right tests fail. Print the mutated line with grep -n first. Reporting that a break did not fail its test is the expected kind of finding, not a failure of the task.
- [ ] Step 6: measure the corpus is unaffected: `go test ./...` green. Then build a legitimate 50 MB plan by concatenating the Statements of corpus actual plans into one Batch until the file passes 50 MB, and run `-format text` and `-format json` under `/usr/bin/time -f '%e s %M KB'`: both must succeed; write the RSS in the report. If the ceiling stops either, stop and report: the ceiling is too low for a legitimate plan.
- [ ] Step 7: commit.

### Task 2: Limits in the XML tree builder and the plan builder

Files: plan/sqlserver/decode.go (constants), plan/sqlserver/parse.go (parseTree, Read, builder.statement, builder.relOp, statementAttributes), plan/model.go (one field); tests plan/sqlserver/limits_test.go (new, package sqlserver).

Interfaces, produced:
- In decode.go next to MaxPlanBytes: `MaxElements = 2_000_000`, `MaxAttributes = 3_000_000` (total in the file; a legitimate 64 MiB plan at the densest corpus density, 34 bytes per element, has about 1,970,000 elements), `MaxAttributeValue = 4 << 20` bytes (one attribute's value; corpus maximum 3,999; a 60 MB StatementText measured minutes and 2.4 GB in companion matching), `MaxDepth = 1024` (XML nesting levels, about 500 nested operators; corpus 93, 42 nested RelOp), `MaxOperators = 50_000` (RelOp elements in the file; corpus 125, and a legitimate 64 MiB plan holds about 6,400 at the corpus's 10 KB per operator), `MaxStatements = 20_000` (statements of the model), `MaxOperatorsPerStatement = 20_000` (nodes of one model statement); `var ErrLimit = errors.New("plan over a size limit")`.
- parseTree counts elements, attributes, depth and RelOp elements and checks each attribute value's length as it reads, and stops at the first limit passed without building the rest.
- The builder counts statements where b.statement creates them (each CursorPlan Operation is one) and nodes where b.relOp creates them, per statement; past a limit it returns an error wrapping ErrLimit that Read returns. Counting in the builder, not by element names, means an empty `<StmtSimple/>` among RelOp elements resets nothing.
- statementAttributes of a StmtCursor is computed once and the same slice is shared by the statements of its operations (today each operation copies all the cursor's attributes: 5,000 attributes times 5,000 operations measured 2.8 GB for a 239 KB file).
- plan.Plan gets `XMLItems int64 \`json:"-"\``: elements plus attributes read, set by Read. Task 5 uses it.

- [ ] Step 1: limits_test.go. Helper `showplan(body string) []byte` wraps body in `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.564" Build="16.0.4265.3"><BatchSequence><Batch><Statements>` ... `</Statements></Batch></BatchSequence></ShowPlanXML>`; `stmt(inner string) string` gives `<StmtSimple StatementText="SELECT 1" StatementId="1"><QueryPlan>` + inner + `</QueryPlan></StmtSimple>`. Inputs built in memory. Tests:
  - TestHarmLimitDepth: one stmt holding 1,100 nested `<a>`: errors.Is(err, ErrLimit), message contains "1024".
  - TestHarmLimitDepthAllowsDeepOperators: one stmt holding 400 nested Compute Scalar RelOp, each `<RelOp NodeId="i" PhysicalOp="Compute Scalar" LogicalOp="Compute Scalar" EstimateRows="1"><RunTimeInformation><RunTimeCountersPerThread Thread="0" ActualRows="1" ActualExecutions="1" ActualElapsedms="1" ActualCPUms="1"/></RunTimeInformation><ComputeScalar>` ... `</ComputeScalar></RelOp>`: Read succeeds with 400 nodes.
  - TestHarmLimitElements: one stmt holding 2,000,000 `<a/>`: ErrLimit, message contains "2000000".
  - TestHarmLimitAttributes: one stmt holding one `<a` element with 3,000,001 attributes `a0="" a1="" ...`: ErrLimit, "3000000". TestHarmLimitAttributeValue: a StmtSimple whose StatementText is 4 MiB + 1 bytes: ErrLimit, "4194304" or "4 MiB".
  - TestHarmLimitOperators: three stmts of 19,000 sibling Table Scan RelOp (`<RelOp NodeId="i" PhysicalOp="Table Scan" LogicalOp="Table Scan" EstimateRows="1"/>`) under one Concatenation each: 57,003 RelOp, ErrLimit, "50000".
  - TestHarmLimitStatements: 20,001 `<StmtSimple StatementText="SELECT 1"/>`: ErrLimit, "20000". And one `<StmtCursor StatementText="x"><CursorPlan>` holding 20,001 `<Operation OperationType="FetchQuery"/>`: ErrLimit too.
  - TestHarmLimitOperatorsPerStatement: one stmt with 20,001 sibling Table Scan RelOp under one Concatenation: ErrLimit, "20000"; the same 20,001 split by an empty `<StmtSimple/>` placed among them: still ErrLimit; two stmts of 15,000 each: Read succeeds.
  - TestHarmCursorAttributesShared: a StmtCursor with 100 attributes and 1,000 Operation children: Read succeeds, every operation statement's Attributes has the same backing array as the first (compare &s[0]), and TotalAlloc during Read is under 32 MiB.
  - TestHarmLimitsAllowCorpus: walk testdata/plans/sqlserver for files ending .sqlplan, .sqplan or .xml (case-insensitive); fail unless exactly 128; each Reads without any error.
  - TestHarmXMLItemsCounted: for each corpus plan, XMLItems equals elements plus attributes counted with encoding/xml in the test.
- [ ] Step 2: `go test ./plan/sqlserver -run '^TestHarm' -v` in the scope: build failure on ErrLimit or XMLItems.
- [ ] Step 3: implement.
- [ ] Step 4: same command: 11 tests pass. Any other count means the filter or the tests are wrong.
- [ ] Step 5: break each of the eight checks and the sharing in turn, see the matching test fail.
- [ ] Step 6: build once (`go build -o <scratch>/spa ./cmd/sql-plan-analyzer`), write each case to a file in the scratch directory, run `/usr/bin/time -f '%e s %M KB' <scratch>/spa -format text <file> > /dev/null` then `-format json` in the scope, and check exit status 0 (a refusal measures nothing: reshape under the limits). Cases: (a) one statement of 20,000 operators flat under a Concatenation, two threads of counters each; (b) one statement of 480 nested operators with counters; (c) 2 statements of 19,000 operators each plus one of 11,000; (h) 2 statements each a spine of 480 nested batch mode operators with per-thread counters and 19 leaf children per spine operator (about 9,600 operators each), the shape measured at 6.6 s per statement at depth 1,000; (d) a file at the attribute limit; (e) at the element limit; (f) one statement whose StatementText is 4 MiB with a 16 MiB companion .sql beside it; (g) one statement whose 10,000 Table Scans of [T] are the leaves of a balanced tree of Nested Loops (19,999 operators); (i) one statement of 16,000 sibling Table Scans each of [T] under a distinct Schema of 2,000 characters. Write times and RSS in the report. Before Task 4 some of them will be slow or stopped by the ceiling: that is expected, the report records them, and Task 4 Step 6 runs them again.
- [ ] Step 7: `go test ./...` green; commit.

### Task 3: Numbers stay finite

Files: plan/sqlserver/parse.go (elem.num, elem.numPtr), plan/sqlserver/overview.go (parseNum), and the computations Step 3 finds; tests internal/textout/finite_test.go (new, package textout_test).

- A parsed number that is NaN or ±Inf, or of absolute value above `MaxNumber = 1e30`, is absent (num 0, numPtr and parseNum nil). A value with 0 < |v| < `MinNumber = 1e-30` is read as 0. Sums of at most MaxElements values stay below 1e37; a ratio of two accepted values is at most 1e60; products of two at most 1e60. Estimates and costs reach about 1e20 in the worst real plans seen, far below 1e30.
- [ ] Step 1: TestHarmNoNonFiniteInOutput: from testdata/plans/sqlserver/corpus/batch mode.sqlplan (actual plan with per-thread counters, QueryTimeStats, WaitStats and MemoryGrantInfo), variants replacing the value of every attribute whose value parses as a number, in every element: all "NaN"; all "1e308"; all "-1e308"; all "1e-300"; and two mixed variants: RunTimeCountersPerThread, WaitStats and MemoryGrantInfo at "1e29" with QueryTimeStats and RelOp at "2e-30", and the reverse. For each, textout.LoadBytes, then textout.JSON returns no error and textout.Text's output contains neither "NaN" nor "Inf".
- [ ] Step 2: `go test ./internal/textout -run '^TestHarm' -v` in the scope: 1 test, it fails (the reviewers measured "json: unsupported value: NaN" and 20 to 23 NaN or Inf strings in text output on such variants).
- [ ] Step 3: implement the parse change; rerun; for any NaN or Inf left, find the computation and make it finite; report each place changed.
- [ ] Step 4: green; break the parse guard and see the test fail; `go test ./...` green (no corpus value is outside the bounds: say so in the report after checking); commit.

### Task 4: Linear passes and work budgets

Files: plan/sqlserver/parse.go (computeOutputSources, outputSource), plan/analysis/overview.go (MarkStatistics), internal/server/text.go (batchText), internal/textout/json.go (JSON), plan/sqlserver/companion.go (ApplyCompanion, wholeOccurrence, normalized), plan/sqlserver/tabs.go (nameInstances, separated, instanceOf, produces, nestedLoops, subtree), plan/sqlserver/predicate.go (FormatPredicate, breakLines), plan/sqlserver/decode.go (constants), internal/textout/load.go and internal/server/registry.go (companion size); tests in the matching _test.go files.

What changes, each with the same results on the corpus:
- computeOutputSources: per node, one map from column to the children that output it, built from the children's OutputLists; outputSource looks columns up there. Linear in the total of OutputList entries (measured today: 26 s for 100 nested operators of 2,000 columns, 16.8 s for 200,000 columns over 10,000 children).
- MarkStatistics: one map per statement from table name to the largest TableCardinality, keyed by n.Object and by each suffix of n.Object following a "." (today's match is `n.Object == s.Table || strings.HasSuffix(n.Object, "."+s.Table)`).
- batchText: the UTF-16 offsets in one pass (the companion offsets are increasing), not utf16Len(text[:at[0]]) per statement.
- textout.JSON: writes the plan object with its statements encoded one at a time, so it never holds the whole document; the bytes are identical to today's on every corpus plan.
- ApplyCompanion: a scan budget `CompanionScanBudget = 256 << 20` bytes charged with what each strings.Index really scans (the offset of the match plus the needle's length, or the remaining length when there is no match), so a real script of thousands of statements matched in order spends about its own length once. Past it, remaining statements are CompanionNotFound and keep the plan's text. The charge for a search also includes the needle's length, and a statement text is at most MaxAttributeValue (Task 2), so one search costs at most 20 MiB.
- Companion size: `MaxCompanionBytes = 16 << 20`. registry.load and textout.LoadEngine read the companion with that limit and fail the entry with "companion file over the 16 MiB limit, refused" through their existing error paths; AddUpload's existing refusal names 16 MiB instead of 64. normalized.pos and normalized.end become []int32.
- The join tab (tabs.go): one per-statement budget `MaxJoinWork = 10_000_000` units, shared by nameInstances (a unit per class compared and per ancestor step in separated), instanceOf (a unit per candidate node), produces (a unit per column compared) and nestedLoops (a unit per node of subtree(inner) visited and per range expression or comparison examined). Past it: a reader starts its own class, a key resolves to no instance, a Nested Loops gets no edges. Also: nameInstances groups readers by key and lowered Object in one map, so a reader is compared only with classes of the same object (today each reader is compared by strings.EqualFold with every class of its key: 222 s for 16,000 scans of one table under distinct 2,000-character schemas); separated walks the two ancestor chains without building a map; instanceOf indexes readers by lowered table once per statement and tests "in scope's subtree" with pre-order and post-order numbers computed once; produces looks columns up in a per-node set of lowered unbracketed names built once.
- FormatPredicate: a raw string longer than `MaxFormattedPredicate = 64 << 10` bytes (corpus maximum 3,999) is returned unchanged before shortenNames; breakLines trims before a line break by truncating its own byte slice, never by copying what it wrote; indentation stops at 32 levels.

- [ ] Step 1: tests, inputs built in memory, each with a wall-clock bound measured with time.Since, generous for CI (the old code is at least five times slower on the same input):
  - TestHarmOutputSourcesWide (parse_test.go): 100 nested Compute Scalar RelOp each with the same OutputList of 2,000 columns: Read under 5 s (old: 26 s). TestHarmOutputSourcesUnchanged: every corpus plan's OutputSources equal those of the old function, kept as outputSourceSlow in the test file.
  - TestHarmMarkStatisticsManyRows (plan/analysis): 15,000 nodes and 35,000 statistics rows: under 2 s (old: 13 s); plus a hand-built statement where one row matches by suffix and one exactly: same flags as the old loop kept in the test.
  - TestHarmBatchTextManyStatements (internal/server): 20,000 statements of 100 characters: under 2 s (old: about 30 s); spans equal to the old computation kept in the test.
  - TestHarmJSONStreams (internal/textout): every corpus plan's JSON is byte-identical to json.NewEncoder output of the whole plan (the old way, in the test); and for a plan of 10 statements of 19,000 operators, TotalAlloc during JSON stays under the size of the output plus 64 MiB.
  - TestHarmCompanionBudget (companion_test.go): 10,000 statements SELECT 1 against a companion of 50,000 times "SELECT 1x ": under 3 s (old: 14 s), every statement NotFound. TestHarmCompanionLongScript: 5,000 distinct statements (SELECT n) and a companion holding them in order separated by ";\n": all 5,000 matched.  - TestHarmCompanionOverLimit: a companion of 16 MiB + 1 byte beside a plan, through textout.LoadEngine (t.TempDir()) and through AddUpload: an error whose message contains "16 MiB".
  - TestHarmJoinSameTable (tabs_test.go): a balanced tree of Nested Loops whose 8,192 leaves are Table Scans of [T] (16,383 RelOp): Read under 3 s (old: about 25 s). TestHarmJoinDistinctObjects: 8,000 sibling Table Scans of [T] under a Concatenation, each with a distinct Schema of 2,000 characters: Read under 3 s (old: 33 s). TestHarmJoinKeys: a Hash Match with 20,000 ColumnReference in each of HashKeysBuild and HashKeysProbe referencing [A] and [B], over two Table Scans of [A] and [B] each with an OutputList of 20,000 columns: under 3 s (old: about 47 s, from 4.7 s measured at 2,000 keys). TestHarmJoinNestedLoopsChain: 600 nested Nested Loops, each with an OuterReferences column, over one Index Seek with 40,000 range expressions: under 3 s (old: 15.8 s). TestHarmJoinUnchanged: every corpus plan's Joins tab equal to the one computed with the old functions kept in the test file.
  - TestHarmFormatPredicateLong: a 1 MiB predicate comes back byte for byte; TotalAlloc under 4 MiB.
  - TestHarmBreakLinesAllocates: a 60 KiB predicate of 7,500 "a=1 AND " terms: TotalAlloc under 2 MiB (the copying version allocates hundreds of MB).
  - TestHarmBreakLinesIndentCapped: 40 "(" then "a=1 AND b=2" then 40 ")": no line has more than 66 leading spaces.
- [ ] Step 2: `go test ./plan/... ./internal/server ./internal/textout -run '^TestHarm(OutputSources|MarkStatistics|BatchText|JSONStreams|Companion|Join|FormatPredicate|BreakLines)' -v -skip '^TestE2E$'` in the scope: build failure on the new constants first; once they exist, 16 tests, of which TestHarmOutputSourcesUnchanged, TestHarmJoinUnchanged and TestHarmCompanionLongScript pass and 13 fail (TestHarmJSONStreams fails on its allocation half).
- [ ] Step 3: implement, one commit per pass.
- [ ] Step 4: same command, 16 pass; `go test ./...` green, reference tests unchanged.
- [ ] Step 5: break each fix (restore the old loop or copy, budgets to infinity, the predicate guard after shortenNames, the companion charge as the remaining length) and see its own test fail.
- [ ] Step 6: rerun Task 2 Step 6's nine cases: each under 10 s and 1.5 GB, or report it.

### Task 5: The registry keeps running totals, counts parsed weight, parses one plan at a time

Files: internal/server/registry.go; tests internal/server/registry_test.go.

- The held totals (bytes and items) are running sums updated wherever an entry is loaded, unloaded, reloaded or removed; heldLocked no longer walks every entry (measured quadratic: 3.7 s to add a folder of 16,000 small plans, 58 % in heldLocked). Watcher.Poll stays linear in the folder size.
- `MaxHeldItems = 4_000_000` (253 bytes per item measured, so about 1 GB; a real plan held at the 128 MiB byte cap weighs about as much): the sum of Plan.XMLItems over loaded entries may not exceed it, checked where MaxHeldBytes is (addPath, AddUpload, Reload, fitsLocked); an entry over it is stored NotLoaded exactly as an entry over the byte cap (same overCap return). A PostgreSQL plan has XMLItems 0.
- A package-level semaphore of one (`chan struct{}`, capacity 1) around the call to loadBytes in Registry.parse, where `var loadBytes = textout.LoadBytes`: one parse at a time whatever the route, so peak memory is the held totals plus one parse. Requests wait.
- [ ] Step 1: TestHarmHeldTotalsLinear: a t.TempDir() folder of 32,000 copies of a minimal valid plan (made before the clock starts): AddFolder under 5 s (old: about 14 s), then one Poll under 3 s; after removing one entry and reloading another, the running totals equal a fresh walk. TestHarmHeldItemsCap: three generated plans of 1,500,000 items each (one stmt of 750,000 `<a b=""/>`) in a folder: AddFolder loads two and stores the third NotLoaded. TestHarmParseSerialized: the test wraps loadBytes to record the maximum number of concurrent calls; five concurrent AddUpload calls: maximum 1.
- [ ] Step 2: `go test ./internal/server -run '^TestHarm(HeldTotalsLinear|HeldItemsCap|ParseSerialized)$' -v` in the scope: build failure (MaxHeldItems, loadBytes).
- [ ] Step 3-5: implement, 3 pass, break each (walk again, remove the items check, remove the semaphore) and see its test fail, `go test ./...` green, commit.

### Task 6: Folders do not follow links; failed entries serve nothing

Files: internal/textout/load.go (OpenRegular, LoadEngine), internal/textout/open_unix.go and open_other.go (new, build tags), internal/server/registry.go (AddFolder, load, Reload), internal/server/watch.go (Poll), internal/server/server.go (getRaw), README.md; tests registry_test.go, watch_test.go, server_test.go, internal/textout/load_test.go.

- `func OpenRegular(path string) (*os.File, error)` in internal/textout: `lstat` (a package variable set to os.Lstat, so tests can simulate a swap) must report a regular file; then open with `openNoBlock(path)` (O_RDONLY|O_NONBLOCK on Unix in open_unix.go, os.Open elsewhere, so a FIFO swapped in cannot block the watcher); then f.Stat and os.SameFile with the lstat result, else close and return an error "not a regular file". A file swapped for a link or FIFO after lstat is refused at the open.
- Every read of a file found in a folder (AddFolder, Watcher.Poll, Registry.Reload and load for an entry whose Folder is set) and of a companion .sql (registry.load, textout.LoadEngine) goes through OpenRegular plus the existing size limits. A file named on the command line (AddFile, Load of its argument) is opened with os.Open: the user named it. A directory entry that is a link is skipped, as cmd's expand already does: the os.Stat that gates entries in AddFolder and Watcher.Poll today becomes the entry's lstat type, and the content sniff of a file without a plan extension also reads through OpenRegular. Reload of a command-line entry may follow a link: the user named that path.
- The folder itself: AddFolder keeps the folder's lstat FileInfo; before reading any of its files (Poll, Reload), the folder is lstat'ed again and compared with os.SameFile; a folder replaced is treated as missing and its entries marked missing.
- Content detection of files without a plan extension is unchanged.
- getRaw answers 409 "plan not loaded" when e.Plan is nil, for raw bytes and ?as=text alike.
- README, folder paragraph: "Symbolic links inside a folder, and companion .sql files that are links, are skipped; a file named on the command line is read even when it is a link."
- [ ] Step 1: tests, in t.TempDir(), links by os.Symlink (skipped on Windows when it fails for privilege): TestHarmFolderSkipsLinkedPlan (x.sqlplan linking to a valid plan outside: not listed); TestHarmFolderSkipsLinkedCompanion (q.sql linking to a file holding "SECRET" beside a real q.sqlplan: the plan loads, no text holds SECRET); TestHarmWatchSkipsLink (two Poll calls, link not listed); TestHarmReloadRefusesLinkReplacement (a loaded folder entry's file replaced by a link to a file outside: Reload leaves an error, Raw lacks the outside bytes); TestHarmOpenRegularSwap (lstat replaced to return the FileInfo of a regular file while the path is a link to another file: error; while the path is a FIFO made with syscall.Mkfifo, Unix only: error within 1 s, no block); TestHarmFolderReplacedByLink (after AddFolder the folder is renamed and a link to another folder holding a SECRET plan takes its place: Poll and Reload read nothing from it); TestHarmRawRefusedForFailedParse (a .sqlplan holding "SECRET": GET raw answers 409 and lacks SECRET, also with ?as=text); TestHarmCommandLineLinkAllowed (AddFile on a link to a valid plan loads it); TestHarmLoadEngineSkipsLinkedCompanion (textout, plan named directly, linked .sql beside it: no SECRET in the result).
- [ ] Step 2: `go test ./internal/server ./internal/textout -run '^TestHarm(Folder|Watch|Reload|OpenRegular|Raw|CommandLine|LoadEngine)' -v -skip '^TestE2E$'`: build failure on OpenRegular first; with OpenRegular stubbed as os.Open, 9 tests of which TestHarmCommandLineLinkAllowed passes and 8 fail.
- [ ] Step 3-5: implement, 9 pass; break each guard (os.Open instead of OpenRegular at each call site in turn, the SameFile comparison, O_NONBLOCK, the folder comparison, the 409) and see the right test fail; commit.

### Task 7: The token stays off command lines

Files: internal/server/browser.go, cmd/sql-plan-analyzer/main.go, internal/server/browser_test.go (new), README.md.

- `var launcher = browserCommand` (tests replace it); `func OpenBrowser(url string) (name string, cleanup func(), err error)`: os.MkdirTemp("", "sql-plan-analyzer-") (0700), open.html in it with mode 0600 holding `<!doctype html><meta http-equiv="refresh" content="0; url=URL"><a href="URL">Open sql-plan-analyzer</a>` (URL through html.EscapeString), then launcher on the file's path instead of the URL. No launcher argument contains the token. cleanup removes the directory; main defers it to server shutdown (no timer: a browser may start late, and a file left by a killed process holds the token of a dead server). Safe to call twice.
- The URL printed on stdout is unchanged. README: on a shared machine any account can reach the port and the token is the only barrier, so do not share the printed URL; the browser is opened through a private file so the token stays out of the process list; a browser that cannot read the system temporary directory (Firefox installed as a snap on Ubuntu) shows a missing file, and the printed URL is the way in.
- [ ] Step 1: TestHarmOpenBrowserKeepsTokenOffArgv (fake launcher records its arguments: none contains the token, one is the path of an existing open.html, whatever the platform's argument shape); TestHarmOpenBrowserFileIsPrivate (0600 and 0700; skipped on Windows); TestHarmOpenBrowserFileRedirects (content holds the escaped URL); TestHarmOpenBrowserCleanup (directory gone; second call does not panic).
- [ ] Step 2: `go test ./internal/server -run '^TestHarmOpenBrowser' -v`: build failure (launcher, signature).
- [ ] Step 3-5: implement, 4 pass, break (URL to the launcher; 0644) and see the right test fail; run the binary once on a corpus plan on this Linux desktop to see the page open, then stop it; commit.

### Task 8: A self time the counters do not support is not shown as measured

Files: plan/sqlserver/selftime.go; plan/sqlserver/selftime_test.go.

- contribution walks through operators without counters and batch zones and adds the values of the operators it reaches. When an operator it would add has counters (Threads not empty) but lacks the value for the key on any of its threads, the amount is unknown: contribution reports it (a second return value) up to its callers. selfPerThread then reports unknown and computeSelfTimes leaves SelfElapsedMs (elapsed key) or SelfCPUMs (CPU key) nil; for an exchange, UnexplainedExchangeWaitMs stays nil. No statement flag changes: CountersInconsistent keeps its spec 8.1.2 meaning, and a nil self time already shows as not available.
- [ ] Step 1: TestHarmSelfTimeChildWithoutTime: actual plan, Sort with one thread ActualElapsedms="1000" ActualCPUms="1000" over a Table Scan whose thread has ActualRows but no time: Sort SelfElapsedMs and SelfCPUMs nil, CountersInconsistent false. TestHarmSelfTimeThroughPassThrough: a Compute Scalar without RunTimeInformation between them: same. TestHarmSelfTimePartialThreads: a parallel plan whose child has the time on thread 1 and not on thread 2: parent self elapsed nil. TestHarmSelfTimeExchangeWait: a Gather Streams over a child without time: UnexplainedExchangeWaitMs nil. TestHarmSelfTimeUnchanged: scan with ActualElapsedms="400" ActualCPUms="400": Sort self 600 and 600.
- [ ] Step 2: `go test ./plan/sqlserver -run '^TestHarmSelfTime' -v`: 5 tests, the first four fail.
- [ ] Step 3-5: implement; `go test ./...` green with the reference tests unchanged (no corpus plan has this shape: if one changes, stop and report which); break and see the four tests fail; commit.

### Task 9: Server timeouts and JSON errors

Files: internal/server/server.go (Serve, writeJSON); tests server_test.go.

- http.Server gets IdleTimeout: 120 * time.Second, built in `func (s *Server) httpServer() *http.Server` that Serve uses. No ReadTimeout or WriteTimeout (the events stream is long-lived).
- writeJSON encodes into a bytes.Buffer first; on an encoding error it answers 500 with exactly "internal error: cannot encode the response", and logs the encoder's error to stderr only.
- [ ] Step 1: TestHarmIdleTimeoutSet; TestHarmWriteJSONEncodeError (a value holding math.NaN(): status 500, body exactly the fixed message).
- [ ] Step 2: `go test ./internal/server -run '^TestHarm(IdleTimeoutSet|WriteJSONEncodeError)$' -v`: build failure on httpServer.
- [ ] Step 3-5: implement, 2 pass, break each, commit.

### Task 10: Documentation and release notes

Files: README.md, docs/SPEC.md, CHANGELOG.md.

- README, security section: `> [!WARNING]` admonition (no bold, no em dash): "Plan files are untrusted input. The tool refuses plans over its limits (64 MiB, 2,000,000 XML elements, 3,000,000 attributes, 4 MiB in one attribute, nesting depth 1,024, 50,000 operators, 20,000 statements, 20,000 operators in a statement, a 16 MiB companion), stops itself past 3 GiB of memory rather than let a crafted plan take the machine's, and skips symbolic links in folders. On a shared machine any account can reach the local port: keep the printed URL to yourself." Then one paragraph listing what is out of scope, from the Global Constraints.
- SPEC 11.3: replace the memory reasoning ("about 8.5 times the file size") by the ceiling, the limits of tasks 2 and 5, and the measurements of Task 1 Step 6 and Task 4 Step 6 (from the reports in .superpowers/sdd); the browser opened through a 0600 file. SPEC 11.2: links in folders and linked companions skipped, command-line links read. SPEC 8.1.1: an operator whose subtracted child lacks the value gets no self value. SPEC 9.8: the companion limits and budget. The join tab section: its budget. Wherever the spec describes predicate formatting: the 64 KiB and 32-level bounds.
- CHANGELOG 1.0.1: one sentence per task.
- [ ] Commit.
