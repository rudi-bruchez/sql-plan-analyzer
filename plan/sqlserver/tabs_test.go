package sqlserver

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

func hasEdge(edges []plan.JoinEdge, want plan.JoinEdge) bool {
	for _, e := range edges {
		if e == want {
			return true
		}
		// The diagram is undirected: the same edge with its ends swapped.
		if e.NodeID == want.NodeID && e.LeftInstance == want.RightInstance && e.RightInstance == want.LeftInstance &&
			e.LeftColumn == want.RightColumn && e.RightColumn == want.LeftColumn {
			return true
		}
	}
	return false
}

func TestJoinDiagramSelfJoin(t *testing.T) {
	// Posts is read twice without alias (measured): node 2 scans it, node 4
	// seeks it on Posts.Id, an outer reference of the nested loops node 1.
	st := onlyStatement(t, testcorpus.Find(t, "three nested loops.sqlplan"))
	want := plan.JoinEdge{LeftInstance: "Posts#2", RightInstance: "Posts#4", LeftColumn: "Id", RightColumn: "Id", JoinKind: "Left Semi Join", NodeID: 1}
	if !hasEdge(st.Tabs.Joins, want) {
		t.Errorf("no edge %+v in %+v", want, st.Tabs.Joins)
	}
	seen := map[string]bool{}
	for _, in := range st.Tabs.JoinInstances {
		if strings.Contains(in.Table, "[Posts]") {
			seen[in.Name] = true
		}
	}
	if len(seen) != 2 || !seen["Posts#2"] || !seen["Posts#4"] {
		t.Errorf("Posts instances = %v, want Posts#2 and Posts#4", seen)
	}
}

func TestJoinDiagramExpressionKey(t *testing.T) {
	// HashSpillDetails, node 2 (measured): build keys c1.id, c1.time; probe
	// keys a1.id, Expr1009, which node 10 defines as a1.time+(1).
	st := onlyStatement(t, testcorpus.Find(t, "HashSpillDetails.sqlplan"))
	for _, want := range []plan.JoinEdge{
		{LeftInstance: "c1", RightInstance: "a1", LeftColumn: "id", RightColumn: "id", JoinKind: "Right Outer Join", NodeID: 2},
		{LeftInstance: "c1", RightInstance: "a1", LeftColumn: "time", RightColumn: "time", JoinKind: "Right Outer Join", NodeID: 2},
	} {
		if !hasEdge(st.Tabs.Joins, want) {
			t.Errorf("no edge %+v in %+v", want, st.Tabs.Joins)
		}
	}
	for _, e := range st.Tabs.Joins {
		if strings.HasPrefix(e.LeftColumn, "Expr") || strings.HasPrefix(e.RightColumn, "Expr") ||
			strings.HasPrefix(e.LeftInstance, "Expr") || strings.HasPrefix(e.RightInstance, "Expr") {
			t.Errorf("edge %+v still shows an expression that maps to a column", e)
		}
	}
}

func TestJoinDiagramNoExpand(t *testing.T) {
	// Task 0: the view is read WITH (NOEXPAND) through its clustered index,
	// node 0, IndexScan/@NoExpandHint="1"; its base table is dbo.Orders.
	st := onlyStatement(t, testcorpus.Path(t, "lab/capture/noexpand.sqlplan"))
	if len(st.Tabs.JoinInstances) != 1 {
		t.Fatalf("instances = %+v, want one", st.Tabs.JoinInstances)
	}
	in := st.Tabs.JoinInstances[0]
	if in.Name != "vCustomerTotals#0" || in.Table != "[spa_lab_capture].[dbo].[vCustomerTotals]" {
		t.Errorf("instance = %+v, want vCustomerTotals#0 on [spa_lab_capture].[dbo].[vCustomerTotals]", in)
	}
	for _, in := range st.Tabs.JoinInstances {
		if strings.Contains(in.Table, "Orders") {
			t.Errorf("base table shown: %+v", in)
		}
	}
}

func TestParametersCompiledRuntime(t *testing.T) {
	st := onlyStatement(t, testcorpus.Find(t, "inequality_index.sqlplan"))
	want := plan.Parameter{Name: "@d", Type: "datetime", Compiled: "'2017-06-02 00:00:00.000'", Runtime: "'2009-01-01 00:00:00.000'", Differs: true}
	if len(st.Parameters) != 1 || st.Parameters[0] != want {
		t.Errorf("Parameters = %+v, want [%+v]", st.Parameters, want)
	}

	// An estimated plan has no ParameterRuntimeValue (measured).
	est := onlyStatement(t, testcorpus.Find(t, "index_delete.sqplan"))
	if est.Type != plan.PlanEstimated {
		t.Fatalf("type = %s, want estimated", est.Type)
	}
	want = plan.Parameter{Name: "@P0", Type: "bigint", Compiled: "(31170037)", Runtime: ""}
	if len(est.Parameters) != 1 || est.Parameters[0] != want {
		t.Errorf("estimated Parameters = %+v, want [%+v]", est.Parameters, want)
	}
}

