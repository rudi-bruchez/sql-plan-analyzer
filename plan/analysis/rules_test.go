package analysis

import (
	"os"
	"strings"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

// read reads one plan file with sqlserver.Read.
func read(t *testing.T, path string) *plan.Plan {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := sqlserver.Read(f, path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return p
}

// findings runs the rules on every statement of a plan file.
func findings(t *testing.T, path string) []plan.Finding {
	t.Helper()
	var out []plan.Finding
	for _, st := range read(t, path).Statements {
		out = append(out, Run(st)...)
	}
	return out
}

// planPath resolves a test plan: a path with a slash is relative to
// testdata/plans/sqlserver, a bare name is looked up in the corpus.
func planPath(t *testing.T, name string) string {
	t.Helper()
	if strings.Contains(name, "/") {
		return testcorpus.Path(t, name)
	}
	return testcorpus.Find(t, name)
}

// TestRule checks each rule on a plan where it fires, on the node given (-1:
// the statement), and on a plan where it does not fire at all. Every pair was
// measured on the test plans; the comment says why the second plan is a
// fair negative.
func TestRule(t *testing.T) {
	cases := []struct {
		rule string
		fire string
		node int
		calm string
		// also lists further plans where the rule must fire, with the node.
		also []struct {
			plan string
			node int
		}
	}{
		// Sort spill (SpillToTempDb level 2). row_serial has no warning.
		// columnstore_index_update has an Excessive Grant warning whose last
		// attribute is MaxUsedMemory=0: a warning ending in a zero is kept.
		{RulePlanWarning, "spilltotempdb.sqlplan", 2, "lab/panel1/row_serial.sqlplan", []struct {
			plan string
			node int
		}{{"columnstore_index_update.sqlplan", -1}}},
		// Node 4: estimated 2,000,000 rows, 0 returned. nl_spool_dop16 has
		// exact estimates, its lazy spool replicated on 16 threads included.
		{RuleEstimateError, "lab/panel1/mixed_serial.sqlplan", 4, "lab/panel2/nl_spool_dop16.sqlplan", nil},
		// Node 6: 600,000 of 2,000,000 rows estimated, the 30% guess.
		// row_serial scans the same table with a predicate, no band.
		{RuleFixedGuess, "lab/panel1/batch_over_row.sqlplan", 6, "lab/panel1/row_serial.sqlplan", nil},
		// RID Lookup run 16,810 times. KeyLookup has a key lookup run 858 times.
		{RuleLookupMany, "compute_scalar_pass_through.sqlplan", 16, "KeyLookup.sqlplan", nil},
		// Node 5 reads 2,000,000 rows and returns 200,000. row_serial node 8
		// has a residual predicate and returns every row it reads.
		{RuleResidualScan, "lab/panel1/mixed_cpu2.sqlplan", 5, "lab/panel1/row_serial.sqlplan", nil},
		// Filter node 1 keeps 10 of 2,000,000 rows above a gather.
		// index_spool's root Filter keeps 324 rows of a small input.
		{RuleLateFilter, "lab/panel2/serial_above_gather.sqlplan", 1, "index_spool.sqlplan", nil},
		// Node 3: inner side run 600,000 times. nl_two_rows runs it twice.
		{RuleNLInnerMany, "lab/panel1/nl_many.sqlplan", 3, "lab/panel2/nl_two_rows.sqlplan", nil},
		// Eager index spool node 6. index_update has only eager table
		// spools (Halloween protection), which are not reported.
		{RuleEagerIndexSpool, "index_spool.sqlplan", 6, "index_update.sqlplan", nil},
		// Node 11: one thread of 16 did 72% of 2,000,000 rows. agg_dop2
		// splits its rows evenly over 2 threads.
		{RuleParallelSkew, "lab/panel1/row_par16.sqlplan", 11, "lab/panel2/agg_dop2.sqlplan", nil},
		// 1,395,216 KB granted, 19,736 KB used. batch_cs_dop8 used 3,464 of
		// 69,824 KB: SQL Server warns (plan-warning), but the grant is under
		// MemoryGrantMinKB, and there is no grant wait.
		{RuleMemoryGrant, "inequality_index.sqlplan", -1, "lab/panel2/batch_cs_dop8.sqlplan", nil},
		// UdfElapsedTime 69 ms. row_serial calls no UDF.
		{RuleScalarUDF, "lab/capture/scalar_udf.sqlplan", -1, "lab/panel1/row_serial.sqlplan", nil},
		// @1 compiled 12345, runtime -5. qs_hint has @a at $500 both times.
		{RuleParamMismatch, "lab/panel2/match_3.sqlplan", -1, "lab/capture/qs_hint.sqlplan", nil},
		// Sort node 7: 1 row expected under a row goal, 44,373 returned.
		// serial_sort_above_gather has row goals off by 8x at most.
		{RuleRowGoal, "lab/panel2/two_gather_union.sqlplan", 7, "lab/panel2/serial_sort_above_gather.sqlplan", nil},
		// TSQLUserDefinedFunctionsNotParallelizable. row_par16 is parallel.
		{RuleSerialPlan, "lab/capture/scalar_udf.sqlplan", -1, "lab/panel1/row_par16.sqlplan", nil},
	}
	if len(cases) != 14 {
		t.Fatalf("%d cases, want one per rule (14)", len(cases))
	}
	for _, c := range cases {
		t.Run(c.rule, func(t *testing.T) {
			fires := append([]struct {
				plan string
				node int
			}{{c.fire, c.node}}, c.also...)
			for _, want := range fires {
				found := false
				var got []int
				for _, f := range findings(t, planPath(t, want.plan)) {
					if f.RuleID != c.rule {
						continue
					}
					got = append(got, f.NodeID)
					if f.NodeID == want.node {
						found = true
					}
				}
				if !found {
					t.Errorf("%s: no %s finding on node %d (found on nodes %v)", want.plan, c.rule, want.node, got)
				}
			}
			for _, f := range findings(t, planPath(t, c.calm)) {
				if f.RuleID == c.rule {
					t.Errorf("%s: unexpected %s finding on node %d: %s", c.calm, c.rule, f.NodeID, f.Message)
				}
			}
		})
	}
}

// TestNoFindingOnExactEstimate: node 5 of nl_spool_dop16 is a lazy spool run
// once on each of 16 threads for one estimated execution. Per execution its
// estimate is exact (factor 1); its total rows are 16 times the estimate.
// Its rows matter, so only the per-execution comparison keeps it quiet.
func TestNoFindingOnExactEstimate(t *testing.T) {
	p := read(t, testcorpus.Path(t, "lab/panel2/nl_spool_dop16.sqlplan"))
	st := p.Statements[0]
	n := st.Node(5)
	if n == nil || n.ErrorFactor == nil || *n.ErrorFactor != 1 {
		t.Fatalf("node 5 error factor %v, want 1", n.ErrorFactor)
	}
	if n.ActualTotalRows == nil || *n.ActualTotalRows < MatterRows {
		t.Fatalf("node 5 total rows %v, want at least MatterRows (%d) so the rule looks at it", n.ActualTotalRows, MatterRows)
	}
	if *n.ActualTotalRows < EstimateErrorFactor*n.EstTotalRows {
		t.Fatalf("node 5 total rows %v against %v estimated: the totals no longer differ by %dx, the test proves nothing", *n.ActualTotalRows, n.EstTotalRows, EstimateErrorFactor)
	}
	for _, f := range Run(st) {
		if f.RuleID == RuleEstimateError && f.NodeID == 5 {
			t.Errorf("estimate-error on node 5: %s", f.Message)
		}
	}
}

// TestFindingsNoDDL: messages are hints, never DDL (spec 9.7, 10).
func TestFindingsNoDDL(t *testing.T) {
	total := 0
	for _, path := range testcorpus.Files(t) {
		for _, f := range findings(t, path) {
			total++
			for _, s := range []string{f.Message, f.Explanation} {
				if strings.Contains(strings.ToUpper(s), "CREATE INDEX") {
					t.Errorf("%s: %s finding on node %d contains DDL: %q", path, f.RuleID, f.NodeID, s)
				}
			}
		}
	}
	if total == 0 {
		t.Fatal("no finding on the whole corpus: nothing was checked")
	}
}
