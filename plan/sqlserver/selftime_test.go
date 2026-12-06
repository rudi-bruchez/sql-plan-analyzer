package sqlserver

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// statementByID reads a plan file (path relative to testdata/plans/sqlserver)
// and returns its statement with the given StatementId.
func statementByID(t *testing.T, rel string, id int) *plan.Statement {
	t.Helper()
	p := readFile(t, testcorpus.Path(t, rel))
	var hits []*plan.Statement
	for _, st := range p.Statements {
		if st.ID == id && len(st.Nodes) > 0 {
			hits = append(hits, st)
		}
	}
	if len(hits) != 1 {
		t.Fatalf("%s: %d statements with id %d and an operator tree, want 1", rel, len(hits), id)
	}
	return hits[0]
}

func mustNode(t *testing.T, st *plan.Statement, id int) *plan.Node {
	t.Helper()
	n := st.Node(id)
	if n == nil {
		t.Fatalf("no node %d", id)
	}
	return n
}

// near reports whether p is set and within tol of want.
func near(p *float64, want, tol float64) bool {
	return p != nil && math.Abs(*p-want) <= tol
}

func show(p *float64) string {
	if p == nil {
		return "nil"
	}
	return fmt.Sprint(*p)
}

func isSerial(st *plan.Statement) bool {
	for _, n := range st.Nodes {
		if n.Exchange {
			return false
		}
	}
	return true
}