func TestTableIOAggregates(t *testing.T) {
	// mixed_cpu2 (measured): dbo.big is read by two nodes, aliases b and b2.
	st := onlyStatement(t, testcorpus.Path(t, "lab/panel1/mixed_cpu2.sqlplan"))
	if st.Type != plan.PlanActual {
		t.Fatalf("type = %s, want actual", st.Type)
	}
	sums := map[string]float64{}
	readers := map[string]int{}
	for _, n := range st.Nodes {
		if n.Object != "" && n.LogicalReads != nil {
			sums[n.Object] += *n.LogicalReads
			readers[n.Object]++
		}
	}
	got := map[string]float64{}
	for _, io := range st.Tabs.TableIO {
		got[io.Object] = io.LogicalReads
	}
	if len(got) != len(sums) {
		t.Errorf("objects = %v, want %v", got, sums)
	}
	multi := false
	for obj, want := range sums {
		if g, ok := got[obj]; !ok || math.Abs(g-want) > 1e-9 {
			t.Errorf("%s logical reads = %v, want %v", obj, g, want)
		}
		if readers[obj] > 1 {
			multi = true
		}
	}
	if !multi {
		t.Error("no object read by two nodes: the test aggregates nothing")
	}

	est := onlyStatement(t, testcorpus.Find(t, "three nested loops.sqlplan"))
	if len(est.Tabs.TableIO) != 0 {
		t.Errorf("estimated plan TableIO = %+v, want none", est.Tabs.TableIO)
	}
}

func TestMissingIndexNoDDL(t *testing.T) {
	st := onlyStatement(t, testcorpus.Find(t, "inequality_index.sqlplan"))
	if len(st.MissingIndexes) != 1 {
		t.Fatalf("MissingIndexes = %+v, want one", st.MissingIndexes)
	}
	mi := st.MissingIndexes[0]
	if mi.Impact != 96.3324 || mi.Table != "[StackOverflow_2017].[dbo].[Posts]" ||
		strings.Join(mi.Equality, ",") != "PostTypeId" || strings.Join(mi.Inequality, ",") != "Score" ||
		strings.Join(mi.Include, ",") != "CommentCount,OwnerUserId" {
		t.Errorf("missing index = %+v", mi)
	}
	for _, f := range corpusFiles(t) {
		for _, st := range readFile(t, f).Statements {
			b, err := json.Marshal(struct {
				M []plan.MissingIndex
				T plan.Tabs
			}{st.MissingIndexes, st.Tabs})
			if err != nil {
				t.Fatal(err)
			}
			if u := strings.ToUpper(string(b)); strings.Contains(u, "CREATE INDEX") || strings.Contains(u, "CREATE NONCLUSTERED") || strings.Contains(u, "CREATE CLUSTERED") || strings.Contains(u, "CREATE UNIQUE") {
				t.Errorf("%s statement %d: CREATE in %s", f, st.Index, b)
			}
		}
	}
}

// scanXML writes a clustered index scan of [d].[dbo].[table] under alias,
// outputting column id.
func scanXML(id int, table, alias string) string {
	col := fmt.Sprintf(`<ColumnReference Database="[d]" Schema="[dbo]" Table="[%s]" Alias="[%s]" Column="id"/>`, table, alias)
	return fmt.Sprintf(`<RelOp NodeId="%d" PhysicalOp="Clustered Index Scan" LogicalOp="Clustered Index Scan" EstimateRows="10" EstimatedTotalSubtreeCost="1"><OutputList>%s</OutputList><IndexScan><DefinedValues><DefinedValue>%s</DefinedValue></DefinedValues><Object Database="[d]" Schema="[dbo]" Table="[%s]" Index="[pk]" Alias="[%s]"/></IndexScan></RelOp>`, id, col, col, table, alias)
}

