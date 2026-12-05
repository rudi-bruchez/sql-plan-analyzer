package sqlserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// extractReference is one file of testdata/expected/extract, written by
// scripts/extract-reference.py from extract.py (spec section 13, first layer).
type extractReference struct {
	Plan           string                                     `json:"plan"`
	ExtractVersion string                                     `json:"extractVersion"`
	Statements     map[string]map[string]extractReferenceNode `json:"statements"`
}

type extractReferenceNode struct {
	SelfElapsedMs float64 `json:"selfElapsedMs"`
	SelfCPUMs     float64 `json:"selfCpuMs"`
}

// TestExtractReference compares self elapsed and self CPU with the values
// extract.py 1.6.1 computes on the statements where it is right. Nodes
// without runtime counters (extract.py says 0, the model nil), exchanges
// (their self CPU differs by design, spec 8.1.2) and statements with
// inconsistent counters are left out. A node whose counters have no
// ActualElapsedms (or no ActualCPUms) on any thread, as in plans from
// before SQL Server 2016 SP1 or from lightweight profiling, has no measured
// self time: the model says nil and extract.py 0, so the test only checks
// that extract.py says 0 there.
func TestExtractReference(t *testing.T) {
	const tol = 0.5
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "expected", "extract", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no reference file in testdata/expected/extract")
	}
	compared, untimed := 0, 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var ref extractReference
		if err := json.Unmarshal(b, &ref); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		if ref.ExtractVersion != "1.6.1" {
			t.Fatalf("%s: extractVersion %q, want 1.6.1", f, ref.ExtractVersion)
		}
		for sid, nodes := range ref.Statements {
			id, err := strconv.Atoi(sid)
			if err != nil {
				t.Fatalf("%s: statement id %q: %v", f, sid, err)
			}
			st := statementByID(t, ref.Plan, id)
			if st.CountersInconsistent {
				continue
			}
			for nid, want := range nodes {
				id, err := strconv.Atoi(nid)
				if err != nil {
					t.Fatalf("%s: node id %q: %v", f, nid, err)
				}
				n := mustNode(t, st, id)
				if len(n.Threads) == 0 || n.Exchange {
					continue
				}
				timed := false
				for _, m := range []struct {
					what string
					key  counterKey
					got  *float64
					want float64
				}{
					{"self elapsed", elapsed, n.SelfElapsedMs, want.SelfElapsedMs},
					{"self CPU", cpu, n.SelfCPUMs, want.SelfCPUMs},
				} {
					if len(threadValues(n, m.key)) == 0 {
						if m.got != nil || m.want != 0 {
							t.Errorf("%s statement %d node %d (%s): no %s counter, yet model %s and extract.py %v", ref.Plan, st.ID, n.ID, n.PhysicalOp, m.what, show(m.got), m.want)
						}
						continue
					}
					timed = true
					checkReference(t, ref.Plan, st, n, m.what, m.got, m.want, tol)
				}
				if timed {
					compared++
				} else {
					untimed++
				}
			}
		}
	}
	t.Logf("compared %d nodes with extract.py over %d plans (%d nodes with counters but no time counter not compared)", compared, len(files), untimed)
	if compared < 100 {
		t.Fatalf("compared %d nodes, want at least 100", compared)
	}
}

func checkReference(t *testing.T, rel string, st *plan.Statement, n *plan.Node, what string, got *float64, want, tol float64) {
	t.Helper()
	if !near(got, want, tol) {
		t.Errorf("%s statement %d node %d (%s): %s %s, extract.py %v", rel, st.ID, n.ID, n.PhysicalOp, what, show(got), want)
	}
}
