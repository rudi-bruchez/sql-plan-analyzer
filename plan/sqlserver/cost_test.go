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

	// Both bases set, by hand from mixed_cpu2.sqlplan: node 6 (Clustered
	// Index Seek, row mode leaf) has ActualCPUms 247 and ActualLogicalReads
	// 574982 (ActualPhysicalReads 0); node 5 has the only other logical
	// reads, 30355; CpuTime is 647.
	st = onlyStatement(t, testcorpus.Path(t, "lab/panel1/mixed_cpu2.sqlplan"))
	n := mustNode(t, st, 6)
	cpuShare, ioShare := 247.0/647, 574982.0/(574982+30355)
	if !near(n.CPUShare, cpuShare, 1e-9) || !near(n.IOShare, ioShare, 1e-9) || !near(n.CombinedShare, (cpuShare+ioShare)/2, 1e-9) {
		t.Errorf("mixed_cpu2 node 6 shares CPU %s, I/O %s, combined %s: want %v, %v, %v",
			show(n.CPUShare), show(n.IOShare), show(n.CombinedShare), cpuShare, ioShare, (cpuShare+ioShare)/2)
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

	// The cap at the statement elapsed: with ElapsedTime lowered to 300 ms,
	// the root (646 ms uncapped) and node 2 (Nested Loops, 639 ms) are
	// capped at 300, and node 6 (247 ms) is left as it is.
	if !near(root.SegmentElapsedMs, 646, 1e-9) {
		t.Fatalf("mixed_cpu2 root SegmentElapsedMs = %s, want 646 before the cap", show(root.SegmentElapsedMs))
	}
	lowered := 300.0
	st.ElapsedMs = &lowered
	computeCosts(st)
	for id, want := range map[int]float64{0: 300, 2: 300, 6: 247} {
		if n := mustNode(t, st, id); !near(n.SegmentElapsedMs, want, 1e-9) {
			t.Errorf("mixed_cpu2 with ElapsedMs 300: node %d SegmentElapsedMs = %s, want %v", id, show(n.SegmentElapsedMs), want)
		}
	}
}

