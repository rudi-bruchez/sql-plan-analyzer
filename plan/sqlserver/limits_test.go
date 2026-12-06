package sqlserver

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// readPlan reads an in-memory plan.
func readPlan(b []byte) (*plan.Plan, error) {
	return Read(bytes.NewReader(b), "limits.sqlplan")
}

// wantLimit fails unless err wraps ErrLimit and its message holds one of subs.
func wantLimit(t *testing.T, err error, subs ...string) {
	t.Helper()
	if !errors.Is(err, ErrLimit) {
		t.Fatalf("err = %v, want one wrapping ErrLimit", err)
	}
	for _, s := range subs {
		if strings.Contains(err.Error(), s) {
			return
		}
	}
	t.Fatalf("err = %q, want it to name %q", err, subs)
}

// allocDuring returns the bytes allocated while fn runs.
func allocDuring(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// nested gives n nested empty <a> elements.
func nested(n int) string {
	return strings.Repeat("<a>", n) + strings.Repeat("</a>", n)
}

// nestedComputeScalars gives n Compute Scalar RelOps, each the child of the
// one before, each with one thread of runtime counters.
func nestedComputeScalars(n int) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, `<RelOp NodeId="%d" PhysicalOp="Compute Scalar" LogicalOp="Compute Scalar" EstimateRows="1"><RunTimeInformation><RunTimeCountersPerThread Thread="0" ActualRows="1" ActualExecutions="1" ActualElapsedms="1" ActualCPUms="1"/></RunTimeInformation><ComputeScalar>`, i)
	}
	sb.WriteString(strings.Repeat("</ComputeScalar></RelOp>", n))
	return sb.String()
}

// manyAttrs gives one <a> element with n attributes written by format,
// which takes the attribute's index.
func manyAttrs(n int, format string) string {
	var sb strings.Builder
	sb.WriteString("<a")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, format, i)
	}
	sb.WriteString("/>")
	return sb.String()
}

func TestHarmLimitDepth(t *testing.T) {
	_, err := readPlan(testplans.Showplan(testplans.Stmt(nested(1100))))
	wantLimit(t, err, "1024")
}

func TestHarmLimitDepthAllowsDeepOperators(t *testing.T) {
	p, err := readPlan(testplans.Showplan(testplans.Stmt(nestedComputeScalars(400))))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(p.Statements[0].Nodes); got != 400 {
		t.Fatalf("%d nodes, want 400", got)
	}
}

func TestHarmLimitElements(t *testing.T) {
	_, err := readPlan(testplans.Showplan(testplans.Stmt(strings.Repeat("<a/>", 2_500_000))))
	wantLimit(t, err, "2500000")
}

func TestHarmLimitAttributes(t *testing.T) {
	one := manyAttrs(1000, ` a%d=""`)
	_, err := readPlan(testplans.Showplan(testplans.Stmt(strings.Repeat(one, 4001))))
	wantLimit(t, err, "4000000")
}

func TestHarmLimitAttributesPerElement(t *testing.T) {
	for _, c := range []struct{ name, format string }{
		{"spaces around equals", ` k%d = "x"`},
		{"single quotes", ` k%d='x'`},
		{"no whitespace between attributes", `k%d="x"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			el := manyAttrs(10_001, c.format)
			if c.format[0] != ' ' {
				el = "<a " + el[2:]
			}
			_, err := readPlan(testplans.Showplan(testplans.Stmt(el)))
			wantLimit(t, err, "10000")
		})
	}
	t.Run("twelve million", func(t *testing.T) {
		in := testplans.Showplan(testplans.Stmt("<a" + strings.Repeat(` a=""`, 12_000_000) + "/>"))
		var err error
		alloc := allocDuring(func() { _, err = readPlan(in) })
		wantLimit(t, err, "10000")
		if alloc >= 256<<20 {
			t.Fatalf("Read allocated %d bytes, want under 256 MiB", alloc)
		}
	})
	t.Run("ten thousand", func(t *testing.T) {
		_, err := readPlan(testplans.Showplan(testplans.Stmt(manyAttrs(10_000, ` k%d="x"`))))
		if errors.Is(err, ErrLimit) {
			t.Fatalf("10,000 attributes refused: %v", err)
		}
	})
}

func TestHarmPrescanRefusesDoctype(t *testing.T) {
	root := manyAttrs(20_000, ` k%d="x"`)
	root = `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan"` + root[2:len(root)-2] + ">"
	in := []byte(`<!DOCTYPE x [<!ENTITY e "> <!-- ">]>` + root + `<BatchSequence><Batch><Statements>` + testplans.Stmt("") + testplans.Footer)
	var err error
	alloc := allocDuring(func() { _, err = readPlan(in) })
	wantLimit(t, err, "DOCTYPE")
	if alloc >= 16<<20 {
		t.Fatalf("Read allocated %d bytes, want under 16 MiB", alloc)
	}
}

func TestHarmLimitNameLength(t *testing.T) {
	name := strings.Repeat("n", 1025)
	for _, c := range []struct{ what, el string }{
		{"element", "<" + name + "/>"},
		{"attribute", "<a " + name + `="x"/>`},
	} {
		t.Run(c.what, func(t *testing.T) {
			in := testplans.Showplan(testplans.Stmt(c.el))
			var err error
			alloc := allocDuring(func() { _, err = readPlan(in) })
			wantLimit(t, err, "1024")
			if alloc >= 16<<20 {
				t.Fatalf("Read allocated %d bytes, want under 16 MiB", alloc)
			}
		})
	}
}

func TestHarmPrescanIgnoresText(t *testing.T) {
	first := strings.Repeat(` x = 'a' `, 50_000)
	second := strings.Repeat(`[x] > 'a' AND `, 299_593)
	if len(second) != 4_194_302 {
		t.Fatalf("second text is %d bytes, want 4194302", len(second))
	}
	body := `<StmtSimple StatementText="` + first + `" StatementId="1"/>` +
		`<StmtSimple StatementText="` + second + `" StatementId="2"/>`
	p, err := readPlan(testplans.Showplan(body))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Statements) != 2 || p.Statements[1].Text != second {
		t.Fatalf("%d statements, or the second text was changed", len(p.Statements))
	}
}

func TestHarmLimitAttributeValue(t *testing.T) {
	body := `<StmtSimple StatementText="` + strings.Repeat("x", 4<<20+1) + `" StatementId="1"/>`
	_, err := readPlan(testplans.Showplan(body))
	wantLimit(t, err, "4194304", "4 MiB")
}

func TestHarmLimitOperators(t *testing.T) {
	_, err := readPlan(testplans.Showplan(strings.Repeat(testplans.ScanStmt(19_000), 11)))
	wantLimit(t, err, "200000")
}

func TestHarmLimitStatements(t *testing.T) {
	t.Run("simple", func(t *testing.T) {
		_, err := readPlan(testplans.Showplan(strings.Repeat(`<StmtSimple StatementText="S"/>`, 300_001)))
		wantLimit(t, err, "300000")
	})
	t.Run("cursor operations", func(t *testing.T) {
		cursor := `<StmtCursor StatementText="x"><CursorPlan>` + strings.Repeat(`<Operation OperationType="FetchQuery"/>`, 16) + `</CursorPlan></StmtCursor>`
		_, err := readPlan(testplans.Showplan(strings.Repeat(cursor, 18_751)))
		wantLimit(t, err, "300000")
	})
}

func TestHarmLimitOperatorsPerStatement(t *testing.T) {
	t.Run("over", func(t *testing.T) {
		_, err := readPlan(testplans.Showplan(testplans.ScanStmt(60_001)))
		wantLimit(t, err, "60000")
	})
	t.Run("empty statement among the operators", func(t *testing.T) {
		_, err := readPlan(testplans.Showplan(testplans.Stmt(testplans.Concatenation(0, 60_001, "<StmtSimple/>"))))
		wantLimit(t, err, "60000")
	})
	t.Run("two statements under", func(t *testing.T) {
		p, err := readPlan(testplans.Showplan(testplans.ScanStmt(45_000) + testplans.ScanStmt(45_000)))
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Statements) != 2 {
			t.Fatalf("%d statements, want 2", len(p.Statements))
		}
	})
}