func TestHandCheckedValues(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "expected", "hand")
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("no hand-checked file in %s", dir)
	}
	checked := 0
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Plan        string                                `json:"plan"`
			StatementID int                                   `json:"statementId"`
			Nodes       map[string]map[string]json.RawMessage `json:"nodes"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		st := statementByID(t, doc.Plan, doc.StatementID)
		for idText, fields := range doc.Nodes {
			var id int
			if _, err := fmt.Sscan(idText, &id); err != nil {
				t.Fatalf("%s: node id %q: %v", f, idText, err)
			}
			n := mustNode(t, st, id)
			for key, got := range map[string]*float64{"selfElapsedMs": n.SelfElapsedMs, "selfCpuMs": n.SelfCPUMs} {
				want, ok := fields[key]
				if !ok {
					continue
				}
				var w *float64
				if err := json.Unmarshal(want, &w); err != nil {
					t.Fatalf("%s: node %d %s: %v", f, id, key, err)
				}
				checked++
				switch {
				case w == nil && got != nil:
					t.Errorf("%s node %d: %s = %v, want nil", doc.Plan, id, key, *got)
				case w != nil && !near(got, *w, 0.5):
					t.Errorf("%s node %d: %s = %s, want %v", doc.Plan, id, key, show(got), *w)
				}
			}
		}
	}
	t.Logf("%d hand-checked values", checked)
}

func TestExchangeWait(t *testing.T) {
	st := statementByID(t, "lab/panel2/serial_above_overshoot2.sqlplan", 1)
	n := mustNode(t, st, 6)
	if !near(n.UnexplainedExchangeWaitMs, 8830, 1) {
		t.Errorf("node 6 UnexplainedExchangeWaitMs = %s, want 8830 +- 1", show(n.UnexplainedExchangeWaitMs))
	}
	if n.SelfElapsedMs != nil {
		t.Errorf("node 6 SelfElapsedMs = %v, want nil (exchange)", *n.SelfElapsedMs)
	}
}

func TestGatherCappedAtParent(t *testing.T) {
	st := statementByID(t, "lab/panel2/serial_above_overshoot2.sqlplan", 1)
	if n := mustNode(t, st, 3); !near(n.SelfCPUMs, 15, 1) {
		t.Errorf("node 3 SelfCPUMs = %s, want 15 +- 1", show(n.SelfCPUMs))
	}
	if st.ElapsedMs == nil {
		t.Fatal("statement has no ElapsedMs")
	}
	for _, n := range st.Nodes {
		if n.SelfElapsedMs != nil && *n.SelfElapsedMs > *st.ElapsedMs {
			t.Errorf("node %d SelfElapsedMs %v exceeds the statement's %v", n.ID, *n.SelfElapsedMs, *st.ElapsedMs)
		}
	}
}

func TestInconsistentCounters(t *testing.T) {
	p := readFile(t, testcorpus.Find(t, "spilltotempdb.sqlplan"))
	found := false
	for _, st := range p.Statements {
		if st.Type != plan.PlanActual {
			continue
		}
		found = true
		if !st.CountersInconsistent {
			t.Errorf("statement %d: CountersInconsistent false, want true", st.ID)
		}
		if st.UnattributedCPUMs != nil {
			t.Errorf("statement %d: UnattributedCPUMs = %v, want nil", st.ID, *st.UnattributedCPUMs)
		}
	}
	if !found {
		t.Fatal("no actual statement in spilltotempdb.sqlplan")
	}
}

func TestUnattributedCPU(t *testing.T) {
	for _, c := range []struct {
		rel       string
		want, tol float64
	}{
		{"corpus/stack overflow/inequality_index.sqlplan", 20, 2},
		{"lab/panel1/batch_over_row_par.sqlplan", 7, 2},
		{"lab/panel1/mixed_cpu2.sqlplan", 1, 1},
		{"lab/panel1/row_par16.sqlplan", 667, 2},
	} {
		p := readFile(t, testcorpus.Path(t, c.rel))
		var hits []*plan.Statement
		for _, st := range p.Statements {
			if st.Type == plan.PlanActual {
				hits = append(hits, st)
			}
		}
		if len(hits) != 1 {
			t.Errorf("%s: %d actual statements, want 1", c.rel, len(hits))
			continue
		}
		if got := hits[0].UnattributedCPUMs; !near(got, c.want, c.tol) {
			t.Errorf("%s: UnattributedCPUMs = %s, want %v +- %v", c.rel, show(got), c.want, c.tol)
		}
	}
}

func TestCPUInvariant(t *testing.T) {
	checked := 0
	for _, f := range testcorpus.Files(t) {
		p := readFile(t, f)
		name := filepath.Base(f)
		for _, st := range p.Statements {
			if st.Type != plan.PlanActual || st.ElapsedMs == nil || st.CountersInconsistent {
				continue
			}
			checked++
			if st.ArithmeticWarning {
				t.Errorf("%s statement %d: ArithmeticWarning set (unattributed CPU %s)", name, st.ID, show(st.UnattributedCPUMs))
			}
			if !isSerial(st) {
				continue
			}
			var sum float64
			for _, n := range st.Nodes {
				if n.SelfElapsedMs != nil {
					sum += *n.SelfElapsedMs
				}
			}
			if limit := *st.ElapsedMs + float64(len(st.Nodes)); sum > limit {
				t.Errorf("%s statement %d: serial sum of self elapsed %v exceeds ElapsedMs %v plus 1 ms per operator", name, st.ID, sum, *st.ElapsedMs)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no statement checked")
	}
	t.Logf("%d statements checked", checked)
}

func TestNotActualHasNoSelfTime(t *testing.T) {
	seen := map[plan.PlanType]int{}
	for _, f := range testcorpus.Files(t) {
		p := readFile(t, f)
		name := filepath.Base(f)
		for _, st := range p.Statements {
			if st.Type == plan.PlanActual || len(st.Nodes) == 0 {
				continue
			}
			seen[st.Type]++
			if st.UnattributedCPUMs != nil || st.CountersInconsistent || st.ArithmeticWarning {
				t.Errorf("%s statement %d (%s): statement self-time fields set", name, st.ID, st.Type)
			}
			for _, n := range st.Nodes {
				if n.SelfElapsedMs != nil || n.SelfCPUMs != nil || n.ExchangeRawElapsedMs != nil || n.UnexplainedExchangeWaitMs != nil {
					t.Errorf("%s statement %d (%s) node %d: a self value is set", name, st.ID, st.Type, n.ID)
				}
			}
		}
	}
	if seen[plan.PlanEstimated] == 0 || seen[plan.PlanActualNoTimes] == 0 {
		t.Fatalf("statements seen by type: %v, want both estimated and actualNoTimes", seen)
	}
}

// tc is one RunTimeCountersPerThread of a synthetic showplan.
type tc struct {
	thread       int
	elapsed, cpu float64
}

// relOp writes a RelOp. mode is "Row" or "Batch"; no threads means no
// RunTimeInformation (a pass-through operator).
func relOp(id int, physicalOp, mode string, threads []tc, children ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<RelOp NodeId="%d" PhysicalOp="%s" LogicalOp="%s" EstimatedExecutionMode="%s" EstimateRows="1" EstimatedTotalSubtreeCost="1">`, id, physicalOp, physicalOp, mode)
	if len(threads) > 0 {
		b.WriteString("<RunTimeInformation>")
		for _, t := range threads {
			fmt.Fprintf(&b, `<RunTimeCountersPerThread Thread="%d" ActualRows="1" ActualExecutions="1" ActualElapsedms="%v" ActualCPUms="%v" ActualExecutionMode="%s"/>`, t.thread, t.elapsed, t.cpu, mode)
		}
		b.WriteString("</RunTimeInformation>")
	}
	elem := "Generic"
	if physicalOp == "Parallelism" {
		elem = "Parallelism"
	}
	fmt.Fprintf(&b, "<%s>%s</%s></RelOp>", elem, strings.Join(children, ""), elem)
	return b.String()
}

