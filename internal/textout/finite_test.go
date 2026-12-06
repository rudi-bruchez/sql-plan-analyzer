package textout_test

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/textout"
)

// numericAttrs are the attribute names the builder reads as numbers (the names
// passed to elem.num, elem.numPtr and parseNum). Attributes read as strings,
// such as ParentObjectId, keep their values, since Text prints them verbatim.
var numericAttrs = strings.Fields(`ActualCPUms ActualElapsedms ActualExecutions
ActualLobLogicalReads ActualLogicalReads ActualPhysicalReads ActualReadAheads
ActualRows ActualRowsRead AvgRowSize CpuTime DegreeOfParallelism DesiredMemory
ElapsedTime EstimatedTotalSubtreeCost EstimateRebinds EstimateRewinds
EstimateRows EstimateRowsWithoutRowGoal GrantedMemory GrantWaitTime Impact
LastRequestedMemory MaxQueryMemory MaxUsedMemory ModificationCount NodeId
RequestedMemory RequiredMemory SamplingPercent SegmentReads SegmentSkips
SerialDesiredMemory SerialRequiredMemory StatementId StatementSubTreeCost
TableCardinality Thread UdfCpuTime UdfElapsedTime WaitCount WaitTimeMs
Input Output UsedMemoryGrant`)

// setAttrs sets the numeric attributes of the elements named in elems (every
// element when elems is empty) to value, restricted to the attributes in only
// when it is not empty.
func setAttrs(doc, value string, elems, only []string) string {
	names := numericAttrs
	if len(only) > 0 {
		names = only
	}
	tag := regexp.MustCompile(`<([A-Za-z]+)(\s[^>]*?)?(/?)>`)
	return tag.ReplaceAllStringFunc(doc, func(t string) string {
		m := tag.FindStringSubmatch(t)
		if len(elems) > 0 {
			ok := false
			for _, e := range elems {
				ok = ok || e == m[1]
			}
			if !ok {
				return t
			}
		}
		attrs := m[2]
		for _, n := range names {
			re := regexp.MustCompile(`(\s` + n + `=")[^"]*"`)
			attrs = re.ReplaceAllString(attrs, `${1}`+value+`"`)
		}
		return "<" + m[1] + attrs + m[3] + ">"
	})
}

