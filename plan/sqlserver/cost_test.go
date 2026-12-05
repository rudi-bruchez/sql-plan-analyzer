package sqlserver

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// onlyStatement returns the single statement with an operator tree of a plan
// file (path relative to testdata/plans/sqlserver, or a corpus file name).
func onlyStatement(t *testing.T, path string) *plan.Statement {
	t.Helper()
	p := readFile(t, path)
	var hits []*plan.Statement
	for _, st := range p.Statements {
		if len(st.Nodes) > 0 {
			hits = append(hits, st)
		}
	}
	if len(hits) != 1 {
		t.Fatalf("%s: %d statements with an operator tree, want 1", path, len(hits))
	}
	return hits[0]
}

func TestCappedCostUnknown(t *testing.T) {
	// The only capped node of the test plans (measured): node 16 of
	// batch_par_join has the statement cost, above its parent's (node 5).
	st := onlyStatement(t, testcorpus.Path(t, "lab/panel2/batch_par_join.sqlplan"))
	capped, parent := mustNode(t, st, 16), mustNode(t, st, 5)
	if capped.Parent != parent {
		t.Fatalf("node 16's parent is not node 5")
	}
	if math.Abs(capped.SubtreeCost-st.EstimatedCost) > 1e-6 || capped.SubtreeCost <= parent.SubtreeCost {
		t.Fatalf("node 16 cost %v, parent %v, statement %v: not the capped shape", capped.SubtreeCost, parent.SubtreeCost, st.EstimatedCost)
	}
	if capped.OwnCost != nil || parent.OwnCost != nil {
		t.Errorf("OwnCost of node 16 = %s and of node 5 = %s, want nil (unknown)", show(capped.OwnCost), show(parent.OwnCost))
	}
	for _, n := range st.Nodes {
		if n == capped || n == parent {
			continue
		}
		want := n.SubtreeCost
		for _, c := range n.Children {
			want -= c.SubtreeCost
		}
		want = max(want, 0)
		if !near(n.OwnCost, want, 1e-9) {
			t.Errorf("node %d OwnCost = %s, want %v", n.ID, show(n.OwnCost), want)
		}
	}
}

func TestSharesAddUp(t *testing.T) {
	st := onlyStatement(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	if st.ShareBasis != "cpuTime" {
		t.Errorf("ShareBasis = %q, want cpuTime", st.ShareBasis)
	}
	if st.CPUMs == nil || st.UnattributedCPUMs == nil {
		t.Fatalf("CPUMs %s, UnattributedCPUMs %s: want both set", show(st.CPUMs), show(st.UnattributedCPUMs))
	}
	sum := *st.UnattributedCPUMs / *st.CPUMs
	for _, n := range st.Nodes {
		sum += val(n.CPUShare)
	}
	if math.Abs(sum-1) > 0.001 {
		t.Errorf("CPU shares + unattributed = %v, want 1", sum)
	}
	if n := mustNode(t, st, 10); !near(n.CPUShare, 318.0/2084, 0.002) {
		t.Errorf("node 10 CPUShare = %s, want %v", show(n.CPUShare), 318.0/2084)
	}
}

func TestShareBasisFallback(t *testing.T) {
	st := onlyStatement(t, testcorpus.Find(t, "spilltotempdb.sqlplan"))
	if !st.CountersInconsistent {
		t.Fatalf("spilltotempdb: counters not marked inconsistent")
	}
	if st.ShareBasis != "sumSelfCpu" {
		t.Errorf("ShareBasis = %q, want sumSelfCpu", st.ShareBasis)
	}
	var sum float64
	for _, n := range st.Nodes {
		sum += val(n.CPUShare)
	}
	if math.Abs(sum-1) > 0.001 {
		t.Errorf("CPU shares on the sum of self CPU add up to %v, want 1", sum)
	}
}

func TestZeroDenominator(t *testing.T) {
	st := onlyStatement(t, testcorpus.Find(t, "clustered_index_merge.sqlplan"))
	if st.Type != plan.PlanActual {
		t.Fatalf("clustered_index_merge: type %s, want actual", st.Type)
	}
	for _, n := range st.Nodes {
		if n.CPUShare != nil {
			t.Errorf("clustered_index_merge node %d CPUShare = %v, want nil", n.ID, *n.CPUShare)
		}
	}
	st = onlyStatement(t, testcorpus.Path(t, "lab/panel2/batch_par_agg.sqlplan"))
	cpuShares := 0
	for _, n := range st.Nodes {
		if n.IOShare != nil {
			t.Errorf("batch_par_agg node %d IOShare = %v, want nil", n.ID, *n.IOShare)
		}
		if (n.CombinedShare == nil) != (n.CPUShare == nil) || (n.CPUShare != nil && *n.CombinedShare != *n.CPUShare) {
			t.Errorf("batch_par_agg node %d CombinedShare = %s, want CPUShare %s", n.ID, show(n.CombinedShare), show(n.CPUShare))
		}
		if n.CPUShare != nil {
			cpuShares++
		}
	}
	if cpuShares == 0 {
		t.Errorf("batch_par_agg: no node has a CPU share")
	}
}

func TestSegmentElapsedSerialOnly(t *testing.T) {
	st := onlyStatement(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	for _, n := range st.Nodes {
		if n.SegmentElapsedMs != nil {
			t.Errorf("row_par16 node %d SegmentElapsedMs = %v, want nil", n.ID, *n.SegmentElapsedMs)
		}
	}
	st = onlyStatement(t, testcorpus.Path(t, "lab/panel1/mixed_cpu2.sqlplan"))
	if !isSerial(st) || st.ElapsedMs == nil {
		t.Fatalf("mixed_cpu2: serial %v, ElapsedMs %s", isSerial(st), show(st.ElapsedMs))
	}
	root := st.Root()
	if root.SegmentElapsedMs == nil || *root.SegmentElapsedMs > *st.ElapsedMs {
		t.Errorf("mixed_cpu2 root SegmentElapsedMs = %s, want set and at most %v", show(root.SegmentElapsedMs), *st.ElapsedMs)
	}
}

func TestSegmentCPUAdditive(t *testing.T) {
	checked := 0
	for _, f := range testcorpus.Files(t) {
		p := readFile(t, f)
		for _, st := range p.Statements {
			if st.Type != plan.PlanActual {
				continue
			}
			for _, n := range st.Nodes {
				want := val(n.SelfCPUMs)
				rows, bytes := 0.0, val(n.DataBytes)
				for _, c := range n.Children {
					want += val(c.SegmentCPUMs)
					rows += val(c.SegmentRows)
					bytes += val(c.SegmentDataBytes)
				}
				if math.Abs(val(n.SegmentCPUMs)-want) > 1e-6 {
					t.Errorf("%s st%d node %d SegmentCPUMs = %s, want %v", filepath.Base(f), st.Index, n.ID, show(n.SegmentCPUMs), want)
				}
				// Segment rows and data volume add up the same way.
				own := n.EstTotalRows
				if n.ActualTotalRows != nil {
					own = *n.ActualTotalRows
				}
				if !near(n.SegmentRows, own+rows, 1e-6) || !near(n.SegmentDataBytes, bytes, 1e-6) {
					t.Errorf("%s st%d node %d SegmentRows %s, SegmentDataBytes %s: want %v, %v", filepath.Base(f), st.Index, n.ID, show(n.SegmentRows), show(n.SegmentDataBytes), own+rows, bytes)
				}
				checked++
			}
		}
	}
	if checked < 100 {
		t.Errorf("only %d nodes checked", checked)
	}
	t.Logf("%d nodes checked", checked)
}
