# Performance Studio, step 0

Section 15 of the specification, run on December 5, 2026. Everything below was measured on the plans of `testdata/plans/sqlserver`; the numbers are milliseconds.

## Tool and version

| Item | Value |
|---|---|
| Repository | https://github.com/erikdarlingdata/PerformanceStudio (MIT) |
| Command line | `planview`, NuGet package `PerformanceStudio.Cli` |
| Version | 1.33.0 (`1.33.0+b53d869876531e435ffedd742c32282294263533`, release of December 1, 2026) |
| Install | `dotnet tool install --tool-path <scratchpad>/ps/tools PerformanceStudio.Cli --version 1.33.0`, on the .NET 10.0.13 runtime, nothing system-wide |
| Source read | tag `v1.33.0`, cloned into the scratchpad |
| Command run | `planview analyze <plan> --compact` (JSON) |

The JSON of `planview analyze` gives `own_elapsed_ms` and `own_cpu_ms` per operator. They come from `ResultMapper.cs` lines 479 and 480, which call `PlanAnalyzer.GetOperatorOwnElapsedMs` and `GetOperatorOwnCpuMs` (`src/PlanViewer.Core/Services/PlanAnalyzer.Timing.cs`). The desktop and web diagrams use a second, simpler computation, `NodeTimeAttribution.cs`, which its own comment calls "display-grade" and "intentionally separate". Only the first was run here; the second is described from its code in the section on the display path.

## Method

- Ours: `sql-plan-analyzer -format json`, built from the working tree of `sql-plan-analyzer-v1` into the scratchpad (same code as `go run ./cmd/sql-plan-analyzer`), fields `selfElapsedMs` and `selfCpuMs`.
- extract.py 1.6.1, loaded by path from the plugin cache by a small driver in the scratchpad that calls `own_elapsed_ms` and `own_cpu_ms` on every statement. The frozen files of `testdata/expected/extract` only keep statements without an exchange under a counted operator, so they leave out exactly the parallel plans this step is about (`row_par` and `row_par16` have no file there); the driver gives the same values on the statements they do keep.
- Per-thread counters read straight from the XML (`RunTimeCountersPerThread`) by a third script, independent of the three tools, to settle each disagreement.
- Statements matched by order, or by text where Performance Studio lists more statements than we do (cursor plans, `issue7`); nodes matched by `NodeId`. Performance Studio writes no own time for the 58 Compute Scalar nodes that have no counters; they were left out, and every other node was compared.

## Plans compared

| Set | Count |
|---|---|
| Plan files under `testdata/plans/sqlserver` | 126 |
| Plans with at least one actual statement, compared | 88 (53 serial, 35 parallel) |
| Nodes compared | 495 (407 non-exchange nodes for elapsed, all 495 for CPU) |
| Plans with batch mode operators | 27 |
| Nodes where ours equals Performance Studio, self elapsed (non-exchange) | 362 of 407 |
| Nodes where ours equals Performance Studio, self CPU | 414 of 495 |
| Nodes where ours equals extract.py, self elapsed / self CPU | 360 of 407 / 414 of 495 |
| Plans with at least one disagreement | 21, all parallel |

All 53 serial plans agree on every node between the three tools. So do all batch mode operators (no batch node disagrees anywhere), and 14 parallel plans, among them `batch_over_row_par`, `batch_par`, `mixed_par`, `mixed_par2`, `adaptive_par_hash`, `adaptive_par_nl`, `nl_par_inner`, `nl_one_per_thread` and `nl_two_rows`. Every disagreement is in a row mode parallel plan, on an operator that has an exchange somewhere below it, or on an exchange itself. Performance Studio and extract.py agree with each other on self CPU everywhere (same pairing rule), and differ from each other on self elapsed above exchanges.

## The three computations

