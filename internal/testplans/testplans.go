// Package testplans builds showplan inputs for the tests of other packages.
// It is a plain package so that _test files of several packages can share the
// same recipes; only test files import it. Every input is built in memory.
package testplans

import (
	"strconv"
	"strings"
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
