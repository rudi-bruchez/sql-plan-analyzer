package sqlserver

import (
	"math"
	"strings"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// execNode reads a plan file (path relative to testdata/plans/sqlserver) and
// returns the node with the given id. It fails when no statement, or more
// than one statement with an operator tree, has that node id.
func execNode(t *testing.T, rel string, id int) *plan.Node {
	t.Helper()
	p := readFile(t, testcorpus.Path(t, rel))
	var hits []*plan.Node
	for _, st := range p.Statements {
		if n := st.Node(id); n != nil {
			hits = append(hits, n)
		}
	}
	if len(hits) != 1 {
		t.Fatalf("%s: %d statements have node %d, want exactly 1", rel, len(hits), id)
	}
	return hits[0]
}

func TestEstimatedExecutions(t *testing.T) {
	n := execNode(t, "lab/panel2/nl_one_per_thread.sqlplan", 6)
	if n.EstRebinds != 7 {
		t.Fatalf("node 6 EstRebinds = %v, want 7 (the fixture changed?)", n.EstRebinds)
	}
	if n.EstExecutions != 8 {
		t.Errorf("node 6 EstExecutions = %v, want 8 (1 + EstimateRebinds + EstimateRewinds)", n.EstExecutions)
	}
	if want := n.EstRows * 8; n.EstTotalRows != want {
		t.Errorf("node 6 EstTotalRows = %v, want EstRows x 8 = %v", n.EstTotalRows, want)
	}
}

// TestExecutionsByPosition checks logical executions decided by the
// operator's position (spec 8.1.3). It also pins the Exchange flag that the
// thread-local rule depends on: row_par16 node 11 is a Repartition Streams,
// node 10 is not an exchange.
func TestExecutionsByPosition(t *testing.T) {
	if n := execNode(t, "lab/panel1/row_par16.sqlplan", 11); !n.Exchange || n.LogicalOp != "Repartition Streams" {
		t.Errorf("row_par16 node 11: Exchange = %v, LogicalOp = %q, want true, Repartition Streams", n.Exchange, n.LogicalOp)
	}
	if n := execNode(t, "lab/panel1/row_par16.sqlplan", 10); n.Exchange {
		t.Errorf("row_par16 node 10 (%s): Exchange = true, want false", n.PhysicalOp)
	}
	cases := []struct {
		rel  string
		id   int
		want float64
	}{
		{"lab/panel2/nl_spool_dop16.sqlplan", 5, 16},
		{"lab/panel2/nl_one_per_thread.sqlplan", 6, 8},
		{"lab/panel2/nl_two_rows.sqlplan", 6, 2},
		{"lab/panel2/nl_par_inner.sqlplan", 5, 3},
		{"corpus/batch_hash_table_build.sqlplan", 8, 1},
		// Shared side of the rule. nl_par_inner node 2 is the outer input
		// (index 0) of Nested Loops node 1, under Gather Streams node 0: its
		// threads 1 to 8 report ActualExecutions 1 each, thread 0 reports 0,
		// and its rows add up to 1000 against EstimateRows 1000, one scan
		// shared by 8 threads: the maximum, 1 (the sum would be 8).
		{"lab/panel2/nl_par_inner.sqlplan", 2, 1},
		// adaptive_par_hash node 7 is input 0 of Hash Match node 6, itself
		// input 0 (not the third input) of Adaptive Join node 4: threads 1
		// to 4 report ActualExecutions 1 each, thread 0 reports 0, one
		// shared scan: the maximum, 1 (the sum would be 4).
		{"lab/panel2/adaptive_par_hash.sqlplan", 7, 1},
	}
	for _, c := range cases {
		n := execNode(t, c.rel, c.id)
		if n.Executions == nil {
			t.Errorf("%s node %d: Executions = nil, want %v", c.rel, c.id, c.want)
			continue
		}
		if *n.Executions != c.want {
			t.Errorf("%s node %d (%s): Executions = %v, want %v", c.rel, c.id, n.PhysicalOp, *n.Executions, c.want)
		}
	}
}

// TestKnownMissSharedScanUnderSerialLoop pins the known miss of spec 8.1.3,
// inherited from extract.py: a shared parallel scan on the inner side of a
// serial Nested Loops above a Gather Streams. The true value is 1 execution;
// the position rule gives 4 (the DOP). Change this test when a rule fixes it.
func TestKnownMissSharedScanUnderSerialLoop(t *testing.T) {
	n := execNode(t, "lab/panel2/nl_scalar_then_par.sqlplan", 14)
	if n.Executions == nil || *n.Executions != 4 {
		t.Errorf("node 14 (%s): Executions = %v, want 4 (the known miss; the true value is 1)", n.PhysicalOp, ptrStr(n.Executions))
	}
}

func TestNoFalseErrorOnExactEstimate(t *testing.T) {
	n := execNode(t, "lab/panel2/nl_spool_dop16.sqlplan", 5)
	if n.ErrorFactor == nil {
		t.Fatalf("node 5: ErrorFactor = nil, want 1")
	}
	if math.Abs(*n.ErrorFactor-1) > 0.01 {
		t.Errorf("node 5: ErrorFactor = %v, want 1 +/- 0.01 (rows per execution against EstRows, not totals)", *n.ErrorFactor)
	}

	// Below one row on both sides. No node of testdata has an estimate and
	// actual rows per execution both between 0 and 1 (scanned), so this
	// minimal serial showplan is built here: estimated 0.3 rows per
	// execution over 10 executions (9 rebinds), and 3 rows over 10 actual
	// executions, 0.3 per execution. Exact, so the factor is 1, not 3.3.
	const minimal = `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.6" Build="16.0.4255.2">
<BatchSequence><Batch><Statements>
<StmtSimple StatementId="1" StatementText="SELECT 1" StatementType="SELECT"><QueryPlan DegreeOfParallelism="1">
<RelOp NodeId="0" PhysicalOp="Clustered Index Seek" LogicalOp="Clustered Index Seek" EstimateRows="0.3" EstimateRebinds="9" EstimateRewinds="0">
<RunTimeInformation><RunTimeCountersPerThread Thread="0" ActualRows="3" ActualExecutions="10"/></RunTimeInformation>
<IndexScan/>
</RelOp>
</QueryPlan></StmtSimple>
</Statements></Batch></BatchSequence></ShowPlanXML>`
	p, err := Read(strings.NewReader(minimal), "minimal")
	if err != nil {
		t.Fatal(err)
	}
	m := p.Statements[0].Node(0)
	if m == nil || m.ActualRowsPerExecution == nil || math.Abs(*m.ActualRowsPerExecution-0.3) > 1e-9 || m.EstRows != 0.3 {
		t.Fatalf("minimal plan: node 0 not read as 0.3 rows per execution against 0.3 estimated")
	}
	if m.ErrorFactor == nil || math.Abs(*m.ErrorFactor-1) > 1e-9 {
		t.Errorf("minimal plan: ErrorFactor = %v, want 1 (0.3 against 0.3, both floored at 1 row)", ptrStr(m.ErrorFactor))
	}
}

// TestNotExecuted: corpus adaptive_join node 4 (Table Scan) reports 0
// executions on its only thread, so it has no rows per execution and no
// factor; an executed operator with 0 rows keeps a factor.
func TestNotExecuted(t *testing.T) {
	n := execNode(t, "corpus/adaptive_join.sqlplan", 4)
	if len(n.Threads) == 0 {
		t.Fatalf("node 4 has no thread counters (the fixture changed?)")
	}
	for _, th := range n.Threads {
		if th.Executions != 0 {
			t.Fatalf("node 4 thread %d: %v executions, want 0 (the fixture changed?)", th.Thread, th.Executions)
		}
	}
	if !n.NotExecuted {
		t.Errorf("node 4: NotExecuted = false, want true")
	}
	if n.ActualRowsPerExecution != nil {
		t.Errorf("node 4: ActualRowsPerExecution = %v, want nil", *n.ActualRowsPerExecution)
	}
	if n.ErrorFactor != nil {
		t.Errorf("node 4: ErrorFactor = %v, want nil", *n.ErrorFactor)
	}

	// An executed operator that returned 0 rows still gets a factor: actual
	// rows per execution are floored at 1 before the comparison. Lab
	// mixed_serial node 4 (Clustered Index Scan, serial) ran once, returned
	// 0 rows, and was estimated at 2,000,000 rows.
	z := execNode(t, "lab/panel1/mixed_serial.sqlplan", 4)
	if z.Executions == nil || *z.Executions != 1 || z.ActualTotalRows == nil || *z.ActualTotalRows != 0 || z.EstRows != 2e6 {
		t.Fatalf("mixed_serial node 4: Executions %v, rows %v, EstRows %v, want 1, 0, 2e6 (the fixture changed?)", ptrStr(z.Executions), ptrStr(z.ActualTotalRows), z.EstRows)
	}
	if z.NotExecuted || z.ActualRowsPerExecution == nil || *z.ActualRowsPerExecution != 0 {
		t.Errorf("mixed_serial node 4: NotExecuted %v, ActualRowsPerExecution %v, want false, 0", z.NotExecuted, ptrStr(z.ActualRowsPerExecution))
	}
	if z.ErrorFactor == nil || math.Abs(*z.ErrorFactor-1.0/2e6) > 1e-12 {
		t.Errorf("mixed_serial node 4: ErrorFactor = %v, want 1/2e6 (a 2,000,000x overestimate)", ptrStr(z.ErrorFactor))
	}
}

func ptrStr(p *float64) any {
	if p == nil {
		return "nil"
	}
	return *p
}
