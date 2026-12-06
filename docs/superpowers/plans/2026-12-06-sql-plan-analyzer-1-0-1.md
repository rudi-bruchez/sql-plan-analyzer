# sql-plan-analyzer 1.0.1 Implementation Plan

> For agentic workers: REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

Goal: close the harm findings of the review of 6 December 2026 so that an untrusted plan, a plan folder or another account on the machine cannot exhaust memory, crash the tool, read files outside the folder, or obtain the token.

Architecture: bounds at the one place every plan passes through (the XML tree builder of plan/sqlserver), so that every later pass, quadratic or recursive, runs on a bounded tree; no algorithm is rewritten. Folder reads stop following links. The browser is opened on a private local file instead of a URL carrying the token.

Tech stack: Go 1.27 standard library only, as in 1.0.

Spec: docs/SPEC.md. Findings: .superpowers/reviews/2026-12-06/synthese.md in the worktree sql-plan-analyzer-v1 (not in this branch; the plan restates what each task needs).

## Global Constraints

- No new dependency, Go or npm.
- Every limit is a named exported constant with a comment giving its reason and the corpus maximum it was sized against (corpus of 128 plans, 6 December 2026: at most 7,872 elements, depth 93, 125 RelOp elements, RelOp nesting 42).
- A refused plan gets an error message naming the limit and its value, the way the 64 MiB refusal does today ("plan over the N element limit, refused").
- Nothing the page shows changes, except the self time that task 5 turns into "not available".
- Spec text changed by this plan: 11.3 (browser opening, memory estimate), 11.2 (links in folders). Task 7 writes those amendments.
- Commit messages: a body in prose explaining why, no attribution trailer of any kind.
- Run every test or binary that could use memory under `systemd-run --user --scope -p MemoryMax=3G -p MemorySwapMax=0 -- <command>`: on 6 December 2026 an unbounded test plan made the kernel OOM killer take the user's terminal.

## Review Focus

1. A legitimate large plan (thousands of operators, deep nesting from views and nested loops) refused by a limit set too tight: the limits sit far above the corpus maxima above, and a test loads every corpus plan.
2. A crafted plan whose cost moves to a pass the limits do not bound: a long predicate string (one attribute, no elements), many statements, many attributes on one element.
3. A link that walks past the folder check: a link to a directory, a link to a file in the same folder, a link named .sql beside a real plan, a plan named on the command line that is itself a link (the user named it: allowed).
4. The browser file left behind with the token in it, or readable by another account, on Linux, macOS and Windows.
5. An entry whose parse failed still serving bytes through any route (raw, text, statements).

---

### Task 1: Limits in the XML tree builder

Files: modify plan/sqlserver/parse.go (parseTree, Read), plan/sqlserver/decode.go (constants); test plan/sqlserver/limits_test.go (new).

Interfaces:
- Produces: `const MaxElements = 1_000_000`, `const MaxDepth = 256`, `const MaxOperators = 20_000` in plan/sqlserver/decode.go, next to MaxPlanBytes; `var ErrLimit = errors.New("plan over a size limit")`, wrapped by every refusal of this task.
- parseTree counts elements as it reads them and refuses past MaxElements; refuses a start element that would make the stack deeper than MaxDepth; counts elements named RelOp and refuses past MaxOperators. It stops reading at the first refusal (the point is to never build the rest).
- Non-finite numbers: elem.num, elem.numPtr (parse.go) and parseNum (overview.go) treat NaN and ±Inf as absent (num returns 0, the pointer forms nil), so no NaN or Inf reaches the model.

- [ ] Step 1: write limits_test.go with a helper `showplan(body string) []byte` that wraps body in the minimal valid document `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.564" Build="16.0.4265.3"><BatchSequence><Batch><Statements><StmtSimple StatementText="SELECT 1" StatementId="1"><QueryPlan>` ... `</QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`, and `relop(id int, inner string) string` producing a Compute Scalar RelOp with EstimateRows="1" around inner. Tests:
  - TestLimitDepth: 300 nested `<a>` inside QueryPlan: Read fails, errors.Is(err, ErrLimit), message contains "256".
  - TestLimitElements: 1,000,001 empty `<a/>` siblings: Read fails with ErrLimit and "1000000" or "1,000,000" in the message.
  - TestLimitOperators: 20,001 sibling RelOp under one Concatenation RelOp: ErrLimit, message contains "20".
  - TestLimitsAllowCorpus: every file under testdata/plans/sqlserver loads without ErrLimit (count the files and fail if 0).
  - TestNonFiniteIsAbsent: a corpus actual plan with one ActualElapsedms="2" replaced by "NaN" and another ActualRows by "Inf": Read succeeds, no float in any node field is NaN or Inf (walk SelfElapsedMs, SelfCPUMs, ActualRows, error factor), and the text output of internal/textout contains neither "NaN" nor "Inf".