func TestHarmLimitsExactAccepted(t *testing.T) {
	p, err := readPlan(testplans.Showplan(testplans.ScanStmt(59_999)))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(p.Statements[0].Nodes); got != 60_000 {
		t.Fatalf("%d nodes, want 60000", got)
	}
	_, err = readPlan(testplans.Showplan(testplans.ScanStmt(60_000)))
	wantLimit(t, err, "60000")

	// The deepest <a> sits at depth HeaderDepth + n.
	n := 1024 - testplans.HeaderDepth
	if _, err := readPlan(testplans.Showplan(testplans.Stmt(nested(n)))); err != nil {
		t.Fatalf("depth 1024: %v", err)
	}
	_, err = readPlan(testplans.Showplan(testplans.Stmt(nested(n + 1))))
	wantLimit(t, err, "1024")
}

func TestHarmLimitCursorOperations(t *testing.T) {
	cursor := func(plans ...string) string {
		s := `<StmtCursor StatementText="x">`
		for _, p := range plans {
			s += "<CursorPlan>" + p + "</CursorPlan>"
		}
		return s + "</StmtCursor>"
	}
	op := `<Operation OperationType="FetchQuery"/>`
	t.Run("seventeen in one plan", func(t *testing.T) {
		_, err := readPlan(testplans.Showplan(cursor(strings.Repeat(op, 17))))
		wantLimit(t, err, "16")
	})
	t.Run("nine plans of two", func(t *testing.T) {
		plans := make([]string, 9)
		for i := range plans {
			plans[i] = op + op
		}
		_, err := readPlan(testplans.Showplan(cursor(plans...)))
		wantLimit(t, err, "16")
	})
	t.Run("sixteen", func(t *testing.T) {
		var ops strings.Builder
		for i := 1; i <= 16; i++ {
			fmt.Fprintf(&ops, `<Operation OperationType="FetchQuery"><QueryPlan CachedPlanSize="%d"/></Operation>`, i)
		}
		p, err := readPlan(testplans.Showplan(cursor(ops.String())))
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Statements) != 17 {
			t.Fatalf("%d statements, want the cursor and 16 operations", len(p.Statements))
		}
		for _, st := range p.Statements[1:] {
			got := ""
			for _, a := range st.Attributes {
				if a.Name == "QueryPlan.CachedPlanSize" {
					got = a.Value
				}
			}
			if st.Kind != "CursorOperation" || got != strconv.Itoa(st.Index) {
				t.Errorf("statement %d: kind %s, CachedPlanSize %q, want CursorOperation and %d", st.Index, st.Kind, got, st.Index)
			}
		}
	})
}

func TestHarmLimitsAllowCorpus(t *testing.T) {
	files := testcorpus.Files(t)
	if want := len(testcorpus.Provenance(t)); len(files) != want {
		t.Fatalf("%d corpus files, PROVENANCE.tsv lists %d", len(files), want)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Read(bytes.NewReader(raw), f); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