// hashJoinPlan reads an estimated plan joining two scans on id with a hash
// match, both aliased [t]: what a CTE or view body read twice gives.
func hashJoinPlan(t *testing.T, left, right string) *plan.Statement {
	t.Helper()
	key := func(table string) string {
		return fmt.Sprintf(`<ColumnReference Database="[d]" Schema="[dbo]" Table="[%s]" Alias="[t]" Column="id"/>`, table)
	}
	root := fmt.Sprintf(`<RelOp NodeId="0" PhysicalOp="Hash Match" LogicalOp="Inner Join" EstimateRows="10" EstimatedTotalSubtreeCost="2"><OutputList/><Hash><DefinedValues/><HashKeysBuild>%s</HashKeysBuild><HashKeysProbe>%s</HashKeysProbe>%s%s</Hash></RelOp>`,
		key(left), key(right), scanXML(1, left, "t"), scanXML(2, right, "t"))
	return readSynthetic(t, root)
}

// readSynthetic reads an estimated one-statement plan around a root RelOp.
func readSynthetic(t *testing.T, root string) *plan.Statement {
	t.Helper()
	doc := `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.6" Build="16.0.4255.2"><BatchSequence><Batch><Statements><StmtSimple StatementId="1" StatementText="select 1" StatementType="SELECT"><QueryPlan DegreeOfParallelism="1">` +
		root + `</QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`
	p, err := Read(strings.NewReader(doc), "synthetic")
	if err != nil {
		t.Fatal(err)
	}
	return p.Statements[0]
}

// colXML writes a ColumnReference to column id of [d].[dbo].[table] AS [alias].
func colXML(table, alias string) string {
	return fmt.Sprintf(`<ColumnReference Database="[d]" Schema="[dbo]" Table="[%s]" Alias="[%s]" Column="id"/>`, table, alias)
}

// checkEdgeEnds fails when an edge end is not one of the instances.
func checkEdgeEnds(t *testing.T, what string, st *plan.Statement) {
	t.Helper()
	names := map[string]bool{}
	for _, in := range st.Tabs.JoinInstances {
		names[in.Name] = true
	}
	for _, e := range st.Tabs.Joins {
		for _, end := range []string{e.LeftInstance, e.RightInstance} {
			// A computed value shown as itself is an end without instance.
			if !names[end] && !strings.HasPrefix(end, "Expr") && !strings.HasPrefix(end, "Union") {
				t.Errorf("%s: edge %+v ends at %q, which is no instance of %+v", what, e, end, st.Tabs.JoinInstances)
			}
		}
	}
}

func TestJoinDiagramAliasReuse(t *testing.T) {
	for _, c := range []struct{ left, right string }{{"A", "B"}, {"A", "A"}} {
		st := hashJoinPlan(t, c.left, c.right)
		var names []string
		for _, in := range st.Tabs.JoinInstances {
			names = append(names, in.Name)
		}
		if strings.Join(names, ",") != "t#1,t#2" {
			t.Errorf("%s AS t join %s AS t: instances %v, want [t#1 t#2]", c.left, c.right, names)
		}
		want := plan.JoinEdge{LeftInstance: "t#1", RightInstance: "t#2", LeftColumn: "id", RightColumn: "id", JoinKind: "Inner Join", NodeID: 0}
		if len(st.Tabs.Joins) != 1 || st.Tabs.Joins[0] != want {
			t.Errorf("%s AS t join %s AS t: joins %+v, want [%+v]", c.left, c.right, st.Tabs.Joins, want)
		}
	}

	// One instance read twice under one alias, not set against itself by a
	// join (measured): batch_par_join reads t_dim AS d at node 13 (hash
	// probe side of adaptive join 5) and node 16 (its loop inner side).
	st := onlyStatement(t, testcorpus.Path(t, "lab/panel2/batch_par_join.sqlplan"))
	var dims []plan.JoinInstance
	for _, in := range st.Tabs.JoinInstances {
		if strings.Contains(in.Table, "[t_dim]") {
			dims = append(dims, in)
		}
	}
	if len(dims) != 1 || dims[0].Name != "d" || dims[0].NodeID != 13 {
		t.Errorf("t_dim instances = %+v, want one, d at node 13", dims)
	}
}

func TestExpressionPassThrough(t *testing.T) {
	// index_update.sqlplan (measured): node 8 passes Expr1056 = [Expr1056]
	// through; node 9 defines it.
	st := onlyStatement(t, testcorpus.Find(t, "index_update.sqlplan"))
	var got []plan.Expression
	for _, e := range st.Tabs.Expressions {
		if e.Name == "Expr1056" {
			got = append(got, e)
		}
	}
	if len(got) != 1 || got[0].NodeID != 9 || got[0].Text != "CASE WHEN [Expr1005] THEN (1) ELSE (0) END" {
		t.Errorf("Expr1056 = %+v, want one, defined by node 9", got)
	}
}