// TestSegmentSumsAdditive checks the subtree sums the diagram shows on a
// collapsed subtree (spec 9.4): each is the node's own value plus its
// children's sums, nil only when no node of the subtree has the value.
func TestSegmentSumsAdditive(t *testing.T) {
	type pair struct {
		name     string
		own, seg func(*plan.Node) *float64
	}
	pairs := []pair{
		{"logical reads", func(n *plan.Node) *float64 { return n.LogicalReads }, func(n *plan.Node) *float64 { return n.SegmentLogicalReads }},
		{"CPU share", func(n *plan.Node) *float64 { return n.CPUShare }, func(n *plan.Node) *float64 { return n.SegmentCPUShare }},
		{"I/O share", func(n *plan.Node) *float64 { return n.IOShare }, func(n *plan.Node) *float64 { return n.SegmentIOShare }},
		{"combined share", func(n *plan.Node) *float64 { return n.CombinedShare }, func(n *plan.Node) *float64 { return n.SegmentCombinedShare }},
	}
	checked := 0
	for _, f := range testcorpus.Files(t) {
		p := readFile(t, f)
		for _, st := range p.Statements {
			for _, n := range st.Nodes {
				for _, pr := range pairs {
					want, any := val(pr.own(n)), pr.own(n) != nil
					for _, c := range n.Children {
						want += val(pr.seg(c))
						any = any || pr.seg(c) != nil
					}
					got := pr.seg(n)
					if (got != nil) != any || math.Abs(val(got)-want) > 1e-9 {
						t.Errorf("%s st%d node %d segment %s = %s, want %v (present %v)", filepath.Base(f), st.Index, n.ID, pr.name, show(got), want, any)
					}
				}
				checked++
			}
		}
	}
	if checked < 100 {
		t.Errorf("only %d nodes checked", checked)
	}
	// row_par16: node 11 (Repartition Streams) and node 12 (Compute Scalar)
	// read nothing; the subtree's reads are those of node 13, the scan of
	// big, 30549 logical reads.
	st := onlyStatement(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	if n := mustNode(t, st, 11); !near(n.SegmentLogicalReads, 30549, 1e-9) {
		t.Errorf("row_par16 node 11 SegmentLogicalReads = %s, want 30549", show(n.SegmentLogicalReads))
	}
	if n := mustNode(t, st, 11); !near(n.SegmentCPUShare, val(n.CPUShare)+val(mustNode(t, st, 13).CPUShare), 1e-12) {
		t.Errorf("row_par16 node 11 SegmentCPUShare = %s", show(n.SegmentCPUShare))
	}
	t.Logf("%d nodes checked", checked)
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
				// Segment rows and data volume add up the same way; on an
				// actual plan segment rows count actual rows only.
				own := val(n.ActualTotalRows)
				if math.Abs(val(n.SegmentRows)-(own+rows)) > 1e-6 || !near(n.SegmentDataBytes, bytes, 1e-6) {
					t.Errorf("%s st%d node %d SegmentRows %s, SegmentDataBytes %s: want %v, %v", filepath.Base(f), st.Index, n.ID, show(n.SegmentRows), show(n.SegmentDataBytes), own+rows, bytes)
				}
				checked++
			}
		}
	}
	// DataBytes uses actual rows when known: mixed_cpu2 node 5 (Clustered
	// Index Scan) returned 200000 rows against an estimate of 346410, with
	// AvgRowSize 119.
	st := onlyStatement(t, testcorpus.Path(t, "lab/panel1/mixed_cpu2.sqlplan"))
	if n := mustNode(t, st, 5); !near(n.DataBytes, 200000*119, 1e-6) {
		t.Errorf("mixed_cpu2 node 5 DataBytes = %s, want %v", show(n.DataBytes), 200000*119)
	}
	if checked < 100 {
		t.Errorf("only %d nodes checked", checked)
	}
	t.Logf("%d nodes checked", checked)
}

// TestUnattributedCPUShare: the unattributed CPU row takes the rest of the
// CPU share column (spec 8.1.5): row_par16, 667 of 2,084 ms.
func TestUnattributedCPUShare(t *testing.T) {
	st := statementByID(t, "lab/panel1/row_par16.sqlplan", 1)
	if st.UnattributedCPUShare == nil || math.Abs(*st.UnattributedCPUShare-667.0/2084) > 0.001 {
		t.Fatalf("UnattributedCPUShare = %s, want 0.320 (667 / 2,084)", show(st.UnattributedCPUShare))
	}
	sum := *st.UnattributedCPUShare
	for _, n := range st.Nodes {
		if n.CPUShare != nil {
			sum += *n.CPUShare
		}
	}
	if math.Abs(sum-1) > 0.01 {
		t.Errorf("CPU shares with the unattributed row sum to %v, want 1", sum)
	}
}

