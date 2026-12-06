// Package testplans builds showplan inputs for the tests of other packages.
// It is a plain package so that _test files of several packages can share the
// same recipes; only test files import it. Every input is built in memory.
package testplans

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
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

// CounterScanPlan gives one actual statement whose operator tree is a
// Concatenation over scans sibling Table Scans, each with threads
// RunTimeCountersPerThread (Thread 0 up, ActualRows, ActualExecutions,
// ActualElapsedms, ActualCPUms) and an OutputList of cols columns. No
// operator is an exchange, so the statement is serial. The Concatenation
// has counters on thread 0 whose times are far above any scan's, so no scan
// segment is folded into it.
func CounterScanPlan(scans, threads, cols int) []byte {
	var b bytes.Buffer
	b.Grow(scans * (160 + cols*32 + threads*112))
	b.WriteString(Header)
	b.WriteString(`<StmtSimple StatementText="SELECT a FROM t UNION ALL SELECT a FROM t" StatementId="1" StatementCompId="1" StatementType="SELECT" StatementSubTreeCost="1" StatementEstRows="1"><QueryPlan DegreeOfParallelism="1" CachedPlanSize="16" CompileTime="1" CompileCPU="1" CompileMemory="80">`)
	b.WriteString(`<RelOp NodeId="0" PhysicalOp="Concatenation" LogicalOp="Concatenation" EstimateRows="1" EstimateIO="0" EstimateCPU="0" AvgRowSize="11" EstimatedTotalSubtreeCost="1" Parallel="0" EstimateRebinds="0" EstimateRewinds="0">`)
	b.WriteString(`<OutputList><ColumnReference Column="Union1"/></OutputList>`)
	b.WriteString(`<RunTimeInformation><RunTimeCountersPerThread Thread="0" ActualRows="1" ActualExecutions="1" ActualElapsedms="100000000" ActualCPUms="100000000"/></RunTimeInformation><Concat>`)
	for i := 1; i <= scans; i++ {
		fmt.Fprintf(&b, `<RelOp NodeId="%d" PhysicalOp="Table Scan" LogicalOp="Table Scan" EstimateRows="1" EstimatedTotalSubtreeCost="0.001">`, i)
		b.WriteString("<OutputList>")
		for c := range cols {
			fmt.Fprintf(&b, `<ColumnReference Column="c%d"/>`, c)
		}
		b.WriteString("</OutputList><RunTimeInformation>")
		for th := range threads {
			fmt.Fprintf(&b, `<RunTimeCountersPerThread Thread="%d" ActualRows="%d" ActualExecutions="1" ActualElapsedms="%d" ActualCPUms="%d"/>`, th, i, th+1, th+1)
		}
		b.WriteString(`</RunTimeInformation><TableScan><Object Table="[t]"/></TableScan></RelOp>`)
	}
	b.WriteString(`</Concat></RelOp></QueryPlan></StmtSimple>`)
	b.WriteString(Footer)
	return b.Bytes()
}

// SlowPlan gives the slow plan of Task 10: one statement of 40,000 Table
// Scans under one Concatenation, each with 7 RunTimeCountersPerThread and
// an OutputList of 4, about 44 MB. Its load, outputs and per-request passes
// take several seconds, and its load alone passes 128 MiB.
func SlowPlan() []byte {
	return CounterScanPlan(40_000, 7, 4)
}

// showplanNamespace is the namespace of a showplan document's elements.
const showplanNamespace = "http://schemas.microsoft.com/sqlserver/2004/07/showplan"

// Plan50MBSize is the size the 50 MB plan passes.
const Plan50MBSize = 50_000_000

// Plan50MB gives the 50 MB plan: the top-level elements of the Statements
// of every Batch, with their nested content, of every corpus plan
// (testcorpus.Files, in that order) whose bytes are UTF-8 (a byte order
// mark allowed) and whose root is ShowPlanXML, repeated in that order into
// the Statements of one Batch until the file passes 50,000,000 bytes. An
// XML declaration naming another encoding over UTF-8 bytes is ignored, as
// the tool's own Decode does.
func Plan50MB(tb testing.TB) []byte {
	tb.Helper()
	var stmts [][]byte
	for _, f := range testcorpus.Files(tb) {
		raw, err := os.ReadFile(f)
		if err != nil {
			tb.Fatal(err)
		}
		if !utf8.Valid(raw) {
			continue
		}
		raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
		if s, ok := topStatements(raw); ok {
			stmts = append(stmts, s...)
		}
	}
	if len(stmts) == 0 {
		tb.Fatal("testplans: no statement found in the corpus")
	}
	head := `<?xml version="1.0" encoding="utf-8"?>` + "\n" + `<ShowPlanXML xmlns="` + showplanNamespace + `" Version="1.564" Build="16.0.1000.6"><BatchSequence><Batch><Statements>` + "\n"
	var b bytes.Buffer
	b.Grow(Plan50MBSize + 1<<20)
	b.WriteString(head)
	for b.Len() <= Plan50MBSize {
		for _, s := range stmts {
			b.Write(s)
			b.WriteByte('\n')
			if b.Len() > Plan50MBSize {
				break
			}
		}
	}
	b.WriteString(Footer + "\n")
	return b.Bytes()
}

// topStatements returns the raw bytes of the direct children of every
// Statements element under a Batch of the showplan document raw, or false
// when its root is not ShowPlanXML or it does not parse.
func topStatements(raw []byte) ([][]byte, bool) {
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	var stack []string
	var out [][]byte
	start := int64(-1)
	for {
		off := d.InputOffset()
		tok, err := d.Token()
		if err == io.EOF {
			return out, len(stack) == 0 && out != nil
		}
		if err != nil {
			return nil, false
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack) == 0 && (t.Name.Local != "ShowPlanXML" || t.Name.Space != showplanNamespace) {
				return nil, false
			}
			n := len(stack)
			if start < 0 && n >= 2 && stack[n-1] == "Statements" && stack[n-2] == "Batch" {
				start = off
			}
			stack = append(stack, t.Name.Local)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
			n := len(stack)
			if start >= 0 && n >= 2 && stack[n-1] == "Statements" && stack[n-2] == "Batch" {
				out = append(out, raw[start:d.InputOffset()])
				start = -1
			}
		}
	}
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