func TestSpoolSeekPredicate(t *testing.T) {
	// index_spool.sqlplan (measured): eager index spool node 6 seeks
	// Ped2.Data < Ped1.Data through SeekPredicateNew directly under Spool.
	st := onlyStatement(t, testcorpus.Find(t, "index_spool.sqlplan"))
	n := mustNode(t, st, 6)
	want := "Seek Keys[1]: End: Ped2.Data < Scalar Operator(Ped1.Data)"
	for _, p := range n.Predicates {
		if p.Kind == "seek" {
			if p.Formatted != want {
				t.Errorf("node 6 seek Formatted = %q, want %q", p.Formatted, want)
			}
			return
		}
	}
	t.Errorf("node 6 predicates = %+v, want a seek", n.Predicates)
}

func TestJoinDiagramLoopPredicate(t *testing.T) {
	// Nested loops without outer references, the join condition in its own
	// Predicate, both sides A AS t (a CTE read twice).
	pred := fmt.Sprintf(`<Predicate><ScalarOperator ScalarString="[d].[dbo].[A].[id] as [t].[id]=[d].[dbo].[A].[id] as [t].[id]"><Compare CompareOp="EQ"><ScalarOperator><Identifier>%s</Identifier></ScalarOperator><ScalarOperator><Identifier>%s</Identifier></ScalarOperator></Compare></ScalarOperator></Predicate>`,
		colXML("A", "t"), colXML("A", "t"))
	root := fmt.Sprintf(`<RelOp NodeId="0" PhysicalOp="Nested Loops" LogicalOp="Inner Join" EstimateRows="10" EstimatedTotalSubtreeCost="2"><OutputList/><NestedLoops Optimized="0">%s%s%s</NestedLoops></RelOp>`,
		pred, scanXML(1, "A", "t"), scanXML(2, "A", "t"))
	st := readSynthetic(t, root)
	want := plan.JoinEdge{LeftInstance: "t#1", RightInstance: "t#2", LeftColumn: "id", RightColumn: "id", JoinKind: "Inner Join", NodeID: 0}
	if len(st.Tabs.Joins) != 1 || st.Tabs.Joins[0] != want {
		t.Errorf("joins %+v, want [%+v]", st.Tabs.Joins, want)
	}
}

func TestJoinDiagramEdgesNameInstances(t *testing.T) {
	// Hash join of A AS t and B AS t whose probe key names C AS t, a table
	// no node reads: the alias t has instances t#1 and t#2 only, so the key
	// cannot end at a bare "t".
	root := fmt.Sprintf(`<RelOp NodeId="0" PhysicalOp="Hash Match" LogicalOp="Inner Join" EstimateRows="10" EstimatedTotalSubtreeCost="2"><OutputList/><Hash><DefinedValues/><HashKeysBuild>%s</HashKeysBuild><HashKeysProbe>%s</HashKeysProbe>%s%s</Hash></RelOp>`,
		colXML("A", "t"), colXML("C", "t"), scanXML(1, "A", "t"), scanXML(2, "B", "t"))
	checkEdgeEnds(t, "synthetic", readSynthetic(t, root))
	for _, f := range testcorpus.Files(t) {
		for _, st := range readFile(t, f).Statements {
			checkEdgeEnds(t, filepath.Base(f), st)
		}
	}
}

// scanOf gives a Table Scan RelOp of table with the given NodeId; extra is
// written inside the TableScan element before its Object, and object holds
// the Object element's attributes.
func scanOf(id int, object, extra, outputs string) string {
	return `<RelOp NodeId="` + strconv.Itoa(id) + `" PhysicalOp="Table Scan" LogicalOp="Table Scan" EstimateRows="1"><OutputList>` + outputs + `</OutputList><TableScan>` + extra + `<Object ` + object + `/></TableScan></RelOp>`
}

// nestedLoopsOpen opens a Nested Loops RelOp; outer, when not empty, is the
// column of its OuterReferences.
func nestedLoopsOpen(id int, outer string) string {
	s := `<RelOp NodeId="` + strconv.Itoa(id) + `" PhysicalOp="Nested Loops" LogicalOp="Inner Join" EstimateRows="1"><OutputList/><NestedLoops Optimized="0">`
	if outer != "" {
		s += `<OuterReferences>` + outer + `</OuterReferences>`
	}
	return s
}

const nestedLoopsClose = `</NestedLoops></RelOp>`