- [ ] Step 2: run `go test ./plan/sqlserver -run '^(TestLimit|TestNonFinite)' -v` under the systemd-run scope: 5 tests, 4 fail (TestLimitsAllowCorpus passes before the change). Any other count means the filter or the tests are wrong.
- [ ] Step 3: implement.
- [ ] Step 4: same command: 5 tests pass. Then break each limit in turn (set the comparison to a value that never triggers) and confirm the matching test fails, printing the mutated line with grep -n before running; restore. Reporting that one break did not make its test fail is the expected kind of finding, not a failure of the task.
- [ ] Step 5: `go test ./...` green; commit.

### Task 2: Predicate formatting bounded

Files: plan/sqlserver/predicate.go (breakLines); test plan/sqlserver/predicate_test.go.

- breakLines: a string longer than `maxFormattedPredicate = 64 << 10` bytes is returned unchanged; indentation is capped at 16 levels; the trailing-space trim before a line break works on the builder's last bytes without copying the whole builder (keep a []byte and truncate it).
- [ ] Step 1: tests TestBreakLinesLongUnchanged (a 100 KiB predicate comes back byte for byte), TestBreakLinesDeepIndentCapped (200 opening parentheses then "a=1 AND b=2" then 200 closing: no line has more than 34 leading spaces), TestBreakLinesLinear (500,000 "(" + 3,000 "1 AND " + 500,000 ")", 1 MB: result length at most 3 times the input; this input is over the 64 KiB bound, so also add a 60 KiB variant with 20,000 "(" and 1,000 "AND" whose result is at most 40 times the input). Existing predicate tests unchanged and green.
- [ ] Step 2: `go test ./plan/sqlserver -run '^TestBreakLines' -v` in the scope: report the count before and after; the new ones fail first.
- [ ] Step 3-5: implement, green, break each of the three bounds and see its test fail, commit.

### Task 3: Folders do not follow links; failed entries serve nothing

Files: internal/server/registry.go (AddFolder, load, getRaw consumer), internal/server/watch.go (Poll, NewWatcher), internal/textout/load.go (LoadEngine), internal/server/server.go (getRaw), README.md (folder paragraph); tests internal/server/registry_test.go, watch_test.go, server_test.go, internal/textout tests.

- In AddFolder and Watcher.Poll, a directory entry is considered only when os.Lstat says it is a regular file (a link is skipped, whatever it points to). A file named on the command line (AddFile, Load) may be a link: the user named it.
- A companion .sql is read only when os.Lstat says it is a regular file, in registry.load and textout.LoadEngine alike, whether the plan came from a folder or the command line.
- Sniffing a file whose extension is not a plan extension reads at most its first 4 KiB (`sniffBytes = 4 << 10`), enough for DetectEngine; only a file detected as a plan is then read whole.
- getRaw answers 409 "plan not loaded" when e.Plan is nil, as it does when e.Raw is nil; load keeps e.Raw nil when parsing fails (e.Err set). Check that no other route serves an entry without a plan.
- README folder paragraph: "Symbolic links inside a folder are skipped; a file named on the command line is read even when it is a link."
- [ ] Step 1: tests, each building its folder in t.TempDir(): TestFolderSkipsLinkedPlan (x.sqlplan linking to a valid plan outside the folder is not listed), TestFolderSkipsLinkedCompanion (q.sql linking to a file outside, beside a real q.sqlplan: the plan loads, its companion text is empty), TestWatchSkipsLink (same as the first through two Poll calls), TestRawRefusedForFailedParse (a .sqlplan holding "SECRET": GET .../raw returns 409 and the body does not contain SECRET; same for ?as=text), TestSniffReadsPrefix (a 10 MB .bin file with no plan signature: AddFolder lists nothing; and a .txt whose first bytes are a valid showplan is listed), TestCommandLineLinkAllowed (AddFile on a link to a valid plan loads it), TestLoadEngineSkipsLinkedCompanion (textout).
- [ ] Step 2: run `go test ./internal/server ./internal/textout -run '^(TestFolderSkips|TestWatchSkipsLink|TestRawRefused|TestSniffReadsPrefix|TestCommandLineLinkAllowed|TestLoadEngineSkips)' -v -skip '^TestE2E$'`: 7 tests, 6 fail, TestCommandLineLinkAllowed passes. Any other count is wrong.
- [ ] Step 3-5: implement, green, break each guard (Lstat back to Stat in each of the four places, the 409, the prefix) and see the right test fail; commit.

### Task 4: The token stays off command lines

Files: internal/server/browser.go, cmd/sql-plan-analyzer/main.go (the call at OpenBrowser), internal/server/browser_test.go (new), README.md (security paragraph).

