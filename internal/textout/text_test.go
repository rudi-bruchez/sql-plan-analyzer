package textout

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// sectionTitles are the section headers of spec 12, in order. The top
// operators title is matched by prefix since it depends on the plan type.
var sectionTitles = []string{
	"## Plan type",
	"## Plan warnings",
	"## Timing",
	"## Top operators",
	"## Top segments",
	"## Top operators by data volume",
	"## Estimate errors",
	"## Parallelism",
	"## Parameters",
	"## Memory grant",
	"## Waits",
	"## Analysis findings",
	"## Missing indexes",
	"## Operator tree",
}

func load(t *testing.T, path string) *plan.Plan {
	t.Helper()
	p, err := Load(path)
	if err != nil {
		t.Fatalf("Load(%s): %v", path, err)
	}
	return p
}

func text(t *testing.T, p *plan.Plan) string {
	t.Helper()
	var b bytes.Buffer
	if err := Text(&b, p, 15); err != nil {
		t.Fatalf("Text: %v", err)
	}
	return b.String()
}

// headers returns the lines of out that start with "## ".
func headers(out string) []string {
	var h []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "## ") {
			h = append(h, l)
		}
	}
	return h
}

func TestTextSectionOrder(t *testing.T) {
	p := load(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	if len(p.Statements) != 1 {
		t.Fatalf("%d statements, want 1", len(p.Statements))
	}
	h := headers(text(t, p))
	if len(h) != len(sectionTitles) {
		t.Fatalf("%d section headers, want %d: %q", len(h), len(sectionTitles), h)
	}
	for i, want := range sectionTitles {
		if !strings.HasPrefix(h[i], want) {
			t.Errorf("section %d is %q, want a title starting with %q", i, h[i], want)
		}
	}
	// The plain "## Top operators" prefix also matches the data volume
	// title: the fourth header must be the self time one.
	if strings.Contains(h[3], "data volume") {
		t.Errorf("section 3 is %q, want the top operators by self time", h[3])
	}
	// The root Gather Streams waits 4 ms once capped at the statement
	// elapsed (spec 8.1.2), below the 10 % threshold: no row for it.
	if out := text(t, p); strings.Contains(out, "wait at exchange 0 ") {
		t.Errorf("row_par16 lists the wait at exchange 0, want none (4 ms once capped)")
	}
}

func TestTextEstimatedSaysEstimated(t *testing.T) {
	p := load(t, testcorpus.Path(t, "lab/panel1/txt_est.xml"))
	var st *plan.Statement
	for _, s := range p.Statements {
		if len(s.Nodes) > 0 {
			st = s
			break
		}
	}
	if st == nil || st.Type != plan.PlanEstimated {
		t.Fatalf("no estimated statement with operators in txt_est.xml")
	}
	found := false
	for _, h := range headers(text(t, p)) {
		if strings.HasPrefix(h, "## Top operators") && !strings.Contains(h, "data volume") {
			found = true
			if !strings.Contains(h, "estimated") {
				t.Errorf("top operators title %q does not say estimated", h)
			}
		}
	}
	if !found {
		t.Fatal("no top operators section")
	}
}

func TestTextStripsControls(t *testing.T) {
	st := plan.NewStatement()
	st.Kind = "StmtSimple"
	st.Text = "SELECT 1\n## Timing\r\nFROM t"
	st.TextSource = "plan"
	st.Type = plan.PlanEstimated
	n := plan.NewNode()
	n.ID = 0
	n.PhysicalOp = "Clustered Index Scan"
	n.LogicalOp = "Clustered Index Scan"
	n.Object = "[dbo].[evil\x1b[2J\u0085x\n## Timing]"
	n.Index = "ix\u2028## Timing\u2029end"
	st.Nodes = []*plan.Node{n}
	p := &plan.Plan{Engine: plan.EngineSQLServer, Source: "crafted.sqlplan", Statements: []*plan.Statement{st}}
	out := text(t, p)

	for _, r := range out {
		if r == '\n' {
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || unicode.IsControl(r) || r == 0x2028 || r == 0x2029 {
			t.Fatalf("output holds control character %U", r)
		}
	}
	timing, quoted, flattened := 0, 0, 0
	for _, l := range strings.Split(out, "\n") {
		if l == "## Timing" {
			timing++
		}
		if l == "| ## Timing" {
			quoted++
		}
		if strings.Contains(l, "evil[2Jx## Timing].ix## Timingend") {
			flattened++
		}
	}
	if timing != 1 {
		t.Errorf("%d lines are exactly \"## Timing\", want 1 (the real header)", timing)
	}
	if quoted != 1 {
		t.Errorf("%d lines are \"| ## Timing\", want 1 (the statement text)", quoted)
	}
	if flattened == 0 {
		t.Errorf("the object name is not printed flattened on one line:\n%s", out)
	}
}

func TestTextTruncationMark(t *testing.T) {
	p := load(t, testcorpus.Path(t, "lab/panel1/long_statement.sqlplan"))
	if out := text(t, p); !strings.Contains(out, "probably truncated by SQL Server") {
		t.Errorf("no truncation mark in the text output")
	}
}

func TestTextOutputAllCorpus(t *testing.T) {
	files := testcorpus.Files(t)
	if len(files) == 0 {
		t.Fatal("no plan files")
	}
	for _, f := range files {
		p := load(t, f)
		out := text(t, p)
		if len(p.Statements) > 0 && !strings.Contains(out, "## Plan type") {
			t.Errorf("%s: no statement section", f)
		}
	}

	// Counters that exceed the statement totals are said, and no negative
	// unattributed CPU is printed.
	out := text(t, load(t, testcorpus.Find(t, "spilltotempdb.sqlplan")))
	if !strings.Contains(out, "counters are inconsistent") {
		t.Errorf("spilltotempdb: the timing section does not say the counters are inconsistent")
	}
	if strings.Contains(out, "CPU not reported by any operator: -") {
		t.Errorf("spilltotempdb: negative unattributed CPU printed")
	}

	t.Run("no statement", func(t *testing.T) {
		p := &plan.Plan{Engine: plan.EngineSQLServer, Source: "empty.sqlplan"}
		if out := text(t, p); !strings.Contains(out, "No statement in this plan") {
			t.Errorf("text of a plan without statement: %q", out)
		}
		var b bytes.Buffer
		if err := JSON(&b, p); err != nil {
			t.Fatalf("JSON: %v", err)
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal(b.Bytes(), &m); err != nil {
			t.Fatalf("JSON does not parse: %v", err)
		}
		if s := strings.TrimSpace(string(m["statements"])); s != "[]" {
			t.Errorf("statements = %s, want []", s)
		}
	})
}

func TestJSONRoundTrip(t *testing.T) {
	p := load(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	var b bytes.Buffer
	if err := JSON(&b, p); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b.Bytes(), &m); err != nil {
		t.Fatalf("JSON does not parse: %v", err)
	}
	for _, k := range []string{"engine", "source", "statements"} {
		if _, ok := m[k]; !ok {
			t.Errorf("key %q missing", k)
		}
	}
	if len(m) != 3 {
		t.Errorf("%d keys, want 3 (engine, source, statements)", len(m))
	}
	var back plan.Plan
	if err := json.Unmarshal(b.Bytes(), &back); err != nil {
		t.Fatalf("unmarshal into plan.Plan: %v", err)
	}
	if len(back.Statements) != len(p.Statements) {
		t.Fatalf("%d statements, want %d", len(back.Statements), len(p.Statements))
	}
	got, want := back.Statements[0], p.Statements[0]
	if len(got.Nodes) != len(want.Nodes) {
		t.Errorf("%d nodes, want %d", len(got.Nodes), len(want.Nodes))
	}
	gn, wn := got.Node(10), want.Node(10)
	if gn == nil || wn == nil {
		t.Fatal("node 10 missing")
	}
	if wn.SelfElapsedMs == nil || gn.SelfElapsedMs == nil || *gn.SelfElapsedMs != *wn.SelfElapsedMs {
		t.Errorf("node 10 selfElapsedMs = %v, want %v", gn.SelfElapsedMs, wn.SelfElapsedMs)
	}
	if len(got.Findings) != len(want.Findings) {
		t.Errorf("%d findings in the JSON, want %d", len(got.Findings), len(want.Findings))
	}
}

func TestDetectEngine(t *testing.T) {
	read := func(p string) []byte {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	idx := testcorpus.Find(t, "index_delete.sqplan")
	if e := DetectEngine(idx, read(idx)); e != plan.EngineSQLServer {
		t.Errorf("index_delete.sqplan: %q, want sqlserver", e)
	}
	row := testcorpus.Path(t, "lab/panel1/row_par16.sqlplan")
	if e := DetectEngine("copy.txt", read(row)); e != plan.EngineSQLServer {
		t.Errorf(".txt copy of a plan: %q, want sqlserver", e)
	}
	pg := filepath.Join(testcorpus.Dir(t), "..", "postgres", "lab", "pg_loops.json")
	if e := DetectEngine(pg, read(pg)); e != plan.EnginePostgres {
		t.Errorf("pg_loops.json: %q, want postgres", e)
	}
	if e := DetectEngine("query.sql", []byte("SELECT 1;\n")); e != "" {
		t.Errorf("a .sql file: %q, want neither", e)
	}
}

func TestCompanionLoaded(t *testing.T) {
	src := testcorpus.Path(t, "lab/panel1/long_statement.sqlplan")
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	orig, err := LoadBytes(src, data, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !orig.Statements[0].TextTruncated {
		t.Fatal("statement 0 is not marked truncated")
	}
	dir := t.TempDir()
	planPath := filepath.Join(dir, "long_statement.sqlplan")
	if err := os.WriteFile(planPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	full := orig.Statements[0].Text + ", 99999)"
	if err := os.WriteFile(filepath.Join(dir, "long_statement.sql"), []byte(full+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := load(t, planPath)
	if got := p.Statements[0].TextSource; got != "companion" {
		t.Errorf("TextSource %q, want companion", got)
	}
}

// TestTextReadsShareFields: the text output prints the unattributed CPU row
// and the data share from the fields Go computed, so it and the page agree.
func TestTextReadsShareFields(t *testing.T) {
	p := load(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	st := p.Statements[0]
	if out := text(t, p); !strings.Contains(out, "CPU not reported by any operator: 667 ms") {
		t.Fatalf("row_par16: no unattributed CPU line of 667 ms")
	}
	st.UnattributedCPUListed = false
	if out := text(t, p); strings.Contains(out, "CPU not reported by any operator: 667") {
		t.Errorf("unattributed CPU printed although UnattributedCPUListed is false")
	}
	var top *plan.Node
	for _, n := range st.Nodes {
		if n.DataBytes != nil && (top == nil || *n.DataBytes > *top.DataBytes) {
			top = n
		}
	}
	half := 0.5
	top.DataBytesShare = &half
	if out := text(t, p); !strings.Contains(out, "(50.0 % of the summed operator output)") {
		t.Errorf("data share not read from DataBytesShare")
	}
}

// TestTextSegmentRowsBasis: segment rows say whether they are actual or
// estimated, and on an actual plan they count actual rows only (row_par16:
// 4,002,709 at the root, not 6,003,010 with the estimates of the two
// Compute Scalars without counters).
func TestTextSegmentRowsBasis(t *testing.T) {
	out := text(t, load(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan")))
	if !strings.Contains(out, "segment at node 0 Parallelism (Gather Streams): CPU 1,417 ms, actual rows 4,002,709,") {
		t.Errorf("row_par16: root segment line does not give 4,002,709 actual rows")
	}
	est := text(t, load(t, testcorpus.Path(t, "lab/panel1/txt_est.xml")))
	if !strings.Contains(est, "estimated subtree cost 0.0032842, estimated rows 3,") {
		t.Errorf("txt_est: segment line does not say estimated rows")
	}
}

// TestTextReadsOverviewFields: the parameter difference and the
// non-default SET options are the Go fields the page reads too.
func TestTextReadsOverviewFields(t *testing.T) {
	out := text(t, load(t, testcorpus.Find(t, "inequality_index.sqlplan")))
	if !strings.Contains(out, "runtime '2009-01-01 00:00:00.000' (differs)") {
		t.Error("inequality_index: the differing parameter is not marked")
	}
	const xmlPlan = `<ShowPlanXML xmlns="http://schemas.microsoft.com/sqlserver/2004/07/showplan" Version="1.564" Build="16.0.4265.3"><BatchSequence><Batch><Statements><StmtSimple StatementText="SELECT 1 FROM t" StatementId="1" StatementType="SELECT"><StatementSetOptions ANSI_NULLS="false" ARITHABORT="true" QUOTED_IDENTIFIER="true"/><QueryPlan DegreeOfParallelism="1"><RelOp NodeId="0" PhysicalOp="Constant Scan" LogicalOp="Constant Scan" EstimateRows="1" EstimatedTotalSubtreeCost="0.001"><ConstantScan/></RelOp></QueryPlan></StmtSimple></Statements></Batch></BatchSequence></ShowPlanXML>`
	p, err := LoadBytes("synthetic.sqlplan", []byte(xmlPlan), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Statements[0].NonDefaultSetOptions; len(got) != 1 || got[0] != "ANSI_NULLS" {
		t.Errorf("nonDefaultSetOptions %v, want [ANSI_NULLS]", got)
	}
	if out := text(t, p); !strings.Contains(out, "SET options not at their default: ANSI_NULLS false.") {
		t.Errorf("text lacks the non-default SET line:\n%s", out)
	}
}

// TestHarmTextAllRows: Text with every row (math.MaxInt32, as the child
// process prints it) on a serial actual statement of 40,000 Table Scans
// under a Concatenation, one thread of counters each, takes under 2 s. On
// the 1.0 code topSegments walked every node once per printed row: 20,000
// scans took 2.6 s and 54,000 took 42 s.
func TestHarmTextAllRows(t *testing.T) {
	p, err := LoadBytes("rows.sqlplan", testplans.CounterScanPlan(40_000, 1, 1), nil, plan.EngineSQLServer)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	testplans.WithinTime(t, 2*time.Second, func() {
		err = Text(&buf, p, math.MaxInt32)
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(buf.String(), ". segment at node "); n < 40_000 {
		t.Errorf("%d segment rows printed, want at least 40,000: check the plan's shape", n)
	}
}