// readWithin reads doc under bound and fails on an error.
func readWithin(t *testing.T, bound time.Duration, doc []byte) *plan.Plan {
	t.Helper()
	t.Logf("plan of %d bytes", len(doc))
	var p *plan.Plan
	var err error
	testplans.WithinTime(t, bound, func() { p, err = readPlan(doc) })
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return p
}

// TestHarmJoinSameTable: a balanced tree of Nested Loops over 8,192 scans
// of [T]. Every reader has the same key and object, so 1.0 compared each
// with every class; the join budget bounds that work.
func TestHarmJoinSameTable(t *testing.T) {
	id := 0
	var sb strings.Builder
	var tree func(level int)
	tree = func(level int) {
		if level == 0 {
			sb.WriteString(scanOf(id, `Table="[T]"`, "", ""))
			id++
			return
		}
		sb.WriteString(nestedLoopsOpen(id, ""))
		id++
		tree(level - 1)
		tree(level - 1)
		sb.WriteString(nestedLoopsClose)
	}
	tree(13)
	if id != 16383 {
		t.Fatalf("%d operators, want 16,383", id)
	}
	readWithin(t, 3*time.Second, testplans.Showplan(testplans.Stmt(sb.String())))
}

// TestHarmJoinDistinctObjects: 8,000 scans of [T] under schemas of 2,000
// characters that differ only in their last six: 1.0 compared each reader
// with every class of its key by EqualFold, to the last characters.
func TestHarmJoinDistinctObjects(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`<RelOp NodeId="0" PhysicalOp="Concatenation" LogicalOp="Concatenation" EstimateRows="1"><OutputList/><Concat>`)
	prefix := strings.Repeat("s", 1994)
	for i := 1; i <= 8000; i++ {
		sb.WriteString(scanOf(i, `Schema="`+prefix+fmt.Sprintf("%06d", i)+`" Table="[T]"`, "", ""))
	}
	sb.WriteString(`</Concat></RelOp>`)
	p := readWithin(t, 3*time.Second, testplans.Showplan(testplans.Stmt(sb.String())))
	if n := len(p.Statements[0].Tabs.JoinInstances); n != 8000 {
		t.Errorf("%d join instances, want 8,000", n)
	}
}

// TestHarmJoinKeys: a Hash Match of 20,000 keys over two scans of 20,000
// columns. 1.0 compared each key with every column of its scan.
func TestHarmJoinKeys(t *testing.T) {
	const keys = 20000
	refs := func(table string) string {
		var sb strings.Builder
		for i := 0; i < keys; i++ {
			sb.WriteString(`<ColumnReference Table="[` + table + `]" Column="c` + strconv.Itoa(i) + `"/>`)
		}
		return sb.String()
	}
	a, b := refs("A"), refs("B")
	body := `<RelOp NodeId="0" PhysicalOp="Hash Match" LogicalOp="Inner Join" EstimateRows="1"><OutputList/><Hash><HashKeysBuild>` + a +
		`</HashKeysBuild><HashKeysProbe>` + b + `</HashKeysProbe>` +
		scanOf(1, `Table="[A]"`, "", a) + scanOf(2, `Table="[B]"`, "", b) + `</Hash></RelOp>`
	readWithin(t, 3*time.Second, testplans.Showplan(testplans.Stmt(body)))
}

// TestHarmJoinNestedLoopsChain: 100 Nested Loops in a right-deep chain,
// each with an outer reference, over 19,000 Index Seeks of 80 range
// columns each: 1.0 walked every seek's range expressions for every join.
func TestHarmJoinNestedLoopsChain(t *testing.T) {
	var cols strings.Builder
	for j := 0; j < 80; j++ {
		cols.WriteString(`<ColumnReference Column="c` + strconv.Itoa(j) + `"/>`)
	}
	seekBody := `" PhysicalOp="Index Seek" LogicalOp="Index Seek" EstimateRows="1"><OutputList/><IndexScan><Object Table="[B]" Index="[i]"/><SeekPredicates><SeekPredicateNew><SeekKeys><Prefix ScanType="EQ"><RangeColumns><ColumnReference Table="[B]" Column="k"/></RangeColumns><RangeExpressions><ScalarOperator ScalarString="x">` +
		cols.String() + `</ScalarOperator></RangeExpressions></Prefix></SeekKeys></SeekPredicateNew></SeekPredicates></IndexScan></RelOp>`
	var sb strings.Builder
	id := 0
	const chain = 100
	for i := 0; i < chain; i++ {
		sb.WriteString(nestedLoopsOpen(id, `<ColumnReference Table="[A]" Column="k"/>`))
		sb.WriteString(scanOf(id+1, `Table="[A]"`, "", ""))
		id += 2
	}
	sb.WriteString(`<RelOp NodeId="` + strconv.Itoa(id) + `" PhysicalOp="Concatenation" LogicalOp="Concatenation" EstimateRows="1"><OutputList/><Concat>`)
	id++
	for i := 0; i < 19000; i++ {
		sb.WriteString(`<RelOp NodeId="` + strconv.Itoa(id) + seekBody)
		id++
	}
	sb.WriteString(`</Concat></RelOp>`)
	sb.WriteString(strings.Repeat(nestedLoopsClose, chain))
	readWithin(t, 10*time.Second, testplans.Showplan(testplans.Stmt(sb.String())))
}