func synthetic(t *testing.T, root string) *plan.Statement {
	t.Helper()
	doc := `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.6" Build="16.0.4255.2"><BatchSequence><Batch><Statements><StmtSimple StatementId="1" StatementText="select 1" StatementType="SELECT"><QueryPlan DegreeOfParallelism="2">` +
		root + `</QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`
	p, err := Read(strings.NewReader(doc), "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Statements) != 1 || p.Statements[0].Type != plan.PlanActual {
		t.Fatalf("synthetic plan: want one actual statement")
	}
	return p.Statements[0]
}

// TestRuleIsolation covers three rules that no plan file distinguishes:
// removing any of them changes no value on any file of testdata.
func TestExchangeWaitCappedAtStatement(t *testing.T) {
	// row_par16: the root Gather Streams reports 1,144 ms on thread 0 in a
	// 574 ms statement, and its branch contributes 570 ms. Capped at the
	// statement elapsed the wait is 574 - 570 = 4 ms, not 574.
	st := statementByID(t, "lab/panel1/row_par16.sqlplan", 1)
	if st.ElapsedMs == nil || *st.ElapsedMs != 574 {
		t.Fatalf("statement elapsed = %s, want 574", show(st.ElapsedMs))
	}
	n := mustNode(t, st, 0)
	if !near(n.ExchangeRawElapsedMs, 1144, 0.01) {
		t.Errorf("node 0 raw elapsed = %s, want 1144 (the raw value is not capped)", show(n.ExchangeRawElapsedMs))
	}
	if !near(n.UnexplainedExchangeWaitMs, 4, 0.01) {
		t.Errorf("node 0 UnexplainedExchangeWaitMs = %s, want 4", show(n.UnexplainedExchangeWaitMs))
	}
}