Interfaces:
- `func OpenBrowser(url string) (name string, cleanup func(), err error)`: writes, in a directory from os.MkdirTemp (mode 0700), a file open.html with mode 0600 holding `<!doctype html><meta http-equiv="refresh" content="0; url=URL">` (URL HTML-escaped with html.EscapeString), and runs the platform launcher (browserCommand, unchanged) on that file's path, never on url. cleanup removes the directory; main calls it when the server stops, and also after 60 seconds (time.AfterFunc), whichever comes first; it is safe to call twice.
- The printed URL on stdout is unchanged (stdout is private to the user).
- README security paragraph: one sentence saying that any account on the machine can connect to the port and that the token is the only barrier, so on a shared machine the printed URL must not be shared; the browser is opened through a private file so that the token does not appear in the process list.
- [ ] Step 1: browser_test.go with a fake launcher: make browserCommand a package variable `var launcher = browserCommand` so a test can replace it and record its arguments. TestOpenBrowserKeepsTokenOffArgv (arguments recorded do not contain the token, the one argument is a path to an existing file), TestOpenBrowserFileIsPrivate (file mode 0600 and directory mode 0700 on Unix, skipped on Windows), TestOpenBrowserFileRedirects (file content contains the URL, escaped), TestOpenBrowserCleanup (after cleanup the directory is gone; calling cleanup twice does not panic).
- [ ] Step 2: `go test ./internal/server -run '^TestOpenBrowser' -v`: 4 tests, all fail or do not compile before the change.
- [ ] Step 3-5: implement, green, break (pass url to the launcher again; write with 0644) and see the right test fail; commit.

### Task 5: A self time the counters do not support is not shown as measured

Files: plan/sqlserver/selftime.go (computeSelfTimes), test plan/sqlserver/selftime_test.go.

- On an actual statement with operator times, an operator with time counters whose child (not an exchange, not a pass-through without counters) has counters but no elapsed time on any thread gets SelfElapsedMs nil and SelfCPUMs nil instead of its cumulative value, and the statement's CountersInconsistent becomes true (the page and the text output already say what that flag means).
- [ ] Step 1: TestSelfTimeChildWithoutTime: a two-operator actual plan, Sort with ActualElapsedms="1000" ActualCPUms="1000" over a Table Scan with ActualRows but no time attribute: Sort.SelfElapsedMs is nil, CountersInconsistent is true. TestSelfTimeChildWithTimeUnchanged: the same plan with the scan given ActualElapsedms="400": Sort self elapsed 600, CountersInconsistent false. Run `go test ./plan/sqlserver -run '^TestSelfTimeChild' -v`: 2 tests, the first fails before the change.
- [ ] Step 2-4: implement, green (whole suite, the reference tests against extract.py included: if a corpus plan changes, stop and report which and why rather than updating the expected file), break, commit.

### Task 6: Server timeouts, one upload at a time, JSON errors not hidden

Files: internal/server/server.go (Serve, upload, writeJSON); tests internal/server/server_test.go.

- http.Server gets IdleTimeout: 120 * time.Second. No ReadTimeout or WriteTimeout (the events stream is long-lived).
- upload takes a semaphore of one (`chan struct{}` of capacity 1): a second concurrent upload gets 503 "another upload is in progress" at once.
- writeJSON encodes into a bytes.Buffer first; on an encoding error it answers 500 "internal error: cannot encode the response" instead of a 200 with a truncated body.
- [ ] Step 1: TestIdleTimeoutSet (the http.Server built by Serve has IdleTimeout 120 s: expose the construction as `func (s *Server) httpServer(ctx context.Context) *http.Server` so the test reads it), TestUploadOneAtATime (a first upload whose body is held open by an io.Pipe, then a second: 503; after the first completes, a third succeeds), TestWriteJSONEncodeError (a value holding math.NaN(): status 500). Run `go test ./internal/server -run '^(TestIdleTimeoutSet|TestUploadOneAtATime|TestWriteJSONEncodeError)' -v`: 3 tests, all fail first.
- [ ] Step 2-4: implement, green, break each, commit.

### Task 7: Documentation and release notes

Files: README.md (a warning), docs/SPEC.md (amendments), CHANGELOG.md (1.0.1), internal/server/browser.go comment.

- README, under the security section, an admonition written as [WARNING] (no bold, no em dash): "Plan files are untrusted input. The tool refuses plans over its size limits (64 MiB, 1,000,000 XML elements, nesting depth 256, 20,000 operators) and skips symbolic links in folders, but on a shared machine any account can reach the local port: keep the printed URL to yourself."
- SPEC 11.3: replace the "about 8.5 times the file size" memory reasoning by the element limits and the measurement (30 to 90 times on crafted input before the limits; with them, measure the worst case allowed: a file at 1,000,000 empty elements, and write the RSS you measure); browser opened through a 0600 file. SPEC 11.2: links in folders skipped, command-line links read.
- CHANGELOG 1.0.1: one line per task, in prose.
- [ ] Measure the RSS of the worst allowed case (`/usr/bin/time -f %M` in the scope) before writing the number; commit.
