package sqlserver

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

func readFile(t *testing.T, path string) *plan.Plan {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := Read(f, path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return p
}

// corpusFiles returns the files of the public corpus (corpus/ subfolder).
func corpusFiles(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, f := range testcorpus.Files(t) {
		if strings.Contains(filepath.ToSlash(f), "/sqlserver/corpus/") {
			out = append(out, f)
		}
	}
	return out
}

// checkTree verifies node ids are unique per statement and every non-root
// ParentID names a node of the same statement.
func checkTree(t *testing.T, name string, p *plan.Plan) {
	t.Helper()
	for _, st := range p.Statements {
		seen := map[int]bool{}
		for _, n := range st.Nodes {
			if seen[n.ID] {
				t.Errorf("%s: statement %d: node id %d repeated", name, st.Index, n.ID)
			}
			seen[n.ID] = true
		}
		for i, n := range st.Nodes {
			if i == 0 {
				if n.ParentID != -1 {
					t.Errorf("%s: statement %d: root %d has ParentID %d", name, st.Index, n.ID, n.ParentID)
				}
				continue
			}
			if !seen[n.ParentID] {
				t.Errorf("%s: statement %d: node %d has ParentID %d, not a node of the statement", name, st.Index, n.ID, n.ParentID)
			}
		}
	}
}

func TestReadRejectsNonPlans(t *testing.T) {
	raw, err := os.ReadFile(testcorpus.Find(t, "spilltotempdb.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name        string
		in          []byte
		notShowplan bool
	}{
		{"empty", nil, false},
		{"truncated", raw[:1000], false},
		{"html", []byte("<html/>"), true},
		{"postgres json", []byte(`[{"Plan":{}}]`), true},
	}
	for _, c := range cases {
		p, err := Read(bytes.NewReader(c.in), c.name)
		if err == nil {
			t.Errorf("%s: no error, plan %+v", c.name, p)
			continue
		}
		if c.notShowplan && !errors.Is(err, ErrNotShowplan) {
			t.Errorf("%s: error %v does not wrap ErrNotShowplan", c.name, err)
		}
	}
}

type zeros struct{}

func (zeros) Read(b []byte) (int, error) {
	clear(b)
	return len(b), nil
}

func TestReadRefusesHugeFile(t *testing.T) {
	_, err := Read(io.LimitReader(zeros{}, MaxPlanBytes+1), "huge")
	if err == nil || !strings.Contains(err.Error(), "64 MiB") {
		t.Fatalf("want an error naming 64 MiB, got %v", err)
	}
}

func TestReadWholeCorpus(t *testing.T) {
	files := testcorpus.Files(t)
	for _, f := range files {
		p := readFile(t, f)
		if len(p.Statements) == 0 {
			t.Errorf("%s: no statement", f)
		}
		checkTree(t, f, p)
	}
	t.Logf("%d files read", len(files))
}

func TestPlanTypes(t *testing.T) {
	files := corpusFiles(t)
	if len(files) != 56 {
		t.Fatalf("corpus has %d files, want 56", len(files))
	}
	withActual := 0
	for _, f := range files {
		for _, st := range readFile(t, f).Statements {
			if st.Type == plan.PlanActual {
				withActual++
				break
			}
		}
	}
	if withActual != 21 {
		t.Errorf("%d corpus files have an actual statement, want 21", withActual)
	}
}

func TestStatementsWithoutRelOp(t *testing.T) {
	cases := []struct{ path, kind, stype string }{
		{testcorpus.Find(t, "StmtUseDb.sqlplan"), "StmtUseDb", ""},
		{testcorpus.Path(t, "lab/capture/psp_dispatcher.sqlplan"), "StmtSimple", "MULTIPLE PLAN"},
		{testcorpus.Find(t, "StmtCond.sqlplan"), "StmtCond", ""},
	}
	for _, c := range cases {
		p := readFile(t, c.path)
		found := false
		for _, st := range p.Statements {
			if st.Kind != c.kind || len(st.Nodes) != 0 {
				continue
			}
			found = true
			if st.Root() != nil {
				t.Errorf("%s: statement %d has no nodes but Root() is not nil", c.path, st.Index)
			}
			if st.Type != plan.PlanEstimated && c.stype == "" {
				t.Errorf("%s: statement %d without operators has type %q", c.path, st.Index, st.Type)
			}
		}
		if !found {
			t.Errorf("%s: no %s statement without operator tree", c.path, c.kind)
		}
	}
}

func TestQueryTimeStatsAbsent(t *testing.T) {
	missing := 0
	for _, f := range corpusFiles(t) {
		for _, st := range readFile(t, f).Statements {
			if st.Type != plan.PlanEstimated && st.ElapsedMs == nil {
				missing++
				if st.CPUMs != nil {
					t.Errorf("%s: statement %d has CPU without elapsed", f, st.Index)
				}
			}
		}
	}
	if missing != 26 {
		t.Errorf("%d actual corpus statements without QueryTimeStats, want 26", missing)
	}
}

func TestCursorOperations(t *testing.T) {
	path := testcorpus.Find(t, "Keyset Cursor.sqlplan")
	p := readFile(t, path)
	checkTree(t, path, p)
	var cursor *plan.Statement
	var ops []*plan.Statement
	for _, st := range p.Statements {
		if st.Kind != "CursorOperation" {
			continue
		}
		parent := p.Statements[st.ParentIndex]
		if parent.Kind != "StmtCursor" {
			t.Fatalf("CursorOperation %d has parent kind %q", st.Index, parent.Kind)
		}
		if cursor != nil && cursor != parent {
			t.Fatalf("operations under two cursor statements")
		}
		cursor = parent
		ops = append(ops, st)
	}
	if cursor == nil {
		t.Fatal("no CursorOperation statement")
	}
	if len(cursor.Nodes) != 0 {
		t.Errorf("the StmtCursor statement has %d nodes, want 0", len(cursor.Nodes))
	}
	if len(ops) != 2 || ops[0].Text != "PopulateQuery" || ops[1].Text != "FetchQuery" {
		t.Fatalf("operations = %d, want PopulateQuery then FetchQuery", len(ops))
	}
	for _, op := range ops {
		if len(op.Nodes) == 0 {
			t.Errorf("%s has no nodes", op.Text)
		}
	}
	// A cursor operation costs its own operator tree, not the cursor's
	// StatementSubTreeCost (which would be counted once per operation).
	for i, want := range []float64{0.0246729, 0.0165768} {
		if op := ops[i]; op.EstimatedCost != op.Root().SubtreeCost || math.Abs(op.EstimatedCost-want) > 1e-9 {
			t.Errorf("%s EstimatedCost = %v, want its root's subtree cost %v", op.Text, op.EstimatedCost, want)
		}
	}
}

func TestIdentifiers(t *testing.T) {
	some := func(path string, ok func(*plan.Statement) bool) bool {
		for _, st := range readFile(t, path).Statements {
			if ok(st) {
				return true
			}
		}
		return false
	}
	if !some(testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"), func(st *plan.Statement) bool {
		return st.QueryHash != "" && st.StatementSqlHandle != ""
	}) {
		t.Error("row_par16: no statement with QueryHash and StatementSqlHandle")
	}
	if !some(testcorpus.Path(t, "lab/panel2/match_1.sqlplan"), func(st *plan.Statement) bool {
		return st.ParameterizationType == "2" && st.AutoParameterized
	}) {
		t.Error("match_1: no auto-parameterized statement of type 2")
	}
	if !some(testcorpus.Path(t, "lab/panel2/match_2.sqlplan"), func(st *plan.Statement) bool {
		return st.ParameterizationType == "0" && !st.AutoParameterized
	}) {
		t.Error("match_2: no statement of type 0 that is not auto-parameterized")
	}
	p := readFile(t, testcorpus.Path(t, "lab/capture/batch_comments.sqlplan"))
	var st1 *plan.Statement
	for _, st := range p.Statements {
		if st.ID == 1 {
			st1 = st
		}
	}
	if st1 == nil {
		t.Fatal("batch_comments: no statement 1")
	}
	if st1.Type != plan.PlanEstimated || st1.ParameterizationType != "" || st1.ParameterizedText == "" || !st1.AutoParameterized {
		t.Errorf("batch_comments statement 1: type %q, parameterization %q, parameterized text %q, auto %v",
			st1.Type, st1.ParameterizationType, st1.ParameterizedText, st1.AutoParameterized)
	}
}

func TestTruncationFlag(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/panel1/long_statement.sqlplan"))
	truncated := 0
	for _, st := range p.Statements {
		if st.TextTruncated {
			truncated++
			t.Logf("long_statement: statement %d, %d characters", st.Index, utf8.RuneCountInString(st.Text))
		}
	}
	if truncated == 0 {
		t.Error("long_statement: no truncated statement")
	}
	p = readFile(t, testcorpus.Path(t, "lab/panel1/txt_est.xml"))
	if len(p.Statements) == 0 {
		t.Fatal("txt_est: no statement")
	}
	for _, st := range p.Statements {
		if st.TextTruncated {
			t.Errorf("txt_est: statement %d (%d characters) is marked truncated", st.Index, utf8.RuneCountInString(st.Text))
		}
	}
}

func TestThreadCounters(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	var n *plan.Node
	for _, st := range p.Statements {
		if x := st.Node(11); x != nil {
			n = x
		}
	}
	if n == nil {
		t.Fatal("row_par16: no node 11")
	}
	if len(n.Threads) != 17 {
		t.Fatalf("node 11 has %d thread entries, want 17", len(n.Threads))
	}
	for _, th := range n.Threads {
		if th.Thread == 14 {
			if th.Rows != 1440000 {
				t.Errorf("node 11 thread 14: Rows = %v, want 1440000", th.Rows)
			}
			return
		}
	}
	t.Error("node 11 has no thread 14")
}

// TestStatementAttributes: the QueryPlan attributes are kept on the statement
// as QueryPlan.<name>, with the value written in the XML (scalar_udf.sqlplan:
// NonParallelPlanReason="TSQLUserDefinedFunctionsNotParallelizable").
func TestStatementAttributes(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/capture/scalar_udf.sqlplan"))
	got := ""
	for _, a := range p.Statements[0].Attributes {
		if a.Name == "QueryPlan.NonParallelPlanReason" {
			got = a.Value
		}
	}
	if got != "TSQLUserDefinedFunctionsNotParallelizable" {
		t.Errorf("QueryPlan.NonParallelPlanReason = %q, want TSQLUserDefinedFunctionsNotParallelizable", got)
	}
}

// TestOutputList: a node keeps its OutputList columns, written as SSMS
// writes them (row_par16 node 0: the Gather Streams outputs s.name and the
// two aggregates).
func TestOutputList(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	n := p.Statements[0].Node(0)
	if n == nil {
		t.Fatal("row_par16: no node 0")
	}
	want := []string{"[spa_review_fable].[dbo].[small].[name] as [s].[name]", "[Expr1002]", "[Expr1003]"}
	if !slices.Equal(n.OutputList, want) {
		t.Errorf("node 0 OutputList = %q, want %q", n.OutputList, want)
	}
}

// TestMemoryFractions: the MemoryFractions of a node are kept as attributes,
// so the properties panel leaves nothing out (row_par16 node 1, a Sort:
// Input="0.428571" Output="1").
func TestMemoryFractions(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	n := p.Statements[0].Node(1)
	got := map[string]string{}
	for _, a := range n.Attributes {
		got[a.Name] = a.Value
	}
	if got["MemoryFractions.Input"] != "0.428571" || got["MemoryFractions.Output"] != "1" {
		t.Errorf("node 1 memory fractions: Input %q Output %q, want 0.428571 and 1", got["MemoryFractions.Input"], got["MemoryFractions.Output"])
	}
}

// TestBusiestThread: the busiest thread is the worker thread with the most
// actual rows, the lowest number on a tie; the coordinator (thread 0) is not
// a candidate, and a node with fewer than two worker threads has none.
func TestBusiestThread(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	st := p.Statements[0]
	for id, want := range map[int]int{11: 14, 1: 1} {
		// node 11: thread 14 has 1,440,000 rows; node 1 (Sort): threads 1
		// and 11 both have 25 rows, the most.
		if got := st.Node(id).BusiestThread; got == nil || *got != want {
			t.Errorf("node %d BusiestThread = %s, want %d", id, fmtThread(got), want)
		}
	}
	if got := st.Node(0).BusiestThread; got != nil {
		t.Errorf("node 0 (thread 0 only) BusiestThread = %d, want none", *got)
	}
	tc := func(thread int, rows float64) plan.ThreadCounters {
		return plan.ThreadCounters{Thread: thread, Rows: rows}
	}
	for _, c := range []struct {
		name string
		ts   []plan.ThreadCounters
		want int // -1: none
	}{
		{"coordinator busiest", []plan.ThreadCounters{tc(0, 100), tc(1, 5), tc(2, 6)}, 2},
		{"one worker", []plan.ThreadCounters{tc(0, 0), tc(1, 5)}, -1},
		{"no rows", []plan.ThreadCounters{tc(1, 0), tc(2, 0)}, -1},
		{"tie", []plan.ThreadCounters{tc(3, 7), tc(2, 7), tc(1, 1)}, 2},
	} {
		got := busiestThread(c.ts)
		if (c.want < 0) != (got == nil) || (got != nil && *got != c.want) {
			shown := "none"
			if got != nil {
				shown = fmt.Sprint(*got)
			}
			t.Errorf("%s: busiestThread = %s, want %d", c.name, shown, c.want)
		}
	}
}

func fmtThread(p *int) string {
	if p == nil {
		return "none"
	}
	return fmt.Sprint(*p)
}

// TestOutputSources: each output column names the deepest operator below
// that outputs it (row_par16: s.name comes from the scan of small, node 9;
// Expr1002 from the Compute Scalar, node 3; Expr1003 from the Stream
// Aggregate, node 4), and -1 when no operator below outputs it.
func TestOutputSources(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	st := p.Statements[0]
	for id, want := range map[int][]int{0: {9, 3, 4}, 10: {13, -1, -1}, 13: {-1, -1}, 3: {9, -1, 4}} {
		n := st.Node(id)
		if !slices.Equal(n.OutputSources, want) {
			t.Errorf("node %d OutputSources = %v, want %v (columns %q)", id, n.OutputSources, want, n.OutputList)
		}
	}
}

// TestImplicitConversion: CONVERT_IMPLICIT in a defined value (row_par16
// node 3, Expr1002 = CONVERT_IMPLICIT(int,[globalagg1006],0)) or in a
// predicate (match_1 node 0) sets the flag; an explicit CONVERT (row_par16
// node 12) does not.
func TestImplicitConversion(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	st := p.Statements[0]
	for id, want := range map[int]bool{3: true, 12: false, 13: false, 0: false} {
		if got := st.Node(id).ImplicitConversion; got != want {
			t.Errorf("row_par16 node %d ImplicitConversion = %v, want %v", id, got, want)
		}
	}
	m := readFile(t, testcorpus.Path(t, "lab/panel2/match_1.sqlplan"))
	if n := m.Statements[0].Node(0); n == nil || !n.ImplicitConversion {
		t.Errorf("match_1 node 0: ImplicitConversion false, want true (CONVERT_IMPLICIT in its predicates)")
	}
}

// TestOutputSourcesRedefined: window_spool's Stream Aggregate (node 3)
// defines [r].[Numeric] = ANY(...) under the name its input already has, so
// the Compute Scalar above (node 2) gets the column from node 3, and node 3
// from nobody below (its own definition), not from the scan of #Real.
func TestOutputSourcesRedefined(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "corpus/window_spool.sqlplan"))
	st := p.Statements[0]
	const col = "[tempdb].[dbo].[#Real].[Numeric] as [r].[Numeric]"
	for id, want := range map[int]int{2: 3, 3: -1} {
		n := st.Node(id)
		i := slices.Index(n.OutputList, col)
		if i < 0 {
			t.Fatalf("node %d does not output %s: %q", id, col, n.OutputList)
		}
		if n.OutputSources[i] != want {
			t.Errorf("node %d source of %s = %d, want %d", id, col, n.OutputSources[i], want)
		}
	}
}

