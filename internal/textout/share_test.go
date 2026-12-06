package textout_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/sqlserver"
)

// TestHarmShareTextPartialSum: the text output of a statement whose sum of
// self CPU is partial shows no CPU share and says why in one line.
func TestHarmShareTextPartialSum(t *testing.T) {
	op := func(id int, name, threads, children string) string {
		return `<RelOp NodeId="` + string(rune('0'+id)) + `" PhysicalOp="` + name + `" LogicalOp="` + name + `" EstimatedExecutionMode="Row" EstimateRows="1" EstimatedTotalSubtreeCost="1"><RunTimeInformation>` +
			threads + `</RunTimeInformation><Generic>` + children + `</Generic></RelOp>`
	}
	th := func(cpu string) string {
		if cpu == "" {
			return `<RunTimeCountersPerThread Thread="0" ActualRows="1" ActualExecutions="1" ActualExecutionMode="Row"/>`
		}
		return `<RunTimeCountersPerThread Thread="0" ActualRows="1" ActualExecutions="1" ActualElapsedms="` + cpu + `" ActualCPUms="` + cpu + `" ActualExecutionMode="Row"/>`
	}
	doc := `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.6" Build="16.0.4255.2"><BatchSequence><Batch><Statements><StmtSimple StatementId="1" StatementText="select 1" StatementType="SELECT"><QueryPlan DegreeOfParallelism="1">` +
		op(0, "Concatenation", th("100000000"), op(1, "Table Scan", th("40"), "")+op(2, "Table Scan", th(""), "")+op(3, "Table Scan", th("1"), "")) +
		`</QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`
	p, err := sqlserver.Read(strings.NewReader(doc), "partial")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := textout.Text(&b, p, 10); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if regexp.MustCompile(`CPU share [0-9]`).MatchString(out) {
		t.Errorf("a CPU share is shown:\n%s", out)
	}
	if n := strings.Count(out, "the sum of self CPU is not known"); n != 1 {
		t.Errorf("the reason is given %d times, want once:\n%s", n, out)
	}
}