// TestHarmJoinWidePredicate: 480 Nested Loops, each with an outer
// reference, over one Index Seek whose range expression holds 900,000
// constants, which 1.0 walked once per join.
func TestHarmJoinWidePredicate(t *testing.T) {
	var sb strings.Builder
	id := 0
	const chain = 480
	for i := 0; i < chain; i++ {
		sb.WriteString(nestedLoopsOpen(id, `<ColumnReference Table="[A]" Column="k"/>`))
		sb.WriteString(scanOf(id+1, `Table="[A]"`, "", ""))
		id += 2
	}
	sb.WriteString(`<RelOp NodeId="` + strconv.Itoa(id) + `" PhysicalOp="Index Seek" LogicalOp="Index Seek" EstimateRows="1"><OutputList/><IndexScan><Object Table="[B]" Index="[i]"/><SeekPredicates><SeekPredicateNew><SeekKeys><Prefix ScanType="EQ"><RangeColumns><ColumnReference Table="[B]" Column="k"/></RangeColumns><RangeExpressions><ScalarOperator ScalarString="x">`)
	sb.WriteString(strings.Repeat(`<Const ConstValue="1"/>`, 900000))
	sb.WriteString(`</ScalarOperator></RangeExpressions></Prefix></SeekKeys></SeekPredicateNew></SeekPredicates></IndexScan></RelOp>`)
	sb.WriteString(strings.Repeat(nestedLoopsClose, chain))
	readWithin(t, 5*time.Second, testplans.Showplan(testplans.Stmt(sb.String())))
}

// TestHarmJoinUnchanged: on every corpus plan, the Joins tab is the one the
// 1.0 functions, kept in oldtabs_test.go, compute.
func TestHarmJoinUnchanged(t *testing.T) {
	edges, stmts, maxWork, maxEdges := 0, 0, 0, 0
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
		for i, st := range b.p.Statements {
			want := plan.Tabs{}
			if qp := b.qps[st]; qp != nil && len(st.Nodes) > 0 {
				if oc := oldNewTabCtx(st, qp); oc != nil {
					oc.expressions()
					oc.joins()
					want = *oc.tabs
				}
			}
			got := p.Statements[i].Tabs
			if !sameJoins(got.Joins, want.Joins) || !sameInstances(got.JoinInstances, want.JoinInstances) {
				t.Errorf("%s: statement %d: joins %v instances %v, 1.0 gives %v and %v", f, i, got.Joins, got.JoinInstances, want.Joins, want.JoinInstances)
			}
			edges += len(want.Joins)
			stmts++
			// The work the budgeted pass spends, measured again on a
			// fresh model: a corpus statement stays under a tenth of
			// each budget.
			if qp := b.qps[st]; qp != nil && len(st.Nodes) > 0 {
				st.Tabs = plan.NewTabs()
				if tc := newTabCtx(st, qp); tc != nil {
					if err := tc.expressions(); err != nil {
						t.Fatal(err)
					}
					tc.joins()
					maxWork = max(maxWork, tc.work)
					maxEdges = max(maxEdges, len(st.Tabs.Joins))
				}
			}
		}
	}
	t.Logf("%d statements, %d edges compared; largest join work %d, largest edge count %d per statement", stmts, edges, maxWork, maxEdges)
	if maxWork >= MaxJoinWork/10 || maxEdges >= MaxJoinEdges/10 {
		t.Errorf("corpus work %d or edges %d reach a tenth of MaxJoinWork %d or MaxJoinEdges %d", maxWork, maxEdges, MaxJoinWork, MaxJoinEdges)
	}
}

func sameJoins(a, b []plan.JoinEdge) bool {
	return len(a) == len(b) && (len(a) == 0 || reflect.DeepEqual(a, b))
}