| Case | Ours (spec 8.1.2) | Performance Studio 1.33.0 (analysis path) | extract.py 1.6.1 |
|---|---|---|---|
| Row mode child on the same branch | its value on thread t | same | same |
| Batch mode child | its contiguous batch zone on t | same | same |
| Compute Scalar without counters | looked through | same | same |
| Exchange child, elapsed | the exchange's own consumer side value on t (capped at the parent's value on t) | the slowest producer thread of the subtree below the exchange, taken off every thread of the parent (`SlowestProducerOffEveryThread`, issue #680 of the project) | the values of the branch below the exchange on the thread with the same number (issue #89) |
| Exchange child, CPU | the exchange's own consumer side CPU on t | the dominant child below the exchange, paired by thread number | same as Performance Studio |
| Aggregation | elapsed: max over worker threads, or thread 0 alone; CPU: sum | same (`WorkThreads` drops thread 0 when workers exist) | same |
| Exchange itself | no self elapsed (raw consumer elapsed shown, flagged); self CPU = sum of consumer side CPU, flagged | computed like any operator: per thread, minus the slowest producer below it; CPU minus the dominant producer on the same thread number | Gather Streams on thread 0: 0; others as Performance Studio |

Both of Performance Studio's exchange rules break section 8.1.1: thread numbers restart in every branch, so a producer thread is never "the same thread" as a consumer thread, and the slowest producer's cumulative time is not a measure of how long any consumer thread waited in the exchange. The consumer side counters of the exchange are that measure.

## Disagreements on operators

Self elapsed and self CPU are written ours / Performance Studio / extract.py. The decisive thread is the thread that sets our self elapsed, with the operator's value on that thread minus the contribution of each child (node id in parentheses), as read from the XML. Every one of our 48 values below was recomputed from the XML by the independent script and matched.

Category A: operator above an exchange. Category B: operator of the serial zone above the topmost Gather Streams. Category R: a difference of 1 ms.

| Plan | Node | Operator | Statement elapsed | Self elapsed | Self CPU | Decisive thread (ours) | Cat. |
|---|---|---|---|---|---|---|---|
| corpus/HashSpillDetails.sqlplan | 2 | Hash Match (Right Outer Join) | n/a | 6703 / 3637 / 4488 | 34616 / 0 / 0 | t8: 14051 - 1203 (3) - 6145 (5) = 6703 | A |
| corpus/HashSpillDetails.sqlplan | 6 | Hash Match (Right Outer Join) | n/a | 5740 / 8917 / 9232 | 33557 / 28603 / 28603 | t8: 9905 - 1071 (7) - 3094 (9) = 5740 | A |
| corpus/stack overflow/inequality_index.sqlplan | 0 | Top | 2649 | 0 / 56 / 56 | 0 / 0 / 0 | t0: 2648 - 2648 (1) = 0 | B |
| corpus/stack overflow/inequality_index.sqlplan | 2 | Sort (TopN Sort) | 2649 | 1 / 1 / 1 | 1 / 0 / 0 | t1: 2592 - 2591 (3) = 1 | R |
| corpus/stack overflow/inequality_index.sqlplan | 8 | Hash Match (Inner Join) | 2649 | 2 / 0 / 521 | 7 / 0 / 0 | t1: 2637 - 54 (9) - 2581 (12) = 2 | A |
| corpus/stack overflow/inequality_index.sqlplan | 9 | Bitmap (Bitmap Create) | 2649 | 1 / 1 / 3 | 0 / 0 / 0 | t4: 54 - 53 (10) = 1 | A |
| lab/panel1/row_par16.sqlplan | 7 | Hash Match (Inner Join) | 574 | 2 / 5 / 6 | 17 / 19 / 19 | t16: 568 - 3 (8) - 563 (10) = 2 | A |
| lab/panel1/row_par16.sqlplan | 10 | Hash Match (Aggregate) | 574 | 199 / 508 / 549 | 318 / 498 / 498 | t14: 564 - 365 (11) = 199 | A |
| lab/panel1/row_par.sqlplan | 7 | Hash Match (Inner Join) | 470 | 1 / 2 / 2 | 2 / 2 / 2 | t2: 466 - 1 (8) - 464 (10) = 1 | R |
| lab/panel1/row_par.sqlplan | 10 | Hash Match (Aggregate) | 470 | 237 / 268 / 398 | 327 / 100 / 100 | t2: 464 - 227 (11) = 237 | A |
| lab/panel2/agg_dop2.sqlplan | 3 | Sort | 382 | 0 / 1 / 1 | 0 / 0 / 0 | t0: 382 - 382 (4) = 0 | R |
| lab/panel2/agg_dop2.sqlplan | 6 | Hash Match (Inner Join) | 382 | 4 / 4 / 5 | 8 / 2 / 2 | t2: 380 - 371 (7) - 5 (13) = 4 | A |
| lab/panel2/agg_dop2.sqlplan | 8 | Hash Match (Aggregate) | 382 | 4 / 8 / 15 | 8 / 0 / 0 | t2: 371 - 367 (9) = 4 | A |
| lab/panel2/agg_dop8.sqlplan | 7 | Hash Match (Inner Join) | 166 | 3 / 2 / 4 | 12 / 4 / 4 | t2: 159 - 132 (8) - 24 (14) = 3 | A |
| lab/panel2/agg_dop8.sqlplan | 9 | Hash Match (Aggregate) | 166 | 6 / 5 / 25 | 32 / 0 / 0 | t6: 132 - 126 (10) = 6 | A |
| lab/panel2/batch_par_join.sqlplan | 3 | Hash Match (Aggregate) | 91 | 1 / 11 / 13 | 3 / 0 / 0 | t7: 88 - 87 (4) = 1 | A |
| lab/panel2/nl_inner_gather.sqlplan | 9 | Sort | 242 | 1 / 2 / 26 | 1 / 0 / 0 | t3: 241 - 240 (10) = 1 | A |
| lab/panel2/nl_scalar_then_par.sqlplan | 2 | Stream Aggregate (Aggregate) | 246 | 0 / 117 / 117 | 0 / 0 / 0 | t0: 246 - 246 (3) = 0 | B |
| lab/panel2/nl_scalar_then_par.sqlplan | 5 | Nested Loops (Inner Join) | 246 | 45 / 0 / 0 | 158 / 0 / 0 | t1: 118 - 0 (7) - 73 (14) = 45 | A |
| lab/panel2/ovs_a.sqlplan | 3 | Segment | 830 | 27 / 169 / 169 | 28 / 0 / 0 | t0: 723 - 696 (5) = 27 | B |
| lab/panel2/ovs_a.sqlplan | 7 | Hash Match (Inner Join) | 830 | 45 / 138 / 146 | 202 / 0 / 0 | t6: 342 - 23 (8) - 274 (10) = 45 | A |
| lab/panel2/ovs_a.sqlplan | 11 | Hash Match (Aggregate) | 830 | 216 / 163 / 195 | 1141 / 807 / 807 | t2: 261 - 45 (13) = 216 | A |
| lab/panel2/ovs_b.sqlplan | 2 | Top | 1170 | 32 / 251 / 251 | 32 / 0 / 0 | t0: 950 - 918 (3) = 32 | B |
| lab/panel2/ovs_b.sqlplan | 5 | Hash Match (Inner Join) | 1170 | 54 / 206 / 214 | 213 / 0 / 0 | t6: 373 - 22 (6) - 297 (9) = 54 | A |
| lab/panel2/ovs_b.sqlplan | 10 | Hash Match (Aggregate) | 1170 | 243 / 158 / 209 | 1191 / 815 / 815 | t1: 276 - 33 (12) = 243 | A |
| lab/panel2/serial_above_gather.sqlplan | 1 | Filter | 2981 | 48 / 320 / 2536 | 168 / 264 / 264 | t1: 2536 - 2488 (2) = 48 | A |
| lab/panel2/serial_above_gather.sqlplan | 4 | Segment | 2981 | 98 / 1402 / 1475 | 98 / 61 / 61 | t1: 2022 - 1924 (5) = 98 | A |
| lab/panel2/serial_above_overshoot2.sqlplan | 3 | Stream Aggregate (Aggregate) | 12131 | 0 / 1926 / 1926 | 15 / 0 / 0 | t0: 12131 - 12131 (4) = 0 | B |
| lab/panel2/serial_above_overshoot2.sqlplan | 5 | Hash Match (Aggregate) | 12131 | 158 / 7064 / 10205 | 1186 / 2006 / 2006 | t5: 10205 - 10047 (6) = 158 | A |
| lab/panel2/serial_above_overshoot2.sqlplan | 10 | Segment | 12131 | 70 / 1708 / 2317 | 70 / 311 / 311 | t1: 3011 - 2941 (11) = 70 | A |
| lab/panel2/serial_above_overshoot2.sqlplan | 13 | Hash Match (Inner Join) | 12131 | 116 / 570 / 614 | 232 / 86 / 86 | t6: 179 - 19 (14) - 44 (16) = 116 | A |
| lab/panel2/serial_above_overshoot.sqlplan | 3 | Segment | 1284 | 36 / 465 / 465 | 36 / 0 / 0 | t0: 1151 - 1115 (4) = 36 | B |
| lab/panel2/serial_above_overshoot.sqlplan | 6 | Hash Match (Inner Join) | 1284 | 42 / 184 / 188 | 188 / 0 / 0 | t6: 360 - 21 (7) - 297 (9) = 42 | A |
| lab/panel2/serial_above_overshoot.sqlplan | 10 | Hash Match (Aggregate) | 1284 | 259 / 148 / 212 | 1160 / 803 / 803 | t7: 302 - 43 (11) = 259 | A |
| lab/panel2/serial_sort_above_gather.sqlplan | 0 | Top | 1524 | 0 / 614 / 614 | 0 / 0 / 0 | t0: 1523 - 1523 (1) = 0 | B |
| lab/panel2/serial_sort_above_gather.sqlplan | 2 | Sort (TopN Sort) | 1524 | 57 / 159 / 909 | 384 / 391 / 391 | t1: 909 - 852 (3) = 57 | A |
| lab/panel2/serial_sort_above_gather.sqlplan | 5 | Segment | 1524 | 36 / 71 / 127 | 35 / 0 / 0 | t1: 679 - 643 (6) = 36 | A |
| lab/panel2/serial_sort_above_gather.sqlplan | 9 | Hash Match (Aggregate) | 1524 | 376 / 93 / 136 | 1127 / 725 / 725 | t1: 418 - 42 (10) = 376 | A |
| lab/panel2/serial_sort_above_gather.sqlplan | 11 | Hash Match (Inner Join) | 1524 | 133 / 188 / 228 | 417 / 25 / 25 | t1: 282 - 23 (12) - 126 (14) = 133 | A |
| lab/panel2/serial_work_above_gather4.sqlplan | 3 | Segment | 1137 | 26 / 69 / 69 | 26 / 0 / 0 | t0: 979 - 953 (4) = 26 | B |
| lab/panel2/serial_work_above_gather4.sqlplan | 7 | Sort | 1137 | 640 / 643 / 665 | 2242 / 1943 / 1943 | t3: 764 - 124 (8) = 640 | A |
| lab/panel2/serial_work_above_gather.sqlplan | 3 | Segment | 905 | 31 / 140 / 140 | 30 / 0 / 0 | t0: 756 - 725 (4) = 31 | B |
| lab/panel2/serial_work_above_gather.sqlplan | 7 | Sort | 905 | 446 / 430 / 509 | 2926 / 2581 / 2581 | t5: 551 - 105 (8) = 446 | A |
| lab/panel2/two_gather.sqlplan | 11 | Stream Aggregate (Aggregate) | 523 | 0 / 1 / 1 | 0 / 0 / 0 | t0: 454 - 454 (12) = 0 | R |
| lab/panel2/two_gather.sqlplan | 14 | Hash Match (Aggregate) | 523 | 8 / 5 / 30 | 26 / 0 / 0 | t1: 453 - 445 (15) = 8 | A |
| lab/panel2/two_gather_union.sqlplan | 0 | Top | 734 | 4 / 47 / 47 | 4 / 0 / 0 | t0: 712 - 708 (1) = 4 | B |
| lab/panel2/two_gather_union.sqlplan | 3 | Sort | 734 | 103 / 34 / 46 | 183 / 0 / 0 | t3: 144 - 41 (4) = 103 | A |
| lab/panel2/two_gather_union.sqlplan | 7 | Sort | 734 | 48 / 24 / 52 | 127 / 0 / 0 | t3: 503 - 455 (8) = 48 | A |

### Category A, operator above an exchange

Ours is right in all 34 rows. The operator's counters on thread t are cumulative over what it called on thread t, and the only thing it called below the exchange is the exchange's consumer side on the same thread t, whose elapsed and CPU are in the plan. Subtracting them gives the time the thread spent outside the exchange.

- `row_par16`, Hash Match (Aggregate), node 10, statement 574 ms. Thread 14: 564 in the aggregate, 365 in the Repartition Streams below it, so 199 ms of its own. Performance Studio gives 508 = 564 minus 56, the slowest thread of the Clustered Index Scan two levels below, on the other side of the exchange: 508 ms (88 % of the statement) for an operator whose busiest thread did 199. extract.py gives 549 = 564 minus 15, the scan's value on its own thread 15 (issue #89, reproduced unchanged). Self CPU: ours 318, the other two 498, which on thread 14 is 538 minus 54, the scan's CPU on the producer thread numbered 14 instead of the 344 ms the consumer thread 14 spent in the exchange. These are the numbers of section 8.1.4, reproduced.
- `row_par` (DOP 4), same node: thread 2 is 464 minus 227 = 237 (ours); Performance Studio 268, extract.py 398. Self CPU 327 against 100: the aggregate's own CPU is 34 + 32 + 230 + 31.
- `serial_above_overshoot2`, Hash Match (Aggregate), node 5, statement 12,131 ms: 10,205 on every worker, 10,047 to 10,086 of it inside Repartition Streams node 6, so 158 ms of its own (ours). Performance Studio gives 7,064 and raises a Critical "Expensive Operator" finding on it ("58.2 % of statement elapsed"). The 7 s are the 8,830 ms of exchange wait that no counter explains (spec 8.1.2, Compute Scalar without counters between two exchanges); the aggregate itself ran 236 to 305 ms of CPU per thread. extract.py gives 10,205, the whole statement.
- `HashSpillDetails`, Hash Match node 2 (spilling): ours 34,616 ms of self CPU (about 4,500 per thread minus about 200 in the two exchanges), Performance Studio and extract.py 0, because the CPU of the spilling hash join below (node 6, about 4,400 per thread) is subtracted from the thread with the same number in another branch. A hash join that spills at level 1 on 8 threads with 4.5 s of CPU each is not free.
- `nl_scalar_then_par`, Nested Loops node 5 (DOP 4): on thread 1, 118 minus 0 in the Distribute Streams and 73 in the inner Index Scan, 45 ms; its own CPU over the four threads is 44 + 38 + 35 + 41 = 158. Performance Studio and extract.py give 0 for both. Below the Distribute Streams, a serial Stream Aggregate (node 9) reports 0 on its only worker, so they look through it and through the Gather Streams below it to the parallel Stream Aggregate two exchanges down (node 11, 96 to 114 ms per thread): Performance Studio takes its slowest thread, 114, off every worker of the Nested Loops (118 minus 73 minus 114 is below zero), and both take its CPU, paired by thread number, off the CPU of the Nested Loops.
- Rows where ours is larger than Performance Studio (`HashSpillDetails` node 2, `ovs_a` node 11, `ovs_b` node 10, `serial_above_overshoot` node 10, `serial_sort_above_gather` node 9, `two_gather_union` nodes 3 and 7, `two_gather` node 14) are the same rule seen from the other side: Performance Studio subtracts the slowest producer subtree, which is longer than the time the consumer thread actually spent in the exchange. On `serial_sort_above_gather` node 9, thread 1 spent 418 ms in the aggregate and only 42 in the exchange (376 of its own, skewed), while Performance Studio subtracts 329 from every thread.
- In every statement, the sum of our self CPU stays below `CpuTime` (no double counting), and it keeps more of it than the other two: on `ovs_b`, 3,740 of 4,632 against 2,699; on `serial_sort_above_gather`, 4,111 of 5,142 against 2,840; on `row_par`, 1,073 of 1,384 against 750. The CPU the other two lose is CPU measured on the consumer threads and thrown away by the cross-branch pairing.

### Category B, serial zone above Gather Streams

Ours is right in all 10 rows. The operator runs on thread 0 only, its only child is the Gather Streams, and the Gather Streams on thread 0 reports as much or more than the operator: the counters leave it no time of its own.

- `serial_sort_above_gather`, Top, node 0, statement 1,524 ms: Top 1,523 on thread 0, Gather Streams 2,137 on thread 0 (more than its parent and more than the statement), so 0. Performance Studio gives 614 = 1,523 minus 909 (the slowest Sort thread below the Gather Streams) and raises an "Expensive Operator" warning: "Top took 614ms (40.3 % of statement elapsed)". extract.py gives 614 too.
- `serial_above_overshoot2`, Stream Aggregate, node 3: 12,131 against a Gather Streams at 13,248, so 0 (ours); 1,926 in the other two.
- `inequality_index`, Top node 0: 2,648 and 2,648, so 0; the other two give 56, the gap between the Gather Streams and the slowest producer. The same false "Expensive Operator" happens on `ovs_b` (Top, 251 ms, 21.5 %) and on `serial_above_overshoot` (Segment, 465 ms, 36.2 %), where ours gives 32 and 36: in both, the operator above the Gather Streams on thread 0 is handed the Gather Streams' wait.

### Category R, one millisecond

Four rows differ by 1 ms (`inequality_index` nodes 2 and 9, `row_par` node 7, `nl_inner_gather` node 9 on CPU). In each, ours is the exact difference of the counters as written (for example `inequality_index` node 2, Sort: thread 6 has 1 ms of CPU, its child Sequence Project 0, so 1; Performance Studio treats a child with counters whose total CPU is 0 as having none and looks through it to the grandchildren). No verdict is worth more than the 1 ms rounding of the counters.

## Disagreements on exchanges

Ours shows no self elapsed for an exchange; its raw consumer side elapsed is in the "ours raw" column, flagged as unreliable, never ranked first. Self CPU is the sum of the consumer side CPU, flagged the same way.

| Plan | Node | Exchange | Statement elapsed | Ours raw elapsed | PS self elapsed | extract.py self elapsed | Ours self CPU | PS self CPU | extract.py self CPU |
|---|---|---|---|---|---|---|---|---|---|
| corpus/batch mode.sqlplan | 0 | Gather Streams | n/a | 1582 | 711 | 0 | 977 | 0 | 0 |
| corpus/HashSpillDetails.sqlplan | 0 | Gather Streams | n/a | 15548 | 0 | 0 | 654 | 0 | 0 |
| corpus/HashSpillDetails.sqlplan | 3 | Repartition Streams | n/a | 1218 | 576 | 576 | 739 | 0 | 0 |
| corpus/HashSpillDetails.sqlplan | 5 | Repartition Streams | n/a | 8123 | 0 | 0 | 880 | 0 | 0 |
| corpus/HashSpillDetails.sqlplan | 7 | Repartition Streams | n/a | 1126 | 614 | 614 | 697 | 0 | 0 |
| corpus/HashSpillDetails.sqlplan | 9 | Repartition Streams | n/a | 3902 | 3426 | 3426 | 852 | 0 | 0 |
| lab/panel1/row_par16.sqlplan | 0 | Gather Streams | 574 | 1144 | 1142 | 0 | 1 | 0 | 0 |
| lab/panel1/row_par16.sqlplan | 11 | Repartition Streams | 574 | 559 | 503 | 503 | 382 | 290 | 290 |
| lab/panel1/row_par.sqlplan | 11 | Repartition Streams | 470 | 432 | 236 | 236 | 96 | 0 | 0 |
| lab/panel2/agg_dop8.sqlplan | 10 | Repartition Streams | 166 | 129 | 1 | 1 | 4 | 0 | 0 |
| lab/panel2/nl_spool_dop16.sqlplan | 0 | Gather Streams | 1773 | 1756 | 0 | 0 | 3 | 0 | 0 |
| lab/panel2/ovs_a.sqlplan | 5 | Gather Streams | 830 | 696 | 142 | 0 | 158 | 0 | 0 |
| lab/panel2/ovs_a.sqlplan | 10 | Repartition Streams | 830 | 379 | 110 | 110 | 28 | 0 | 0 |
| lab/panel2/ovs_a.sqlplan | 13 | Repartition Streams | 830 | 95 | 0 | 0 | 85 | 0 | 0 |
| lab/panel2/ovs_b.sqlplan | 3 | Gather Streams | 1170 | 918 | 219 | 0 | 289 | 0 | 0 |
| lab/panel2/ovs_b.sqlplan | 9 | Repartition Streams | 1170 | 462 | 185 | 185 | 42 | 0 | 0 |
| lab/panel2/ovs_b.sqlplan | 12 | Repartition Streams | 1170 | 130 | 11 | 11 | 89 | 0 | 0 |
| lab/panel2/serial_above_gather.sqlplan | 2 | Distribute Streams | 2981 | 2496 | 280 | 280 | 192 | 143 | 143 |
| lab/panel2/serial_above_gather.sqlplan | 5 | Gather Streams | 2981 | 1924 | 1304 | 1304 | 510 | 0 | 0 |
| lab/panel2/serial_above_overshoot2.sqlplan | 4 | Gather Streams | 12131 | 13248 | 3043 | 0 | 778 | 0 | 0 |
| lab/panel2/serial_above_overshoot2.sqlplan | 6 | Repartition Streams | 12131 | 10086 | 6945 | 6945 | 1104 | 969 | 969 |
| lab/panel2/serial_above_overshoot2.sqlplan | 8 | Distribute Streams | 12131 | 1256 | 0 | 0 | 95 | 82 | 82 |
| lab/panel2/serial_above_overshoot2.sqlplan | 11 | Gather Streams | 12131 | 2941 | 1638 | 1638 | 302 | 241 | 241 |
| lab/panel2/serial_above_overshoot2.sqlplan | 16 | Repartition Streams | 12131 | 621 | 554 | 554 | 55 | 0 | 0 |
| lab/panel2/serial_above_overshoot.sqlplan | 4 | Gather Streams | 1284 | 1115 | 429 | 0 | 225 | 0 | 0 |
| lab/panel2/serial_above_overshoot.sqlplan | 9 | Repartition Streams | 1284 | 470 | 168 | 168 | 28 | 0 | 0 |
| lab/panel2/serial_above_overshoot.sqlplan | 11 | Repartition Streams | 1284 | 149 | 0 | 0 | 145 | 0 | 0 |
| lab/panel2/serial_sort_above_gather.sqlplan | 1 | Gather Streams | 1524 | 2137 | 1228 | 0 | 1 | 0 | 0 |
| lab/panel2/serial_sort_above_gather.sqlplan | 3 | Distribute Streams | 1524 | 864 | 114 | 114 | 74 | 64 | 64 |
| lab/panel2/serial_sort_above_gather.sqlplan | 6 | Gather Streams | 1524 | 643 | 35 | 35 | 269 | 0 | 0 |
| lab/panel2/serial_sort_above_gather.sqlplan | 10 | Repartition Streams | 1524 | 266 | 0 | 0 | 92 | 0 | 0 |
| lab/panel2/serial_sort_above_gather.sqlplan | 14 | Repartition Streams | 1524 | 226 | 110 | 110 | 77 | 0 | 0 |
| lab/panel2/serial_work_above_gather4.sqlplan | 4 | Gather Streams | 1137 | 953 | 43 | 0 | 137 | 0 | 0 |
| lab/panel2/serial_work_above_gather4.sqlplan | 8 | Repartition Streams | 1137 | 130 | 9 | 9 | 74 | 0 | 0 |
| lab/panel2/serial_work_above_gather.sqlplan | 4 | Gather Streams | 905 | 725 | 109 | 0 | 203 | 0 | 0 |
| lab/panel2/serial_work_above_gather.sqlplan | 8 | Repartition Streams | 905 | 172 | 46 | 46 | 92 | 0 | 0 |
| lab/panel2/two_gather.sqlplan | 15 | Repartition Streams | 523 | 447 | 0 | 0 | 14 | 0 | 0 |
| lab/panel2/two_gather_union.sqlplan | 1 | Gather Streams | 734 | 708 | 43 | 0 | 19 | 0 | 0 |
| lab/panel2/two_gather_union.sqlplan | 4 | Repartition Streams | 734 | 104 | 0 | 0 | 12 | 0 | 0 |
| lab/panel2/two_gather_union.sqlplan | 8 | Repartition Streams | 734 | 485 | 0 | 0 | 9 | 0 | 0 |

- Self CPU: ours is right. The consumer side CPU of an exchange on thread t is CPU that thread t spent in the exchange; the producer threads below are other threads, whatever their number, so taking their CPU off it (Performance Studio and extract.py) is the cross-branch pairing again. On `batch mode.sqlplan` the root Gather Streams has 977 ms of CPU on thread 0 with nothing below it on thread 0: the other two report 0, ours 977 (spec 8.1.2). On `row_par16` node 11, ours 382 is the sum of the 16 consumer threads (344 of it on thread 14); the 290 of the other two is 344 minus the 54 ms of the scan thread that happens to be numbered 14.
- Self elapsed: not comparable by design, since ours has none. Performance Studio's figure is not a self time: on `row_par16` it gives the root Gather Streams 1,142 ms in a 574 ms statement, and 3,043 ms to the Gather Streams of `serial_above_overshoot2`. It does skip exchanges in its Expensive Operator rule and in the text report (`PlanAnalyzer.Node.cs`, rule 35), so these values only reach the JSON and the MCP server.

## The display path

The diagrams (desktop and web) use `NodeTimeAttribution.GetOwnElapsedMs`, which works on the aggregated values (max worker elapsed, total CPU) and, for an exchange child, subtracts the largest elapsed among the exchange's children, skipping children without counters. On `row_par16` node 10, the child of the Repartition Streams is a Compute Scalar without counters, so nothing is subtracted and the aggregate would show 564 of 574 ms. This was read from the code, not run; it means the same tool can show two different self times for one operator, depending on the view.

## Verdict count

| Disagreement | Rows | Right |
|---|---|---|
| Operator above an exchange (A) | 34 | ours |
| Serial zone above Gather Streams (B) | 10 | ours |
| One millisecond (R) | 4 | ours by the counters as written, within rounding |
| Exchange self CPU | 40 | ours |
| Exchange self elapsed | 40 | not comparable (ours has none by design) |

No disagreement was found where ours is wrong. The extract.py defect of issue #89 is still in 1.6.1; Performance Studio 1.33.0 has its own version of it for elapsed (slowest producer taken off every consumer thread) and the very same one for CPU (pairing by thread number across an exchange).

## Ideas from the rule list

The README of Performance Studio 1.33.0 counts 37 rules; the code numbers them up to 40 (rule 21 was removed), and wait statistics are findings too. Worth taking, one line each; any rule taken cites Performance Studio.

- Rule 35, Expensive Operator: self elapsed at least 20 % of the statement, only when the statement ran at least 1,000 ms, exchanges skipped, only when no other rule fired on the node; worth taking on top of our self times, which would not raise the false positives listed above.
- Rule 40, Nested Loops inner executions: estimated executions of the inner side against outer `EstimateRows` times the join's executions, outside 0.67 to 1.5; works on estimated plans; Constant Scan and Merge Interval skipped.
- Scan rule gates (rules 11, 34, 35): at least 10,000 rows read, at least 10 % of the statement's elapsed in the scan's own time, rows returned under half the rows read; reasoned constants worth copying with their reasons.
- Rule 34, Bare Scan: a scan with no predicate and a narrow output list, candidate for a nonclustered or columnstore index.
- Rule 32, cardinality misestimate on an expensive scan, as distinct from the general estimate error.
- Rule 33 and `DetectCeGuess`: the fixed-guess bands, measured per CE version (70 against 120 and later), including the square root and the power 0.75 for equality; finer than extract.py's `CE_GUESS_BANDS`.
- Rule 24, Top above a scan (a row goal that may read the whole table).
- Rule 14, Lazy Table Spool with an unfavorable rebind to rewind ratio.
- Rule 28, Row Count Spool from NOT IN on a nullable column.
- Rule 29, implicit conversion raised in severity when it affects a seek plan.
- Rule 13, mismatched data types in seek ranges (`GetRangeWithMismatchedTypes`, `GetRangeThroughConvert`).
- Rule 15, join with an OR clause; rule 17, many-to-many Merge Join worktable.
- Rules 20 and 27, local variables without RECOMPILE and OPTIMIZE FOR UNKNOWN, read from the statement text.
- Rules 18 and 19, compile memory exceeded and high compile CPU.
- Rule 38, Standard Edition limiting batch mode to DOP 2; rule 39, statement text truncated by the showplan cap.
- Rules 36 and 37, dynamic cursor and cursor declared without LOCAL.
- Rule 30, missing index quality: wide suggestions, duplicates, low impact.
- Wait statistics per statement as findings, each with a maximum benefit as a share of elapsed time (`BenefitScorer.cs`); our plan-affecting waits could carry the same share.
- Suppression of a finding by query hash and rule, and per-rule severity overrides, in a config file (`.planview.json`); for version 2.
- To avoid: rule 8, Parallel Skew, fires on operators of a serial zone inside a parallel plan, where one worker by design processes 100 % of the rows (`serial_above_gather` nodes 3, 4, 5; `serial_sort_above_gather` nodes 4, 5, 6); our skew rule must leave out operators that run on a single worker of their branch.

## Ideas from the properties panel

The desktop panel (`PlanViewerControl.Properties.cs`) and the web one (`OperatorPropertiesPanel.razor`) have the same sections. Already in our section 9.5: grouping, a filter box, per-thread counters folded into a table. Not yet in it:

- Per-thread rows, rows read and executions listed under Actual Statistics, and per-thread elapsed and CPU under Actual Timing, each next to its total instead of in one separate group; idle threads listed on purpose.
- Partition summary: partitions accessed and ranges.
- Actual LOB I/O as its own group, shown only when non-zero.
- Adaptive Join group: threshold rows and estimated against actual join type.
- Operator groups shown only when present: Scalar UDFs, Named Parameters, Indexed Views, Suggested Index, Remote Operator, Foreign Key References.
- Statement level groups when the root is selected: Query Time Stats, Thread Stats (branches, used threads, reserved threads, inactive threads = reserved minus used, reservations per node), Wait Stats sorted by time, Memory Grant Info, Feature Flags, Set Options, Hardware, Handles, Trace Flags, PSP Dispatcher, Cardinality Feedback, Optimization Replay, Template Plan Guide, Plan Version, Statistics Used.
- Per-thread timestamps (`FirstActiveTime`, `LastActiveTime`, `OpenTime`, `FirstRowTime`, `LastRowTime`, `CloseTime`) are parsed by Performance Studio; none of our 126 plans has them, so this waits for a plan that does.

## The browser version

`src/PlanViewer.Web` is a Blazor WebAssembly application, published to GitHub Pages as https://plans.erikdarling.com (`.github/workflows/deploy-web.yml`). Plans are parsed and analyzed in the browser; nothing sends the plan XML to a server. Three things do reach a server.

| What | Where (tag v1.33.0) | Sent |
|---|---|---|
| The analysis engine compiled to WebAssembly | `src/PlanViewer.Web/PlanViewer.Web.csproj` line 1 (`Sdk="Microsoft.NET.Sdk.BlazorWebAssembly"`), lines 17 to 50 (parser, analyzer, `PlanAnalyzer.Timing.cs` line 33, `ResultMapper.cs` line 47 linked from `PlanViewer.Core`) | nothing |
| Reading the file | `src/PlanViewer.Web/Pages/Index.razor` lines 246 to 262 (`InputFile`, `OpenReadStream`, read into a string) | nothing |
| Analysis | `Index.razor` lines 268 to 309: `ShowPlanParser.Parse` (280), `PlanAnalyzer.Analyze` (299), `BenefitScorer.Score` (300), `ResultMapper.Map` (309), all in the page | nothing |
| Page view analytics, on every load | `src/PlanViewer.Web/wwwroot/index.html` lines 36 to 47: `fetch('https://stats.erikdarling.com/api/event')` | page path and query string, referrer; stored with a salted visitor hash (`server/PlanShare/Program.cs` line 364) |
| Fonts | `index.html` lines 19 to 21, Google Fonts | the visitor's IP address to Google |
| Share button, opt-in | `Index.razor` lines 74 to 88 (consent dialog), 361 to 371; `src/PlanViewer.Web/Services/PlanShareService.cs` lines 41 and 47 to 81: `POST https://stats.erikdarling.com/api/share` | the analysis result and the text report, not the raw XML, but with the plan's file name, the query text, the operator details, the compiled and runtime parameter values, and the missing index suggestions with database, schema and table names; stored in SQLite (`server/PlanShare/Program.cs` lines 163 and 254) for 1 day to 1 year (line 138), readable by anyone with the link |

The page's own claim, "Your plan XML never leaves your browser" (`Index.razor` line 10), is true of the code at tag v1.33.0. What Rudi can tell a client: the analysis runs locally; the site logs page views; the Share button uploads the query text and parameter values in readable form and must not be pressed on a client's plan. This was read from the source of the tag, not from the bundle deployed on the site, which is built from `main`.

## Reproduction

Scripts in the scratchpad (`/var/tmp/claude-1000/s/458354886584/scratchpad`): `tools/dump_extract.py` (extract.py driver, every statement), `tools/dump_threads.py` (per-thread counters from the XML), both run with `python3 -I`. Performance Studio in `ps/tools/planview`, its source in `ps/src/PerformanceStudio`.