func TestRuleIsolation(t *testing.T) {
	t.Run("a_cap_on_exchange_child", func(t *testing.T) {
		// Row mode Hash Match 0 on threads 1 and 2; children: Repartition
		// Streams 1 (above scan 2) and scan 3.
		//   node 0: t1 e100 c50, t2 e100 c50
		//   node 1: t1 e150 c10, t2 e40 c5 (t1 elapsed exceeds node 0's)
		//   node 3: t1 e20 c20,  t2 e30 c30
		// Node 1 contributes min(150,100)=100 on t1 and 40 on t2 for elapsed.
		// Self elapsed: t1 max(0, 100-100-20)=0, t2 100-40-30=30; max 30.
		// Self CPU: t1 50-10-20=20, t2 50-5-30=15; sum 35.
		// With the floor at zero the cap cannot change these two values
		// (own - min(x, own) - r and own - x - r are both negative when
		// x > own), so the cap is checked on the contribution itself, and
		// where it is observable, in the exchange wait below.
		st := synthetic(t, relOp(0, "Hash Match", "Row", []tc{{1, 100, 50}, {2, 100, 50}},
			relOp(1, "Parallelism", "Row", []tc{{1, 150, 10}, {2, 40, 5}},
				relOp(2, "Clustered Index Scan", "Row", []tc{{1, 5, 5}, {2, 5, 5}})),
			relOp(3, "Clustered Index Scan", "Row", []tc{{1, 20, 20}, {2, 30, 30}})))
		hm := mustNode(t, st, 0)
		if !near(hm.SelfElapsedMs, 30, 0.01) || !near(hm.SelfCPUMs, 35, 0.01) {
			t.Errorf("Hash Match self elapsed %s, CPU %s; want 30 and 35", show(hm.SelfElapsedMs), show(hm.SelfCPUMs))
		}
		own := map[int]float64{1: 100, 2: 100}
		got, _ := contribution(mustNode(t, st, 1), own, elapsed)
		if got[1] != 100 || got[2] != 40 {
			t.Errorf("contribution of the exchange = %v, want map[1:100 2:40] (150 capped at 100 on t1)", got)
		}
	})
	t.Run("a_cap_in_exchange_wait", func(t *testing.T) {
		// Repartition Streams 0 above a Compute Scalar 1 without counters
		// above Repartition Streams 2 above scan 3 (the shape of
		// serial_above_overshoot2 nodes 6, 7, 8).
		//   node 0: t1 e100, t2 e200
		//   node 2: t1 e150, t2 e50
		// Node 2 contributes to node 0, capped at node 0's own value:
		// t1 min(150,100)=100, t2 min(50,200)=50; maximum 100.
		// Wait = max of node 0 (200) - 100 = 100. Without the cap it would be
		// 200-150=50; capped at the pass-through node 1 instead, 200.
		st := synthetic(t, relOp(0, "Parallelism", "Row", []tc{{1, 100, 1}, {2, 200, 1}},
			relOp(1, "Compute Scalar", "Row", nil,
				relOp(2, "Parallelism", "Row", []tc{{1, 150, 1}, {2, 50, 1}},
					relOp(3, "Clustered Index Scan", "Row", []tc{{1, 10, 10}, {2, 10, 10}})))))
		if n := mustNode(t, st, 0); !near(n.UnexplainedExchangeWaitMs, 100, 0.01) {
			t.Errorf("exchange wait = %s, want 100", show(n.UnexplainedExchangeWaitMs))
		}
	})
	t.Run("a_uncapped_on_threads_parent_lacks", func(t *testing.T) {
		// Gather Streams 0 on thread 0 only (elapsed 300) above a
		// Repartition Streams on threads 1 and 2 (elapsed 280 and 270),
		// directly or through a Compute Scalar without counters. The
		// Gather has no value on threads 1 and 2, so the Repartition's
		// values are left uncapped: contributions 280 and 270, maximum 280.
		// Wait = 300 - 280 = 20. Capping at a missing value (0) would give
		// a contribution of 0 and a wait of 300.
		repartition := func(id int) string {
			return relOp(id, "Parallelism", "Row", []tc{{1, 280, 5}, {2, 270, 5}},
				relOp(id+1, "Clustered Index Scan", "Row", []tc{{1, 100, 100}, {2, 90, 90}}))
		}
		for _, c := range []struct {
			name string
			root string
		}{
			{"direct", relOp(0, "Parallelism", "Row", []tc{{0, 300, 1}}, repartition(1))},
			{"through_compute_scalar", relOp(0, "Parallelism", "Row", []tc{{0, 300, 1}},
				relOp(1, "Compute Scalar", "Row", nil, repartition(2)))},
		} {
			st := synthetic(t, c.root)
			if n := mustNode(t, st, 0); !near(n.UnexplainedExchangeWaitMs, 20, 0.01) {
				t.Errorf("%s: Gather wait = %s, want 20", c.name, show(n.UnexplainedExchangeWaitMs))
			}
		}
	})
	t.Run("b_thread0_excluded", func(t *testing.T) {
		// A leaf of a parallel zone: thread 0 elapsed 500, threads 1 and 2
		// 100 and 120. Self elapsed is the maximum over threads other than
		// 0: 120. CPU sums all threads: 0+90+110 = 200.
		st := synthetic(t, relOp(0, "Parallelism", "Row", []tc{{0, 600, 1}},
			relOp(1, "Clustered Index Scan", "Row", []tc{{0, 500, 0}, {1, 100, 90}, {2, 120, 110}})))
		n := mustNode(t, st, 1)
		if !near(n.SelfElapsedMs, 120, 0.01) {
			t.Errorf("leaf self elapsed = %s, want 120", show(n.SelfElapsedMs))
		}
		if !near(n.SelfCPUMs, 200, 0.01) {
			t.Errorf("leaf self CPU = %s, want 200", show(n.SelfCPUMs))
		}
	})
	t.Run("c_exchange_under_batch", func(t *testing.T) {
		// Row mode Sort 0 above batch Hash Match 1 above Repartition
		// Streams 2 above batch scan 3.
		//   node 0: t1 e500, t2 e400
		//   node 1: t1 e100, t2 e50
		//   node 2: t1 e150, t2 e200
		//   node 3: t1 e120, t2 e90
		// The zone of node 1 adds node 2's consumer value, not node 3's:
		// t1 100+150=250, t2 50+200=250. Sort self: t1 500-250=250,
		// t2 400-250=150; max 250. Without node 2 it would be 400; with
		// the branch below (node 3) instead, 280; with both, 130.
		st := synthetic(t, relOp(0, "Sort", "Row", []tc{{1, 500, 500}, {2, 400, 400}},
			relOp(1, "Hash Match", "Batch", []tc{{1, 100, 100}, {2, 50, 50}},
				relOp(2, "Parallelism", "Row", []tc{{1, 150, 150}, {2, 200, 200}},
					relOp(3, "Clustered Index Scan", "Batch", []tc{{1, 120, 120}, {2, 90, 90}})))))
		if n := mustNode(t, st, 0); !near(n.SelfElapsedMs, 250, 0.01) {
			t.Errorf("Sort self elapsed = %s, want 250", show(n.SelfElapsedMs))
		}
		if n := mustNode(t, st, 1); !near(n.SelfElapsedMs, 100, 0.01) {
			t.Errorf("batch Hash Match self elapsed = %s, want 100 (its own value)", show(n.SelfElapsedMs))
		}
	})
}

