package sqlserver

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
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