// outputSource runs computeOutputSources on the tree holding n and returns
// the source it gives for col at n.
func outputSource(n *plan.Node, col string, defines map[*plan.Node]map[string]bool) int {
	root := n
	for root.Parent != nil {
		root = root.Parent
	}
	st := plan.NewStatement()
	var walk func(*plan.Node)
	walk = func(x *plan.Node) {
		st.Nodes = append(st.Nodes, x)
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(root)
	computeOutputSources(st, defines)
	return n.OutputSources[slices.Index(n.OutputList, col)]
}

// TestOutputSourceBranches: the search goes down only through children that
// output the column. Tree: 0 outputs c, with children 1 (outputs c, child
// 3, a read defining c) and 2 (does not output c, child 4, which does not
// either, child 5, a deeper read of the same table outputting c). The
// source of c at 0 is 3, never 5. When two children output c, the path
// stops at their parent.
func TestOutputSourceBranches(t *testing.T) {
	const c = "[dbo].[t].[c]"
	mk := func(id int, out ...string) *plan.Node {
		n := plan.NewNode()
		n.ID = id
		n.OutputList = out
		return n
	}
	link := func(p *plan.Node, kids ...*plan.Node) {
		for _, k := range kids {
			p.Children = append(p.Children, k)
			k.Parent = p
		}
	}
	n0, n1, n2, n3, n4, n5 := mk(0, c), mk(1, c), mk(2), mk(3, c), mk(4), mk(5, c)
	link(n0, n1, n2)
	link(n1, n3)
	link(n2, n4)
	link(n4, n5)
	defines := map[*plan.Node]map[string]bool{n3: {c: true}, n5: {c: true}}
	if got := outputSource(n0, c, defines); got != 3 {
		t.Errorf("source of c at node 0 = %d, want 3", got)
	}
	// Both children of a join output c: node 6 has children 7 and 8, both
	// reads outputting c; node 9 above 6 gets 6, node 6 gets none.
	n6, n7, n8, n9 := mk(6, c), mk(7, c), mk(8, c), mk(9, c)
	link(n6, n7, n8)
	link(n9, n6)
	d2 := map[*plan.Node]map[string]bool{n7: {c: true}, n8: {c: true}}
	if got := outputSource(n9, c, d2); got != 6 {
		t.Errorf("source of c at node 9 = %d, want 6", got)
	}
	if got := outputSource(n6, c, d2); got != -1 {
		t.Errorf("source of c at node 6 = %d, want -1", got)
	}
	// Without a definition below, the deepest operator on the path.
	if got := outputSource(n0, c, map[*plan.Node]map[string]bool{}); got != 3 {
		t.Errorf("source of c at node 0 without definitions = %d, want 3", got)
	}
}

// TestImplicitConversionSeek: CONVERT_IMPLICIT only in the seek keys sets
// the flag, for SeekPredicates (clustered index seek.sqlplan node 0, whose
// only CONVERT_IMPLICIT is in its seek) and for a SeekPredicateNew written
// directly under an index spool (synthetic plan).
func TestImplicitConversionSeek(t *testing.T) {
	p := readFile(t, testcorpus.Path(t, "corpus/clustered index seek.sqlplan"))
	n := p.Statements[0].Node(0)
	for _, pr := range n.Predicates {
		if pr.Kind != "seek" && strings.Contains(pr.Raw, "CONVERT_IMPLICIT") {
			t.Fatalf("node 0 has CONVERT_IMPLICIT outside its seek: %s", pr.Raw)
		}
	}
	if !n.ImplicitConversion {
		t.Error("clustered index seek node 0: ImplicitConversion false, want true (seek keys)")
	}
	const spool = `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.5"><BatchSequence><Batch><Statements>
<StmtSimple StatementText="select 1" StatementId="1" StatementType="SELECT"><QueryPlan>
<RelOp NodeId="0" PhysicalOp="Index Spool" LogicalOp="Lazy Spool" EstimateRows="1" EstimatedTotalSubtreeCost="0.01">
<OutputList><ColumnReference Column="c"/></OutputList>
<Spool><SeekPredicateNew><SeekKeys><Prefix ScanType="EQ"><RangeColumns><ColumnReference Column="c"/></RangeColumns>
<RangeExpressions><ScalarOperator ScalarString="CONVERT_IMPLICIT(int,[@p],0)"><Identifier><ColumnReference Column="@p"/></Identifier></ScalarOperator></RangeExpressions>
</Prefix></SeekKeys></SeekPredicateNew></Spool></RelOp></QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`
	sp, err := Read(strings.NewReader(spool), "spool.sqlplan")
	if err != nil {
		t.Fatal(err)
	}
	if s := sp.Statements[0].Node(0); s == nil || !s.ImplicitConversion {
		t.Errorf("index spool with CONVERT_IMPLICIT in SeekPredicateNew: ImplicitConversion false, want true")
	}
}

// fval prints a *float64 as its value, or nil.
func fval(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// attrMap returns a statement's attributes by name.
func attrMap(st *plan.Statement) map[string]string {
	m := map[string]string{}
	for _, a := range st.Attributes {
		m[a.Name] = a.Value
	}
	return m
}

// TestOverviewValues: what the Overview reads from a statement (spec 9.6).
// compute_scalar_pass_through: one wait, CXSYNC_PORT 25 ms (6 waits), in a
// 20 ms statement, so a ratio of 1.25; ThreadStat Branches 2, UsedThreads 3,
// 4 threads reserved on NUMA node 0; three StatisticsInfo; MaxUsedMemory
// 1064 of GrantedMemory 6808; nodes 5 and 9 have memory fractions, node 5
// used 536 + 440 KB over its threads.
func TestOverviewValues(t *testing.T) {
	st := readFile(t, testcorpus.Find(t, "compute_scalar_pass_through.sqlplan")).Statements[0]
	if len(st.Waits) != 1 || st.Waits[0] != (plan.Wait{Type: "CXSYNC_PORT", TimeMs: 25, Count: 6}) {
		t.Errorf("waits %+v, want one CXSYNC_PORT 25 ms 6 waits", st.Waits)
	}
	if st.WaitTotalMs == nil || *st.WaitTotalMs != 25 {
		t.Errorf("waitTotalMs %v, want 25", fval(st.WaitTotalMs))
	}
	if st.WaitRatio == nil || math.Abs(*st.WaitRatio-25.0/20) > 1e-12 {
		t.Errorf("waitRatio %v, want 1.25", fval(st.WaitRatio))
	}
	if st.PlanForced {
		t.Error("planForced on a plan without UsePlan")
	}
	a := attrMap(st)
	for k, want := range map[string]string{
		"ThreadStat.Branches": "2", "ThreadStat.UsedThreads": "3", "ThreadStat.ThreadReservation[0].ReservedThreads": "4",
		"Statement.StatementOptmLevel": "FULL", "Statement.CardinalityEstimationModelVersion": "160",
		"Statement.RetrievedFromCache": "false", "SetOptions.ARITHABORT": "false", "SetOptions.ANSI_NULLS": "true",
		"ShowPlanXML.Build": "16.0.4265.3",
	} {
		if a[k] != want {
			t.Errorf("%s = %q, want %q", k, a[k], want)
		}
	}
	if _, ok := a["Statement.StatementText"]; ok {
		t.Error("the statement text is kept as an attribute too")
	}
	if len(st.StatsUsage) != 3 || st.StatsUsage[0].Table != "[Elearning].[Activite]" || st.StatsUsage[0].Name != "[nix_activite_inscription]" ||
		st.StatsUsage[0].SamplingPercent == nil || *st.StatsUsage[0].SamplingPercent != 2.88467 {
		t.Errorf("statsUsage %+v", st.StatsUsage)
	}
	if f := st.Memory.UsedFraction; f == nil || math.Abs(*f-1064.0/6808) > 1e-12 {
		t.Errorf("memory usedFraction %v, want 1064/6808", fval(f))
	}
	var ids []int
	for _, m := range st.MemoryOperators {
		ids = append(ids, m.NodeID)
	}
	if !slices.Equal(ids, []int{5, 9}) {
		t.Fatalf("memory operators %v, want [5 9]", ids)
	}
	m := st.MemoryOperators[0]
	if m.FractionOutput == nil || *m.FractionOutput != 0.993151 || m.UsedKB == nil || *m.UsedKB != 976 ||
		m.UsedOfGrant == nil || math.Abs(*m.UsedOfGrant-976.0/6808) > 1e-12 {
		t.Errorf("node 5 memory: fractionOutput %v, usedKb %v, usedOfGrant %v; want 0.993151, 976, 976/6808", fval(m.FractionOutput), fval(m.UsedKB), fval(m.UsedOfGrant))
	}
	// The root Compute Scalar has no counters; the Stream Aggregate below it
	// returned the statement's one row.
	if st.RowsReturned == nil || *st.RowsReturned != 1 {
		t.Errorf("rowsReturned %v, want 1 (node 2, the root has no counters)", fval(st.RowsReturned))
	}
}

// TestWaitWithoutTime: a Wait whose WaitTimeMs is missing or unreadable is
// skipped, never a measured 0 ms; the other waits are kept.
func TestWaitWithoutTime(t *testing.T) {
	const xmlPlan = `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.564" Build="16.0.4265.3"><BatchSequence><Batch><Statements><StmtSimple StatementText="SELECT 1" StatementId="1" StatementType="SELECT"><QueryPlan DegreeOfParallelism="1"><WaitStats><Wait WaitType="LCK_M_X"/><Wait WaitType="LATCH_EX" WaitTimeMs="abc" WaitCount="1"/><Wait WaitType="PAGEIOLATCH_SH" WaitTimeMs="4" WaitCount="2"/></WaitStats><QueryTimeStats ElapsedTime="8" CpuTime="1"/></QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`
	p, err := Read(strings.NewReader(xmlPlan), "synthetic.sqlplan")
	if err != nil {
		t.Fatal(err)
	}
	st := p.Statements[0]
	if len(st.Waits) != 1 || st.Waits[0] != (plan.Wait{Type: "PAGEIOLATCH_SH", TimeMs: 4, Count: 2}) {
		t.Errorf("waits %+v, want only PAGEIOLATCH_SH 4 ms", st.Waits)
	}
	if st.WaitRatio == nil || *st.WaitRatio != 0.5 {
		t.Errorf("waitRatio %v, want 0.5", fval(st.WaitRatio))
	}
}

// TestParameterDiffers: Differs is set when both values are given and differ.
func TestParameterDiffers(t *testing.T) {
	st := readFile(t, testcorpus.Path(t, "lab/capture/forced_qs.sqlplan")).Statements[0]
	if len(st.Parameters) != 1 || st.Parameters[0].Differs {
		t.Errorf("forced_qs parameters %+v, want @a with equal values, Differs false", st.Parameters)
	}
}

// TestOverviewCompilationNames: the plan guide, Query Store hint,
// dispatcher and forced plan names recorded in lab/capture/README.md.
func TestOverviewCompilationNames(t *testing.T) {
	get := func(rel string) *plan.Statement {
		return readFile(t, testcorpus.Path(t, rel)).Statements[0]
	}
	if st := get("lab/capture/forced_qs.sqlplan"); !st.PlanForced {
		t.Error("forced_qs: planForced false, want true (UsePlan=1)")
	}
	if st := get("lab/capture/use_plan.sqlplan"); !st.PlanForced {
		t.Error("use_plan: planForced false, want true (UsePlan=1)")
	}
	if a := attrMap(get("lab/capture/plan_guide.sqlplan")); a["Statement.PlanGuideName"] != "pg_spa_maxdop" || a["Statement.PlanGuideDB"] != "spa_lab_capture" {
		t.Errorf("plan_guide: PlanGuideName %q, PlanGuideDB %q", a["Statement.PlanGuideName"], a["Statement.PlanGuideDB"])
	}
	if a := attrMap(get("lab/capture/qs_hint.sqlplan")); a["Statement.QueryStoreStatementHintSource"] != "User" || a["Statement.QueryStoreStatementHintText"] == "" {
		t.Errorf("qs_hint: hint source %q, text %q", a["Statement.QueryStoreStatementHintSource"], a["Statement.QueryStoreStatementHintText"])
	}
	a := attrMap(get("lab/capture/psp_dispatcher.sqlplan"))
	if a["Dispatcher.ParameterSensitivePredicate[0].LowBoundary"] != "100" || a["Dispatcher.ParameterSensitivePredicate[0].HighBoundary"] != "1e+06" ||
		!strings.Contains(a["Dispatcher.ParameterSensitivePredicate[0].Predicate"], "[CustomerId]=[@c]") {
		t.Errorf("psp_dispatcher: %v", a)
	}
	tf := attrMap(readFile(t, testcorpus.Find(t, "issue_39.sqlplan")).Statements[0])
	if tf["TraceFlags.Compile"] == "" || tf["TraceFlags.Runtime"] == "" {
		t.Errorf("issue_39: trace flags compile %q, runtime %q", tf["TraceFlags.Compile"], tf["TraceFlags.Runtime"])
	}
}

// outputSourceSlow is outputSource as it was in 1.0, a frozen 1.0 oracle:
// TestHarmOutputSourcesUnchanged compares the memoized pass with it on the
// corpus. Not to be edited to follow the new code.
func outputSourceSlow(n *plan.Node, col string, defines map[*plan.Node]map[string]bool) int {
	if defines[n][col] {
		return -1
	}
	cur := n
	for {
		var next *plan.Node
		found := 0
		for _, c := range cur.Children {
			if slices.Contains(c.OutputList, col) {
				next = c
				found++
			}
		}
		if found != 1 {
			if cur == n {
				return -1
			}
			return cur.ID
		}
		if defines[next][col] {
			return next.ID
		}
		cur = next
	}
}

// buildOnly reads raw as Read does up to the builder, before any computed
// pass, so that a test can run an oracle on the same model and elements.
func buildOnly(t *testing.T, raw []byte) *builder {
	t.Helper()
	text, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	root, err := parseTree(text)
	if err != nil {
		t.Fatal(err)
	}
	b := &builder{p: &plan.Plan{Engine: plan.EngineSQLServer, Statements: []*plan.Statement{}}, qps: map[*plan.Statement]*elem{}, defines: map[*plan.Node]map[string]bool{}}
	b.build = root.str("Build")
	for _, seq := range root.all("BatchSequence") {
		for _, batch := range seq.all("Batch") {
			for _, stmts := range batch.all("Statements") {
				if err := b.statements(stmts, -1); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	return b
}

// TestHarmOutputSourcesWide: 480 nested Compute Scalars with the same
// 2,000 columns each. The 1.0 pass followed every column down the whole
// chain from every operator; the memoized one decides each (node, column)
// once from its child's answer.
func TestHarmOutputSourcesWide(t *testing.T) {
	const levels, cols = 480, 2000
	var list strings.Builder
	list.WriteString("<OutputList>")
	for c := 0; c < cols; c++ {
		list.WriteString(`<ColumnReference Column="c` + strconv.Itoa(c) + `"/>`)
	}
	list.WriteString("</OutputList>")
	var sb strings.Builder
	for i := 0; i < levels; i++ {
		sb.WriteString(`<RelOp NodeId="` + strconv.Itoa(i) + `" PhysicalOp="Compute Scalar" LogicalOp="Compute Scalar" EstimateRows="1">`)
		sb.WriteString(list.String())
		sb.WriteString("<ComputeScalar>")
	}
	sb.WriteString(strings.Repeat("</ComputeScalar></RelOp>", levels))
	doc := testplans.Showplan(testplans.Stmt(sb.String()))
	t.Logf("plan of %d bytes", len(doc))
	var p *plan.Plan
	var err error
	testplans.WithinTime(t, 5*time.Second, func() { p, err = readPlan(doc) })
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	root := p.Statements[0].Nodes[0]
	if len(root.OutputSources) != cols || root.OutputSources[0] != levels-1 || root.OutputSources[cols-1] != levels-1 {
		t.Errorf("root sources %d long, first %v, want %d each from the leaf %d", len(root.OutputSources), root.OutputSources[:min(3, len(root.OutputSources))], cols, levels-1)
	}
}

// TestHarmOutputSourcesUnchanged: on every corpus plan, the OutputSources
// Read gives are those of the 1.0 function.
func TestHarmOutputSourcesUnchanged(t *testing.T) {
	compared := 0
	for _, f := range testcorpus.Files(t) {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		p, err := Read(bytes.NewReader(raw), f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		b := buildOnly(t, raw)
		if len(b.p.Statements) != len(p.Statements) {
			t.Fatalf("%s: %d statements, oracle %d", f, len(p.Statements), len(b.p.Statements))
		}
		for i, st := range b.p.Statements {
			for j, n := range st.Nodes {
				got := p.Statements[i].Nodes[j].OutputSources
				for k, col := range n.OutputList {
					want := outputSourceSlow(n, col, b.defines)
					if k >= len(got) || got[k] != want {
						t.Errorf("%s: statement %d node %d column %s: source %v, 1.0 gives %d", f, i, n.ID, col, got, want)
						break
					}
					compared++
				}
			}
		}
	}
	t.Logf("%d column sources compared", compared)
}

// TestHarmSeekPredicatesOwn: in the nested-seek plan each Index Seek holds
// the next as the only child of its SeekPredicates; a seek predicate is the
// operator's own keys, not those of the operators nested in it (1.0 gave
// every operator of a chain the leaf's 10 KiB key: 73 MiB of text).
func TestHarmSeekPredicatesOwn(t *testing.T) {
	doc := testplans.NestedSeekPlan(30, 300, testplans.NestedSeekLeafKey())
	t.Logf("plan of %d bytes", len(doc))
	var p *plan.Plan
	var err error
	testplans.WithinTime(t, 2*time.Second, func() { p, err = readPlan(doc) })
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	own := "Seek Keys[1]: Prefix: [t].[c] = Scalar Operator(" + strings.Repeat("[t].[c]=1,", 1024) + ")"
	total, seeks := 0, 0
	for _, n := range p.Statements[0].Nodes {
		if n.PhysicalOp != "Index Seek" {
			continue
		}
		seeks++
		var raws []string
		for _, pr := range n.Predicates {
			if pr.Kind == "seek" {
				raws = append(raws, pr.Raw)
				total += len(pr.Raw)
			}
		}
		want := 0
		if len(n.Children) == 0 {
			want = 1
		}
		if len(raws) != want || (want == 1 && raws[0] != own) {
			t.Errorf("node %d (%d children): %d seek predicates of %d bytes, want %d, its own key only", n.ID, len(n.Children), len(raws), len(strings.Join(raws, "")), want)
			break
		}
	}
	if seeks != 9000 {
		t.Errorf("%d Index Seeks, want 9000", seeks)
	}
	if total >= 1<<20 {
		t.Errorf("seek predicates hold %d bytes in all, want under 1 MiB", total)
	}
}