func sameInstances(a, b []plan.JoinInstance) bool {
	return len(a) == len(b) && (len(a) == 0 || reflect.DeepEqual(a, b))
}

// TestHarmQueryColumnsOwn: the nested-seek plan reduced to one chain of
// 300, its leaf reading 500 columns of 1,000 bytes: the Query Columns tab
// lists them once, for the leaf, not again for each operator around it
// (1.0: 150,000 entries).
func TestHarmQueryColumnsOwn(t *testing.T) {
	var cols strings.Builder
	for j := 0; j < 500; j++ {
		name := strconv.Itoa(j)
		name += strings.Repeat("x", 1000-len(name))
		cols.WriteString(`<ColumnReference Table="[t]" Column="` + name + `"/>`)
	}
	leaf := testplans.SeekKey(cols.String(), strings.Repeat("[t].[c]=1,", 1024))
	p := readWithin(t, time.Minute, testplans.NestedSeekPlan(1, 300, leaf))
	st := p.Statements[0]
	leafID := st.Nodes[len(st.Nodes)-1].ID
	qc := st.Tabs.QueryColumns
	if len(qc) != 500 {
		t.Errorf("%d query columns, want 500", len(qc))
	}
	for _, c := range qc {
		if c.NodeID != leafID {
			t.Errorf("query column %.10s... of node %d, want only the leaf %d", c.Column, c.NodeID, leafID)
			break
		}
	}
}

// expressionStmt gives a Compute Scalar over a Constant Scan whose
// DefinedValues hold copies definitions of def as (1), then one definition
// of each name as [def]+(1).
func expressionStmt(copies int, def string, names []string) []byte {
	var sb strings.Builder
	sb.WriteString(`<RelOp NodeId="0" PhysicalOp="Compute Scalar" LogicalOp="Compute Scalar" EstimateRows="1"><OutputList/><ComputeScalar><DefinedValues>`)
	for i := 0; i < copies; i++ {
		sb.WriteString(`<DefinedValue><ColumnReference Column="` + def + `"/><ScalarOperator ScalarString="(1)"><Const ConstValue="(1)"/></ScalarOperator></DefinedValue>`)
	}
	for _, n := range names {
		sb.WriteString(`<DefinedValue><ColumnReference Column="` + n + `"/><ScalarOperator ScalarString="[` + def + `]+(1)"><Identifier><ColumnReference Column="` + def + `"/></Identifier></ScalarOperator></DefinedValue>`)
	}
	sb.WriteString(`</DefinedValues>` + testplans.ConstantScan(1) + `</ComputeScalar></RelOp>`)
	return testplans.Showplan(testplans.Stmt(sb.String()))
}

// TestHarmExpressionReferencesCap: the References and ReferencedBy lists of
// a statement are bounded in entries and in JSON bytes.
func TestHarmExpressionReferencesCap(t *testing.T) {
	refused := func(what string, doc []byte) {
		t.Helper()
		_, err := readPlan(doc)
		if !errors.Is(err, ErrLimit) || !strings.Contains(err.Error(), "expression references") {
			t.Errorf("%s (%d bytes): err = %v, want ErrLimit naming expression references", what, len(doc), err)
		}
	}
	long := make([]string, 300)
	for i := range long {
		long[i] = strconv.Itoa(i)
		long[i] += strings.Repeat("x", 990-len(long[i]))
	}
	refused("300 x 300 names of 990 bytes", expressionStmt(300, "Expr0", long))
	short := make([]string, 2000)
	for i := range short {
		short[i] = "b" + strconv.Itoa(i)
	}
	refused("2,000 x 2,000 short names", expressionStmt(2000, "a", short))
	p, err := readPlan(testplans.ExpressionPlan(1500))
	if err != nil {
		t.Fatalf("expression plan of 1,500: %v", err)
	}
	n := 0
	for _, e := range p.Statements[0].Tabs.Expressions {
		n += len(e.References) + len(e.ReferencedBy)
	}
	if n != 1500*1500+1500 {
		t.Errorf("expression plan of 1,500: %d entries, want %d", n, 1500*1500+1500)
	}
}