func TestHarmNoNonFiniteInOutput(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(testcorpus.Dir(t), "lab", "panel1", "row_par16.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(src)
	for _, e := range []string{"<RunTimeCountersPerThread ", "<QueryTimeStats ", "<WaitStats>", "<Wait ", "<MemoryGrantInfo "} {
		if !strings.Contains(doc, e) {
			t.Fatalf("row_par16 lacks %s", e)
		}
	}
	mixed := func(big, small string) string {
		d := setAttrs(doc, big, []string{"RunTimeCountersPerThread", "Wait"}, nil)
		d = setAttrs(d, big, []string{"MemoryGrantInfo"}, []string{"GrantedMemory"})
		d = setAttrs(d, small, []string{"QueryTimeStats", "RelOp"}, nil)
		return setAttrs(d, small, []string{"MemoryGrantInfo"}, []string{"MaxUsedMemory"})
	}
	variants := []struct{ name, doc string }{
		{"NaN", setAttrs(doc, "NaN", nil, nil)},
		{"1e308", setAttrs(doc, "1e308", nil, nil)},
		{"-1e308", setAttrs(doc, "-1e308", nil, nil)},
		{"1e-300", setAttrs(doc, "1e-300", nil, nil)},
		{"ids 1e20", setAttrs(doc, "1e20", nil, []string{"NodeId", "Thread", "StatementId", "DegreeOfParallelism"})},
		{"mixed", mixed("2e30", "5e-31")},
		{"mixed reversed", mixed("5e-31", "2e30")},
	}
	for _, v := range variants {
		t.Run(v.name, func(t *testing.T) {
			if v.doc == doc {
				t.Fatal("the variant changed nothing")
			}
			p, err := textout.LoadBytes("v.sqlplan", []byte(v.doc), nil, "")
			if err != nil {
				t.Fatal(err)
			}
			var j bytes.Buffer
			if err := textout.JSON(&j, p); err != nil {
				t.Fatalf("JSON: %v", err)
			}
			var b bytes.Buffer
			if err := textout.Text(&b, p, 15); err != nil {
				t.Fatalf("Text: %v", err)
			}
			for _, bad := range []string{"NaN", "Inf"} {
				if i := strings.Index(b.String(), bad); i >= 0 {
					t.Errorf("text output holds %q near %q", bad, b.String()[max(0, i-40):min(len(b.String()), i+40)])
				}
			}
			for _, out := range []string{j.String(), b.String()} {
				// the value of an out-of-range float to int conversion on amd64
				if strings.Contains(out, "-9223372036854775808") || strings.Contains(out, "9223372036854775807") {
					t.Error("an output holds an out-of-range integer")
				}
			}
			if v.name != "mixed" {
				return
			}
			threads := 0
			for _, s := range p.Statements {
				for _, n := range s.Nodes {
					if n.EstRows != 0 {
						t.Errorf("node %d EstRows = %v, want 0 (5e-31 is read as 0)", n.ID, n.EstRows)
					}
					for _, th := range n.Threads {
						threads++
						if th.ElapsedMs != nil {
							t.Errorf("node %d thread %d ElapsedMs = %v, want nil (2e30 is absent)", n.ID, th.Thread, *th.ElapsedMs)
						}
					}
				}
			}
			if threads == 0 {
				t.Error("the plan has no thread counters")
			}
		})
	}
}

// TestHarmUnreadableRowsNotAvailable: an ActualRows out of range and an
// EstimateRows of NaN are not available, never 0 rows labeled measured or
// estimated, in the model and in the text output.
func TestHarmUnreadableRowsNotAvailable(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(testcorpus.Dir(t), "lab", "panel1", "row_par16.sqlplan"))
	if err != nil {
		t.Fatal(err)
	}
	doc := setAttrs(string(src), "1e40", []string{"RunTimeCountersPerThread"}, []string{"ActualRows"})
	doc = setAttrs(doc, "NaN", []string{"RelOp"}, []string{"EstimateRows"})
	p, err := textout.LoadBytes("v.sqlplan", []byte(doc), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	threads := 0
	for _, s := range p.Statements {
		for _, n := range s.Nodes {
			if !n.EstRowsUnknown {
				t.Errorf("node %d EstRowsUnknown = false, want true (EstimateRows is NaN)", n.ID)
			}
			if len(n.Threads) > 0 {
				threads++
				if n.ActualTotalRows != nil || n.ActualRowsPerExecution != nil || n.ErrorFactor != nil {
					t.Errorf("node %d actual rows %v, per execution %v, error factor %v; want nil (ActualRows is 1e40)", n.ID, n.ActualTotalRows, n.ActualRowsPerExecution, n.ErrorFactor)
				}
			}
			if n.SegmentRows != nil {
				t.Errorf("node %d SegmentRows = %v, want nil", n.ID, *n.SegmentRows)
			}
		}
	}
	if threads == 0 {
		t.Fatal("the plan has no thread counters")
	}
	var b bytes.Buffer
	if err := textout.Text(&b, p, 15); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	for _, re := range []string{`estimated rows 0\b`, `actual rows 0\b`, `rows per execution estimated 0\b`, `actual 0\b`, `\b0 rows \((measured|estimated)\)`} {
		if m := regexp.MustCompile(re).FindString(out); m != "" {
			t.Errorf("text output shows %q for rows that could not be read", m)
		}
	}
	if !strings.Contains(out, "estimated rows not available") || !strings.Contains(out, "actual rows not available") {
		t.Errorf("text output does not say the rows are not available:\n%s", out)
	}
}
