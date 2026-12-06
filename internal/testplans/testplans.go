// Package testplans builds showplan inputs for the tests of other packages.
// It is a plain package so that _test files of several packages can share the
// same recipes; only test files import it. Every input is built in memory.
package testplans

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// Header opens a showplan document down to its Statements element.
const Header = `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.564" Build="16.0.4265.3"><BatchSequence><Batch><Statements>`

// Footer closes what Header opens.
const Footer = `</Statements></Batch></BatchSequence></ShowPlanXML>`

// HeaderDepth is the XML depth of the QueryPlan element of a statement made
// by Stmt inside Showplan: ShowPlanXML, BatchSequence, Batch, Statements,
// StmtSimple, QueryPlan.
const HeaderDepth = 6

// Showplan wraps body, a sequence of statement elements, in Header and Footer.
func Showplan(body string) []byte {
	b := make([]byte, 0, len(Header)+len(body)+len(Footer))
	b = append(b, Header...)
	b = append(b, body...)
	return append(b, Footer...)
}

// Stmt gives a StmtSimple whose QueryPlan holds inner.
func Stmt(inner string) string {
	return `<StmtSimple StatementText="SELECT 1" StatementId="1"><QueryPlan>` + inner + `</QueryPlan></StmtSimple>`
}

// TableScan gives a bare Table Scan RelOp with the given NodeId.
func TableScan(id int) string {
	return `<RelOp NodeId="` + strconv.Itoa(id) + `" PhysicalOp="Table Scan" LogicalOp="Table Scan" EstimateRows="1"/>`
}

// Concatenation gives a Concatenation RelOp with NodeId first whose children
// are scans sibling Table Scans numbered from first+1. extra, when not
// empty, is written among the children after the first half of them.
func Concatenation(first, scans int, extra string) string {
	var sb strings.Builder
	sb.Grow(scans*96 + len(extra) + 200)
	sb.WriteString(`<RelOp NodeId="` + strconv.Itoa(first) + `" PhysicalOp="Concatenation" LogicalOp="Concatenation" EstimateRows="1"><Concat>`)
	for i := 1; i <= scans; i++ {
		if extra != "" && i == scans/2+1 {
			sb.WriteString(extra)
		}
		sb.WriteString(TableScan(first + i))
	}
	sb.WriteString(`</Concat></RelOp>`)
	return sb.String()
}

// ScanStmt gives one statement whose operator tree is a Concatenation over
// scans sibling Table Scans: scans+1 operators.
func ScanStmt(scans int) string {
	return Stmt(Concatenation(0, scans, ""))
}

// ExpressionPlan gives the expression plan of k: one statement whose root is
// a Compute Scalar over a Constant Scan, the Compute Scalar's DefinedValues
// holding k separate definitions of Expr0 as (1), then k values Expr1000 to
// Expr{999+k}, each defined as [Expr0]+(1). Every Expr0 definition is thus
// referenced by k names: k*k ReferencedBy entries in the Expressions tab.
func ExpressionPlan(k int) []byte {
	var sb strings.Builder
	sb.Grow(k*260 + 400)
	sb.WriteString(`<RelOp NodeId="0" PhysicalOp="Compute Scalar" LogicalOp="Compute Scalar" EstimateRows="1"><OutputList/><ComputeScalar><DefinedValues>`)
	for i := 0; i < k; i++ {
		sb.WriteString(`<DefinedValue><ColumnReference Column="Expr0"/><ScalarOperator ScalarString="(1)"><Const ConstValue="(1)"/></ScalarOperator></DefinedValue>`)
	}
	for i := 0; i < k; i++ {
		sb.WriteString(`<DefinedValue><ColumnReference Column="Expr` + strconv.Itoa(1000+i) + `"/><ScalarOperator ScalarString="[Expr0]+(1)"><Identifier><ColumnReference Column="Expr0"/></Identifier></ScalarOperator></DefinedValue>`)
	}
	sb.WriteString(`</DefinedValues>` + ConstantScan(1) + `</ComputeScalar></RelOp>`)
	return Showplan(Stmt(sb.String()))
}

// ConstantScan gives a Constant Scan RelOp with the given NodeId.
func ConstantScan(id int) string {
	return `<RelOp NodeId="` + strconv.Itoa(id) + `" PhysicalOp="Constant Scan" LogicalOp="Constant Scan" EstimateRows="1"><OutputList/><ConstantScan/></RelOp>`
}

// SeekKey gives a seek key with one EQ prefix: its RangeColumns hold cols
// (ColumnReference elements) and its one range expression has the
// ScalarString s.
func SeekKey(cols, s string) string {
	return `<SeekPredicateNew><SeekKeys><Prefix ScanType="EQ"><RangeColumns>` + cols +
		`</RangeColumns><RangeExpressions><ScalarOperator ScalarString="` + s +
		`"/></RangeExpressions></Prefix></SeekKeys></SeekPredicateNew>`
}

// NestedSeekLeafKey is the leaf key of the nested-seek plan: one range
// column [t].c, and the ScalarString "[t].[c]=1," repeated 1,024 times.
func NestedSeekLeafKey() string {
	return SeekKey(`<ColumnReference Table="[t]" Column="c"/>`, strings.Repeat("[t].[c]=1,", 1024))
}

// NestedSeekPlan gives one statement whose root is a Concatenation over
// chains chains of depth Index Seek operators of [t], each operator the only
// child of the SeekPredicates of the one above it (no SeekPredicateNew or
// SeekKeys between operators), the innermost SeekPredicates holding leaf.
// Each operator is
// <RelOp NodeId="i" PhysicalOp="Index Seek" ...><OutputList/><IndexScan>
// <Object Table="[t]" Index="[i]"/><SeekPredicates>X</SeekPredicates>
// </IndexScan></RelOp>. With chains 30, depth 300 and NestedSeekLeafKey it
// is the nested-seek plan (about 2.33 MB, XML depth about 913).
func NestedSeekPlan(chains, depth int, leaf string) []byte {
	const open = `" PhysicalOp="Index Seek" LogicalOp="Index Seek" EstimateRows="1" EstimatedTotalSubtreeCost="1"><OutputList/><IndexScan><Object Table="[t]" Index="[i]"/><SeekPredicates>`
	const closing = `</SeekPredicates></IndexScan></RelOp>`
	var sb strings.Builder
	sb.Grow(chains*(depth*(len(open)+len(closing)+24)+len(leaf)) + 400)
	sb.WriteString(`<RelOp NodeId="0" PhysicalOp="Concatenation" LogicalOp="Concatenation" EstimateRows="1" EstimatedTotalSubtreeCost="1"><OutputList/><Concat>`)
	id := 1
	for c := 0; c < chains; c++ {
		for d := 0; d < depth; d++ {
			sb.WriteString(`<RelOp NodeId="` + strconv.Itoa(id) + open)
			id++
		}
		sb.WriteString(leaf)
		for d := 0; d < depth; d++ {
			sb.WriteString(closing)
		}
	}
	sb.WriteString(`</Concat></RelOp>`)
	return Showplan(Stmt(sb.String()))
}

// WithinTime runs f and fails the test when it took longer than bound,
// measured with time.Since. It logs the time taken and returns it.
func WithinTime(tb testing.TB, bound time.Duration, f func()) time.Duration {
	tb.Helper()
	start := time.Now()
	f()
	took := time.Since(start)
	tb.Logf("took %v (bound %v)", took, bound)
	if took > bound {
		tb.Errorf("took %v, over the %v bound", took, bound)
	}
	return took
}