// TestVolumeShares: actual rows, rows read and data size over their sums
// over the statement's operators (spec 9.7); segment shares are subtree
// sums, so the root's is 1.
func TestVolumeShares(t *testing.T) {
	st := onlyStatement(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	type field struct {
		name  string
		value func(*plan.Node) *float64
		share func(*plan.Node) *float64
		seg   func(*plan.Node) *float64
	}
	fields := []field{
		{"actual rows", func(n *plan.Node) *float64 { return n.ActualTotalRows }, func(n *plan.Node) *float64 { return n.ActualRowsShare }, func(n *plan.Node) *float64 { return n.SegmentRowsShare }},
		{"rows read", func(n *plan.Node) *float64 { return n.RowsRead }, func(n *plan.Node) *float64 { return n.RowsReadShare }, func(n *plan.Node) *float64 { return n.SegmentRowsReadShare }},
		{"data size", func(n *plan.Node) *float64 { return n.DataBytes }, func(n *plan.Node) *float64 { return n.DataBytesShare }, func(n *plan.Node) *float64 { return n.SegmentDataBytesShare }},
	}
	for _, f := range fields {
		var sum float64
		for _, n := range st.Nodes {
			if v := f.value(n); v != nil {
				sum += *v
			}
		}
		if sum <= 0 {
			t.Fatalf("%s: sum %v, want > 0 on row_par16", f.name, sum)
		}
		for _, n := range st.Nodes {
			v, s := f.value(n), f.share(n)
			if v == nil {
				if s != nil {
					t.Errorf("%s node %d: share %v without a value", f.name, n.ID, *s)
				}
				continue
			}
			if !near(s, *v/sum, 1e-12) {
				t.Errorf("%s node %d: share %s, want %v", f.name, n.ID, show(s), *v/sum)
			}
		}
		if !near(f.seg(st.Root()), 1, 1e-9) {
			t.Errorf("%s: root segment share %s, want 1", f.name, show(f.seg(st.Root())))
		}
	}
	if n := mustNode(t, st, 13); !near(n.SegmentRowsRead, *n.RowsRead, 1e-9) {
		t.Errorf("node 13 SegmentRowsRead = %s, want its own rows read", show(n.SegmentRowsRead))
	}
	// An estimated plan has no actual rows: no actual rows share.
	for _, est := range readFile(t, testcorpus.Path(t, "lab/panel1/txt_est.xml")).Statements {
		for _, n := range est.Nodes {
			if n.ActualRowsShare != nil || n.SegmentRowsShare != nil {
				t.Errorf("estimated plan statement %d node %d: actual rows share set", est.ID, n.ID)
			}
		}
	}
}

// TestSegmentRowsActualBasis: on a plan with actual rows, segment rows sum
// actual rows only, so Rows and Rows % share one basis; on an estimated plan
// they sum estimated rows.
func TestSegmentRowsActualBasis(t *testing.T) {
	st := onlyStatement(t, testcorpus.Path(t, "lab/panel1/row_par16.sqlplan"))
	var den float64
	for _, n := range st.Nodes {
		den += val(n.ActualTotalRows)
	}
	root := st.Root()
	if !near(root.SegmentRows, den, 1e-6) {
		t.Errorf("root SegmentRows = %s, want the actual rows denominator %v", show(root.SegmentRows), den)
	}
	if !near(root.SegmentRowsShare, 1, 1e-9) {
		t.Errorf("root SegmentRowsShare = %s, want 1", show(root.SegmentRowsShare))
	}
	// Node 12, a Compute Scalar without counters, adds no rows of its own.
	n12, n13 := mustNode(t, st, 12), mustNode(t, st, 13)
	if n12.ActualTotalRows != nil {
		t.Fatalf("node 12 has actual rows: not the case this test is about")
	}
	if !near(n12.SegmentRows, val(n13.SegmentRows), 1e-6) {
		t.Errorf("node 12 SegmentRows = %s, want node 13's %s", show(n12.SegmentRows), show(n13.SegmentRows))
	}
	if !near(n12.SegmentRowsShare, val(n12.SegmentRows)/den, 1e-12) {
		t.Errorf("node 12 SegmentRowsShare = %s, want SegmentRows / %v", show(n12.SegmentRowsShare), den)
	}
	for _, est := range readFile(t, testcorpus.Path(t, "lab/panel1/txt_est.xml")).Statements {
		if root := est.Root(); root != nil {
			var sum float64
			for _, n := range est.Nodes {
				sum += n.EstTotalRows
			}
			if !near(root.SegmentRows, sum, 1e-6) {
				t.Errorf("estimated statement %d: root SegmentRows = %s, want %v", est.ID, show(root.SegmentRows), sum)
			}
		}
	}
}