// TestExchangeWaitListed: an exchange wait is listed as its own Top
// Operations row when it exceeds 10 % of the statement elapsed (spec 8.1.2).
func TestExchangeWaitListed(t *testing.T) {
	cases := []struct {
		rel  string
		want []int
	}{
		// row_par16: 574 ms; node 11 waits 503 ms, node 0 4 ms, node 6 1 ms.
		{"lab/panel1/row_par16.sqlplan", []int{11}},
		// serial_above_overshoot2: 12,131 ms; nodes 6 (8,830), 4 (1,926) and
		// 11 (1,638) are above 1,213.1 ms, node 16 (554) is not.
		{"lab/panel2/serial_above_overshoot2.sqlplan", []int{4, 6, 11}},
	}
	for _, c := range cases {
		st := statementByID(t, c.rel, 1)
		var got []int
		for _, n := range st.Nodes {
			if n.ExchangeWaitListed {
				got = append(got, n.ID)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: listed exchange waits %v, want %v", c.rel, got, c.want)
		}
	}
}

// syntheticTimes is synthetic with a QueryTimeStats of the given CPU and
// elapsed times.
func syntheticTimes(t *testing.T, root string, cpuMs, elapsedMs int) *plan.Statement {
	t.Helper()
	doc := fmt.Sprintf(`<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.6" Build="16.0.4255.2"><BatchSequence><Batch><Statements><StmtSimple StatementId="1" StatementText="select 1" StatementType="SELECT"><QueryPlan DegreeOfParallelism="1"><QueryTimeStats CpuTime="%d" ElapsedTime="%d"/>`, cpuMs, elapsedMs) +
		root + `</QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`
	p, err := Read(strings.NewReader(doc), "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Statements) != 1 || p.Statements[0].Type != plan.PlanActual {
		t.Fatalf("synthetic plan: want one actual statement")
	}
	return p.Statements[0]
}

// TestUnattributedCPUListed: a negative unattributed CPU within rounding is
// kept as a value but never listed (spec 8.1.2, "never a negative value");
// 0 and above are listed.
func TestUnattributedCPUListed(t *testing.T) {
	op := relOp(0, "Sort", "Row", []tc{{0, 10, 10}})
	for _, c := range []struct {
		cpu    int
		want   float64
		listed bool
	}{{9, -1, false}, {10, 0, true}, {12, 2, true}} {
		st := syntheticTimes(t, op, c.cpu, 10)
		if st.CountersInconsistent {
			t.Fatalf("CpuTime %d: counters inconsistent, want consistent (within the 1 ms tolerance)", c.cpu)
		}
		if !near(st.UnattributedCPUMs, c.want, 1e-9) {
			t.Errorf("CpuTime %d: UnattributedCPUMs = %s, want %v", c.cpu, show(st.UnattributedCPUMs), c.want)
		}
		if st.UnattributedCPUListed != c.listed {
			t.Errorf("CpuTime %d: UnattributedCPUListed = %v, want %v", c.cpu, st.UnattributedCPUListed, c.listed)
		}
		if !c.listed && st.UnattributedCPUShare != nil {
			t.Errorf("CpuTime %d: UnattributedCPUShare = %v, want nil when not listed", c.cpu, *st.UnattributedCPUShare)
		}
	}
	// Inconsistent counters: never listed.
	if st := statementByID(t, "corpus/spilltotempdb.sqlplan", 1); st.CountersInconsistent && st.UnattributedCPUListed {
		t.Errorf("spilltotempdb: inconsistent counters but the unattributed CPU is listed")
	}
}

// rawOp writes a RelOp whose RunTimeCountersPerThread elements carry the
// given attributes verbatim, so a test can leave out a time counter. No
// threads means no RunTimeInformation (a pass-through operator).
func rawOp(id int, physicalOp string, threads []string, children ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<RelOp NodeId="%d" PhysicalOp="%s" LogicalOp="%s" EstimatedExecutionMode="Row" EstimateRows="1" EstimatedTotalSubtreeCost="1">`, id, physicalOp, physicalOp)
	if len(threads) > 0 {
		b.WriteString("<RunTimeInformation>")
		for _, t := range threads {
			fmt.Fprintf(&b, `<RunTimeCountersPerThread %s ActualExecutionMode="Row"/>`, t)
		}
		b.WriteString("</RunTimeInformation>")
	}
	elem := "Generic"
	if physicalOp == "Parallelism" {
		elem = "Parallelism"
	}
	fmt.Fprintf(&b, "<%s>%s</%s></RelOp>", elem, strings.Join(children, ""), elem)
	return b.String()
}

// timed is a thread with both time counters; untimed has rows only.
func timed(thread int, ms int) string {
	return fmt.Sprintf(`Thread="%d" ActualRows="1" ActualExecutions="1" ActualElapsedms="%d" ActualCPUms="%d"`, thread, ms, ms)
}

func untimed(thread int) string {
	return fmt.Sprintf(`Thread="%d" ActualRows="1" ActualExecutions="1"`, thread)
}

// TestHarmSelfTimeChildWithoutTime: a child with counters but no time
// counter leaves the parent's self time unknown, not equal to its whole
// cumulative value.
func TestHarmSelfTimeChildWithoutTime(t *testing.T) {
	st := syntheticTimes(t, rawOp(0, "Sort", []string{timed(0, 1000)},
		rawOp(1, "Table Scan", []string{untimed(0)})), 1000, 1000)
	n := mustNode(t, st, 0)
	if n.SelfElapsedMs != nil || n.SelfCPUMs != nil {
		t.Errorf("Sort self elapsed %s, CPU %s; want nil and nil", show(n.SelfElapsedMs), show(n.SelfCPUMs))
	}
	if st.CountersInconsistent {
		t.Error("CountersInconsistent = true, want false")
	}
}

// TestHarmSelfTimeThroughPassThrough: the same through a Compute Scalar
// without counters.
func TestHarmSelfTimeThroughPassThrough(t *testing.T) {
	st := syntheticTimes(t, rawOp(0, "Sort", []string{timed(0, 1000)},
		rawOp(1, "Compute Scalar", nil,
			rawOp(2, "Table Scan", []string{untimed(0)}))), 1000, 1000)
	n := mustNode(t, st, 0)
	if n.SelfElapsedMs != nil || n.SelfCPUMs != nil {
		t.Errorf("Sort self elapsed %s, CPU %s; want nil and nil", show(n.SelfElapsedMs), show(n.SelfCPUMs))
	}
	if st.CountersInconsistent {
		t.Error("CountersInconsistent = true, want false")
	}
}

// TestHarmSelfTimePartialThreads: a child with the time on thread 1 and
// not on thread 2 leaves the parent's self elapsed unknown.
func TestHarmSelfTimePartialThreads(t *testing.T) {
	st := synthetic(t, rawOp(0, "Parallelism", []string{timed(0, 1000)},
		rawOp(1, "Sort", []string{timed(1, 800), timed(2, 800)},
			rawOp(2, "Table Scan", []string{timed(1, 300), untimed(2)}))))
	n := mustNode(t, st, 1)
	if n.SelfElapsedMs != nil {
		t.Errorf("Sort self elapsed %s, want nil", show(n.SelfElapsedMs))
	}
}

// TestHarmSelfTimeExchangeWait: the wait of a Gather Streams is not computed
// from the threads of its child that have a time.
func TestHarmSelfTimeExchangeWait(t *testing.T) {
	st := synthetic(t, rawOp(0, "Parallelism", []string{timed(1, 1000), timed(2, 1000)},
		rawOp(1, "Table Scan", []string{timed(1, 400), untimed(2)})))
	n := mustNode(t, st, 0)
	if n.UnexplainedExchangeWaitMs != nil {
		t.Errorf("UnexplainedExchangeWaitMs = %s, want nil", show(n.UnexplainedExchangeWaitMs))
	}
}

// TestHarmSelfTimeOwnPartialThreads: an operator lacking the time on one of
// its own threads has no self time.
func TestHarmSelfTimeOwnPartialThreads(t *testing.T) {
	st := synthetic(t, rawOp(0, "Table Scan", []string{timed(1, 400), untimed(2)}))
	n := mustNode(t, st, 0)
	if n.SelfElapsedMs != nil || n.SelfCPUMs != nil {
		t.Errorf("scan self elapsed %s, CPU %s; want nil and nil", show(n.SelfElapsedMs), show(n.SelfCPUMs))
	}
}

// TestHarmShareNilWhenUnknown: an unknown self CPU gives no CPU share, not a
// measured 0 %.
func TestHarmShareNilWhenUnknown(t *testing.T) {
	st := synthetic(t, rawOp(0, "Concatenation", nil,
		rawOp(1, "Table Scan", []string{timed(1, 400), untimed(2)}),
		rawOp(2, "Table Scan", []string{timed(1, 500), timed(2, 500)})))
	first, second := mustNode(t, st, 1), mustNode(t, st, 2)
	if first.CPUShare != nil {
		t.Errorf("first scan CPUShare = %s, want nil", show(first.CPUShare))
	}
	if first.CombinedShare != nil {
		t.Errorf("first scan CombinedShare = %s, want nil (no I/O share either)", show(first.CombinedShare))
	}
	// The statement has no QueryTimeStats: the basis would be the sum of
	// self CPU, which the first scan's unknown CPU makes partial, so the
	// second scan has no CPU share either (final review ruling).
	if second.CPUShare != nil || second.CombinedShare != nil {
		t.Errorf("second scan CPUShare = %s, CombinedShare = %s; want nil and nil (the sum of self CPU is partial)", show(second.CPUShare), show(second.CombinedShare))
	}
	if st.ShareBasis != shareBasisSumSelfCPUUnknown {
		t.Errorf("ShareBasis = %q, want %q", st.ShareBasis, shareBasisSumSelfCPUUnknown)
	}
	// On the statement's CpuTime the denominator is measured: the shares of
	// the nodes whose self CPU is known stay.
	st = syntheticTimes(t, rawOp(0, "Concatenation", nil,
		rawOp(1, "Table Scan", []string{timed(0, 400)}),
		rawOp(2, "Table Scan", []string{untimed(0)})), 1000, 1000)
	if n := mustNode(t, st, 1); !near(n.CPUShare, 0.4, 1e-9) {
		t.Errorf("on CpuTime, known scan CPUShare = %s, want 0.4", show(n.CPUShare))
	}
	if n := mustNode(t, st, 2); n.CPUShare != nil {
		t.Errorf("on CpuTime, unknown scan CPUShare = %s, want nil", show(n.CPUShare))
	}
}

// TestHarmSharePartialSum: the final review's shape. No QueryTimeStats, a
// Concatenation at 1e8 ms of CPU over three scans, the second without CPU:
// the Concatenation's self CPU is unknown, so the sum of self CPU would be
// 41 ms and the first scan would show a 97.6 % share of a statement where
// it did almost nothing. No node has a CPU, combined or segment CPU share.
func TestHarmSharePartialSum(t *testing.T) {
	st := synthetic(t, rawOp(0, "Concatenation", []string{timed(0, 100000000)},
		rawOp(1, "Table Scan", []string{timed(0, 40) + ` ActualLogicalReads="10"`}),
		rawOp(2, "Table Scan", []string{untimed(0) + ` ActualLogicalReads="10"`}),
		rawOp(3, "Table Scan", []string{timed(0, 1) + ` ActualLogicalReads="10"`})))
	if c := mustNode(t, st, 0); c.SelfCPUMs != nil {
		t.Fatalf("Concatenation self CPU %s, want nil (scan 2 has no CPU)", show(c.SelfCPUMs))
	}
	if st.ShareBasis != shareBasisSumSelfCPUUnknown {
		t.Errorf("ShareBasis = %q, want %q", st.ShareBasis, shareBasisSumSelfCPUUnknown)
	}
	// The I/O shares stay (their sum is measured), and a combined share
	// would be the I/O share alone: the scans have one.
	if n := mustNode(t, st, 1); n.IOShare == nil {
		t.Error("scan 1 IOShare = nil, want a value")
	}
	for _, n := range st.Nodes {
		if n.CPUShare != nil || n.CombinedShare != nil || n.SegmentCPUShare != nil || n.SegmentCombinedShare != nil {
			t.Errorf("node %d: CPU share %s, combined %s, segment CPU %s, segment combined %s; want all nil",
				n.ID, show(n.CPUShare), show(n.CombinedShare), show(n.SegmentCPUShare), show(n.SegmentCombinedShare))
		}
	}
}

// TestHarmSelfTimeUnchanged: with every time counter present the self time
// is the parent's minus the child's, as before.
func TestHarmSelfTimeUnchanged(t *testing.T) {
	st := synthetic(t, rawOp(0, "Sort", []string{timed(0, 1000)},
		rawOp(1, "Table Scan", []string{timed(0, 400)})))
	n := mustNode(t, st, 0)
	if !near(n.SelfElapsedMs, 600, 0.01) || !near(n.SelfCPUMs, 600, 0.01) {
		t.Errorf("Sort self elapsed %s, CPU %s; want 600 and 600", show(n.SelfElapsedMs), show(n.SelfCPUMs))
	}
}

// TestHarmSelfTimeExchangeOwnElapsed: an exchange lacking the elapsed time
// on one of its own threads has neither a raw elapsed nor a wait.
func TestHarmSelfTimeExchangeOwnElapsed(t *testing.T) {
	st := synthetic(t, rawOp(0, "Parallelism", []string{timed(0, 1000), untimed(1)},
		rawOp(1, "Table Scan", []string{timed(1, 400)})))
	n := mustNode(t, st, 0)
	if n.UnexplainedExchangeWaitMs != nil || n.ExchangeRawElapsedMs != nil {
		t.Errorf("wait %s, raw elapsed %s; want nil and nil", show(n.UnexplainedExchangeWaitMs), show(n.ExchangeRawElapsedMs))
	}
}

// TestHarmSelfTimeExchangeOwnCPU: an exchange lacking the CPU time on one of
// its own threads has no self CPU.
func TestHarmSelfTimeExchangeOwnCPU(t *testing.T) {
	st := synthetic(t, rawOp(0, "Parallelism", []string{timed(1, 1000), untimed(2)},
		rawOp(1, "Table Scan", []string{timed(1, 400), timed(2, 400)})))
	if n := mustNode(t, st, 0); n.SelfCPUMs != nil {
		t.Errorf("exchange self CPU %s, want nil", show(n.SelfCPUMs))
	}
}

// batchMode turns the row mode RelOps written by rawOp into batch mode ones.
func batchMode(s string) string {
	return strings.NewReplacer(`EstimatedExecutionMode="Row"`, `EstimatedExecutionMode="Batch"`, `ActualExecutionMode="Row"`, `ActualExecutionMode="Batch"`).Replace(s)
}

// TestHarmSelfTimeBatchZone: an untimed operator below a batch zone leaves
// the row mode parent above the zone without a self time.
func TestHarmSelfTimeBatchZone(t *testing.T) {
	hm := strings.Replace(batchMode(rawOp(1, "Hash Match", []string{timed(0, 300)}, "CHILD")),
		"CHILD", rawOp(2, "Table Scan", []string{untimed(0)}), 1)
	st := synthetic(t, rawOp(0, "Sort", []string{timed(0, 1000)}, hm))
	if n := mustNode(t, st, 0); n.SelfElapsedMs != nil || n.SelfCPUMs != nil {
		t.Errorf("Sort self elapsed %s, CPU %s; want nil and nil", show(n.SelfElapsedMs), show(n.SelfCPUMs))
	}
}

// TestHarmSelfTimeSegmentCPU: a subtree holding an operator whose self CPU is
// unknown has no segment CPU and no segment CPU or combined share, even when
// the segment root's own CPU is known (an exchange reads only its own
// threads).
func TestHarmSelfTimeSegmentCPU(t *testing.T) {
	st := syntheticTimes(t, rawOp(0, "Parallelism", []string{timed(0, 100)},
		rawOp(1, "Table Scan", []string{timed(1, 500), untimed(2)})), 1000, 1000)
	x := mustNode(t, st, 0)
	if !near(x.SelfCPUMs, 100, 0.01) {
		t.Fatalf("exchange self CPU %s, want 100", show(x.SelfCPUMs))
	}
	if x.SegmentCPUMs != nil {
		t.Errorf("SegmentCPUMs = %s, want nil", show(x.SegmentCPUMs))
	}
	if x.SegmentCPUShare != nil {
		t.Errorf("SegmentCPUShare = %s, want nil", show(x.SegmentCPUShare))
	}
	if x.SegmentCombinedShare != nil {
		t.Errorf("SegmentCombinedShare = %s, want nil", show(x.SegmentCombinedShare))
	}
}

// TestHarmSelfTimeUnattributedCPU: an operator whose self CPU is unknown
// leaves the unattributed CPU unknown, not CpuTime minus a partial sum.
func TestHarmSelfTimeUnattributedCPU(t *testing.T) {
	st := syntheticTimes(t, rawOp(0, "Nested Loops", []string{timed(0, 1000)},
		rawOp(1, "Table Scan", []string{timed(0, 100)}),
		rawOp(2, "Index Seek", []string{untimed(0)})), 1000, 1000)
	if st.UnattributedCPUMs != nil || st.UnattributedCPUListed || st.UnattributedCPUShare != nil {
		t.Errorf("unattributed CPU %s, listed %v, share %s; want nil, false, nil", show(st.UnattributedCPUMs), st.UnattributedCPUListed, show(st.UnattributedCPUShare))
	}
}

// TestHarmSelfTimeCombinedShare: a node whose self CPU is unknown has no
// combined share, not its I/O share alone.
func TestHarmSelfTimeCombinedShare(t *testing.T) {
	st := syntheticTimes(t, rawOp(0, "Concatenation", nil,
		rawOp(1, "Table Scan", []string{untimed(0) + ` ActualLogicalReads="10"`}),
		rawOp(2, "Table Scan", []string{timed(0, 500) + ` ActualLogicalReads="10"`})), 1000, 1000)
	a, b := mustNode(t, st, 1), mustNode(t, st, 2)
	if a.IOShare == nil {
		t.Fatal("first scan IOShare = nil, want a value")
	}
	if a.CombinedShare != nil {
		t.Errorf("first scan CombinedShare = %s, want nil", show(a.CombinedShare))
	}
	if b.CombinedShare == nil {
		t.Error("second scan CombinedShare = nil, want a value")
	}
}