// TestHarmFormatPredicatesManyObjects: 16,000 scans of distinct tables,
// each with a short predicate. 1.0 rebuilt the alias lookup of the whole
// statement for each predicate.
func TestHarmFormatPredicatesManyObjects(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`<RelOp NodeId="0" PhysicalOp="Concatenation" LogicalOp="Concatenation" EstimateRows="1"><OutputList/><Concat>`)
	for i := 1; i <= 16000; i++ {
		tn := "[T" + strconv.Itoa(i) + "]"
		sb.WriteString(scanOf(i, `Table="`+tn+`"`, `<Predicate><ScalarOperator ScalarString="`+tn+`.[c]=(1)"/></Predicate>`, ""))
	}
	sb.WriteString(`</Concat></RelOp>`)
	p := readWithin(t, 3*time.Second, testplans.Showplan(testplans.Stmt(sb.String())))
	if got := p.Statements[0].Nodes[16000].Predicates[0].Formatted; got != "T16000.c=(1)" {
		t.Errorf("last predicate formatted %q, want T16000.c=(1)", got)
	}
}

// TestHarmJoinEdgesCap: 200 Nested Loops, each with the outer reference
// [A].k, over 2,500 seeks of [B], each on its own column with a range
// expression reading [A].k: 500,000 distinct edges, within the join work
// budget. The join tab keeps MaxJoinEdges of them.
func TestHarmJoinEdgesCap(t *testing.T) {
	var sb strings.Builder
	id := 0
	const chain = 200
	for i := 0; i < chain; i++ {
		sb.WriteString(nestedLoopsOpen(id, `<ColumnReference Table="[A]" Column="k"/>`))
		sb.WriteString(scanOf(id+1, `Table="[A]"`, "", `<ColumnReference Table="[A]" Column="k"/>`))
		id += 2
	}
	sb.WriteString(`<RelOp NodeId="` + strconv.Itoa(id) + `" PhysicalOp="Concatenation" LogicalOp="Concatenation" EstimateRows="1"><OutputList/><Concat>`)
	id++
	for j := 0; j < 2500; j++ {
		sb.WriteString(`<RelOp NodeId="` + strconv.Itoa(id) + `" PhysicalOp="Index Seek" LogicalOp="Index Seek" EstimateRows="1"><OutputList/><IndexScan><Object Table="[B]" Index="[i]"/><SeekPredicates><SeekPredicateNew><SeekKeys><Prefix ScanType="EQ"><RangeColumns><ColumnReference Table="[B]" Column="c` +
			strconv.Itoa(j) + `"/></RangeColumns><RangeExpressions><ScalarOperator ScalarString="[A].[k]"><Identifier><ColumnReference Table="[A]" Column="k"/></Identifier></ScalarOperator></RangeExpressions></Prefix></SeekKeys></SeekPredicateNew></SeekPredicates></IndexScan></RelOp>`)
		id++
	}
	sb.WriteString(`</Concat></RelOp>`)
	sb.WriteString(strings.Repeat(nestedLoopsClose, chain))
	p := readWithin(t, time.Minute, testplans.Showplan(testplans.Stmt(sb.String())))
	if n := len(p.Statements[0].Tabs.Joins); n != MaxJoinEdges {
		t.Errorf("%d join edges, want MaxJoinEdges (%d)", n, MaxJoinEdges)
	}
}

// TestHarmExpressionReferencesOwn: a definition's references are those of
// its own scalar operator, not those of the Compute Scalars nested in it
// (three levels, each nested in a subquery of the one above).
func TestHarmExpressionReferencesOwn(t *testing.T) {
	var level func(i int) string
	level = func(i int) string {
		s := `<RelOp NodeId="` + strconv.Itoa(i) + `" PhysicalOp="Compute Scalar" LogicalOp="Compute Scalar" EstimateRows="1"><OutputList/><ComputeScalar><DefinedValues><DefinedValue><ColumnReference Column="E` +
			strconv.Itoa(i) + `"/><ScalarOperator ScalarString="x"><Identifier><ColumnReference Column="R` + strconv.Itoa(i) + `"/></Identifier>`
		if i < 2 {
			s += `<Subquery Operation="EXISTS"><ScalarOperator>` + level(i+1) + `</ScalarOperator></Subquery>`
		}
		return s + `</ScalarOperator></DefinedValue></DefinedValues>` + testplans.ConstantScan(10+i) + `</ComputeScalar></RelOp>`
	}
	p, err := readPlan(testplans.Showplan(testplans.Stmt(level(0))))
	if err != nil {
		t.Fatal(err)
	}
	refs := map[string][]string{}
	for _, e := range p.Statements[0].Tabs.Expressions {
		refs[e.Name] = e.References
	}
	for i := 0; i < 3; i++ {
		name, want := "E"+strconv.Itoa(i), []string{"R" + strconv.Itoa(i)}
		if !reflect.DeepEqual(refs[name], want) {
			t.Errorf("%s references %v, want %v", name, refs[name], want)
		}
	}
}
