# Hand-checked self times

Layer 3 of the expected values: each file names one plan (path relative to
`testdata/plans/sqlserver`) and one statement, and gives for some of its nodes
the self elapsed and self CPU, in milliseconds, recomputed by hand from the
per-thread counters (`RunTimeCountersPerThread`) under the rules of spec
section 8.1.2.

A value is justified in its `why` field: the operator's mode, which children
contribute and how (row mode child: its own value; batch child: the sum of its
contiguous batch zone; exchange child: its consumer side value capped at the
parent's own value; pass-through child: what its descendants contribute), the
subtraction written out thread by thread, and the aggregation (maximum over the
threads other than 0 for elapsed, sum over all threads for CPU).

`null` means "no value" and matches only a nil field: an exchange has no self
elapsed. A key left out of a node is not checked.

`TestHandCheckedValues` (`plan/sqlserver/selftime_test.go`) reads every
JSON file here and compares within 0.5 ms. A value is never changed to make
that test pass: if the code disagrees, the code is the first suspect.
