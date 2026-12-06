package sqlserver

import (
	"math"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// Share bases of the CPU share (spec 8.1.5).
const (
	shareBasisCPUTime    = "cpuTime"
	shareBasisSumSelfCPU = "sumSelfCpu"
	// shareBasisSumSelfCPUUnknown: the basis would be the sum of self CPU,
	// but an operator with counters has an unknown self CPU, so that sum
	// is partial: no node gets a CPU or combined share.
	shareBasisSumSelfCPUUnknown = "sumSelfCpuUnknown"
)

// costsMatch reports whether two estimated costs are equal up to the rounding
// of showplan, as extract.py 1.6.1 costs_match does: a cost lowered to the
// statement cost compares equal to it.
func costsMatch(a, b float64) bool {
	return math.Abs(a-b) <= max(1e-9, 1e-5*max(math.Abs(a), math.Abs(b)))
}

// isCapped reports whether SQL Server lowered n's subtree cost to the
// statement cost (spec 8.1.5, extract.py 1.6.1 mark_capped_costs): n has the
// statement cost and costs more than its parent. The parent test keeps the
// root out, and a node that merely equals its parent is not capped.
func isCapped(n *plan.Node, statementCost float64) bool {
	return statementCost > 0 &&
		n.Parent != nil &&
		costsMatch(n.SubtreeCost, statementCost) &&
		n.SubtreeCost > n.Parent.SubtreeCost &&
		!costsMatch(n.SubtreeCost, n.Parent.SubtreeCost)
}

// nodeRows is the rows a node returns: actual total rows when known, else
// estimated total rows (spec 8.3).
func nodeRows(n *plan.Node) float64 {
	if n.ActualTotalRows != nil {
		return *n.ActualTotalRows
	}
	return n.EstTotalRows
}

func ptr(v float64) *float64 { return &v }

// computeCosts fills the estimated own cost, data size, segment values and
// measured shares of every node, and the statement's share basis (spec 8.1.5
// and 8.3). It runs after computeRows and computeSelfTimes.
func computeCosts(st *plan.Statement) {
	// A cursor operation is read from the cursor element's attributes, so it
	// would carry the cursor's StatementSubTreeCost: its cost is that of its
	// own operator tree.
	if st.Kind == "CursorOperation" {
		st.EstimatedCost = 0
		if root := st.Root(); root != nil {
			st.EstimatedCost = root.SubtreeCost
		}
	}
	st.ShareBasis = ""
	st.UnattributedCPUShare = nil
	for _, n := range st.Nodes {
		n.ActualRowsShare, n.RowsReadShare, n.DataBytesShare = nil, nil, nil
		n.SegmentRowsShare, n.SegmentRowsRead, n.SegmentRowsReadShare, n.SegmentDataBytesShare = nil, nil, nil, nil
	}
	for _, n := range st.Nodes {
		n.OwnCost, n.CPUShare, n.IOShare, n.CombinedShare = nil, nil, nil, nil
		n.SegmentCPUMs, n.SegmentElapsedMs, n.SegmentRows, n.SegmentDataBytes, n.DataBytes = nil, nil, nil, nil, nil
		n.SegmentLogicalReads, n.SegmentCPUShare, n.SegmentIOShare, n.SegmentCombinedShare = nil, nil, nil, nil
	}

	// Own estimated cost: subtree cost minus the children's, floored at
	// zero; unknown on a capped node and on its parent, which would subtract
	// a lowered child cost (extract.py 1.6.1 self_cost_unknown).
	for _, n := range st.Nodes {
		unknown := isCapped(n, st.EstimatedCost)
		own := n.SubtreeCost
		for _, c := range n.Children {
			unknown = unknown || isCapped(c, st.EstimatedCost)
			own -= c.SubtreeCost
		}
		if !unknown {
			n.OwnCost = ptr(max(own, 0))
		}
	}

	for _, n := range st.Nodes {
		n.DataBytes = ptr(nodeRows(n) * n.AvgRowSize)
	}

	times := st.Type == plan.PlanActual
	serial := true
	for _, n := range st.Nodes {
		if n.Exchange {
			serial = false
			break
		}
	}
	if root := st.Root(); root != nil {
		segments(root, times, st.Type != plan.PlanEstimated)
	}
	// Segment elapsed, serial plans only: the segment root's contribution
	// to its parent by the rules of 8.1.2, capped at the statement elapsed.
	// In a parallel plan branches overlap and no counter gives it.
	if times && serial {
		for _, n := range st.Nodes {
			// An unknown contribution leaves the segment elapsed nil.
			per, ok := contribution(n, map[int]float64{}, elapsed)
			if !ok {
				continue
			}
			v := aggregateElapsed(per)
			if v != nil && st.ElapsedMs != nil {
				*v = min(*v, *st.ElapsedMs)
			}
			n.SegmentElapsedMs = v
		}
	}
	if times {
		computeShares(st)
	}
	if root := st.Root(); root != nil {
		sumSubtree(root, func(n *plan.Node) **float64 { return &n.LogicalReads }, func(n *plan.Node) **float64 { return &n.SegmentLogicalReads })
		// A subtree holding an operator whose self CPU is unknown has no
		// CPU or combined segment share: a partial sum is not a measure.
		sumSubtreeKnown(root, func(n *plan.Node) **float64 { return &n.CPUShare }, func(n *plan.Node) **float64 { return &n.SegmentCPUShare }, selfCPUUnknown)
		sumSubtree(root, func(n *plan.Node) **float64 { return &n.IOShare }, func(n *plan.Node) **float64 { return &n.SegmentIOShare })
		sumSubtreeKnown(root, func(n *plan.Node) **float64 { return &n.CombinedShare }, func(n *plan.Node) **float64 { return &n.SegmentCombinedShare }, selfCPUUnknown)
	}
	computeVolumeShares(st)
}

// computeVolumeShares fills the data volume shares of spec 9.7: actual
// rows, rows read and data size, each over its sum over the statement's
// operators, and their segment sums.
func computeVolumeShares(st *plan.Statement) {
	share := func(v func(*plan.Node) *float64, set func(*plan.Node, *float64)) {
		var sum float64
		for _, n := range st.Nodes {
			if p := v(n); p != nil {
				sum += *p
			}
		}
		if sum <= 0 {
			return
		}
		for _, n := range st.Nodes {
			if p := v(n); p != nil {
				set(n, ptr(*p/sum))
			}
		}
	}
	share(func(n *plan.Node) *float64 { return n.ActualTotalRows }, func(n *plan.Node, s *float64) { n.ActualRowsShare = s })
	share(func(n *plan.Node) *float64 { return n.RowsRead }, func(n *plan.Node, s *float64) { n.RowsReadShare = s })
	share(func(n *plan.Node) *float64 { return n.DataBytes }, func(n *plan.Node, s *float64) { n.DataBytesShare = s })
	if root := st.Root(); root != nil {
		sumSubtree(root, func(n *plan.Node) **float64 { return &n.ActualRowsShare }, func(n *plan.Node) **float64 { return &n.SegmentRowsShare })
		sumSubtree(root, func(n *plan.Node) **float64 { return &n.RowsRead }, func(n *plan.Node) **float64 { return &n.SegmentRowsRead })
		sumSubtree(root, func(n *plan.Node) **float64 { return &n.RowsReadShare }, func(n *plan.Node) **float64 { return &n.SegmentRowsReadShare })
		sumSubtree(root, func(n *plan.Node) **float64 { return &n.DataBytesShare }, func(n *plan.Node) **float64 { return &n.SegmentDataBytesShare })
	}
}

// sumSubtree sets the segment field of n and its descendants to the sum of
// the own field over the subtree, nil when no node of the subtree has it.
// Shares add up: every node's share has the same denominator.
func sumSubtree(n *plan.Node, own, seg func(*plan.Node) **float64) {
	sumSubtreeKnown(n, own, seg, func(*plan.Node) bool { return false })
}

// sumSubtreeKnown is sumSubtree where a node for which unknown is true makes
// the segment field of the node and of its ancestors nil. It reports whether
// the subtree of n holds such a node.
func sumSubtreeKnown(n *plan.Node, own, seg func(*plan.Node) **float64, unknown func(*plan.Node) bool) bool {
	var sum *float64
	if v := *own(n); v != nil {
		sum = ptr(*v)
	}
	unk := unknown(n)
	for _, c := range n.Children {
		if sumSubtreeKnown(c, own, seg, unknown) {
			unk = true
		}
		if v := *seg(c); v != nil {
			if sum == nil {
				sum = ptr(0)
			}
			*sum += *v
		}
	}
	if unk {
		sum = nil
	}
	*seg(n) = sum
	return unk
}

// segments fills SegmentCPUMs, SegmentRows and SegmentDataBytes of n and its
// descendants: sums over the subtree. Segment CPU is nil when no operator of
// the subtree has a self CPU (or the plan has no operator times), and nil
// when an operator of the subtree with counters has an unknown self CPU,
// which the result reports: a partial sum is not a measure. Segment rows, on a plan with actual rows, sum the actual rows of the operators
// that have them, never an estimate (a Compute Scalar without counters adds
// nothing), so they have the basis of the actual rows share; nil when no
// operator of the subtree has actual rows. On an estimated plan they sum the
// estimated rows.
func segments(n *plan.Node, times, actual bool) (cpuUnknown, rowsUnknown bool) {
	var cpu, rows *float64
	if times && n.SelfCPUMs != nil {
		cpu = ptr(*n.SelfCPUMs)
	}
	cpuUnknown = times && selfCPUUnknown(n)
	switch {
	case !actual && n.EstRowsUnknown:
		rowsUnknown = true
	case !actual:
		rows = ptr(n.EstTotalRows)
	case n.ActualTotalRows != nil:
		rows = ptr(*n.ActualTotalRows)
	case len(n.Threads) > 0:
		// Counters whose ActualRows could not be read: the segment's sum
		// would be partial.
		rowsUnknown = true
	}
	bytes := *n.DataBytes
	for _, c := range n.Children {
		cu, ru := segments(c, times, actual)
		cpuUnknown = cpuUnknown || cu
		rowsUnknown = rowsUnknown || ru
		if c.SegmentCPUMs != nil {
			if cpu == nil {
				cpu = ptr(0)
			}
			*cpu += *c.SegmentCPUMs
		}
		if c.SegmentRows != nil {
			if rows == nil {
				rows = ptr(0)
			}
			*rows += *c.SegmentRows
		}
		bytes += *c.SegmentDataBytes
	}
	if cpuUnknown {
		cpu = nil
	}
	if rowsUnknown {
		rows = nil
	}
	n.SegmentCPUMs, n.SegmentRows, n.SegmentDataBytes = cpu, rows, ptr(bytes)
	return cpuUnknown, rowsUnknown
}

// computeShares fills the measured shares of a statement with operator times
// (spec 8.1.5). CPU: self CPU over CpuTime when the statement has it and its
// counters are consistent, else over the sum of self CPU. I/O: logical reads
// over the sum of logical reads. A node with counters but no reads (an
// exchange has none) has an I/O share of 0; a node without counters has
// none. A node whose self CPU is unknown (nil) has no CPU share, never a
// measured 0 %. A zero denominator gives no share at all, never 0 %. The
// combined share is the mean of the shares the node has. On the sum of self
// CPU, an operator whose self CPU is unknown makes that sum partial (its CPU
// can be most of the statement's): no node then gets a CPU or combined
// share, and the basis says why.
func computeShares(st *plan.Statement) {
	var cpuDen, ioDen float64
	partial := false
	switch {
	case st.CPUMs != nil && !st.CountersInconsistent:
		st.ShareBasis, cpuDen = shareBasisCPUTime, *st.CPUMs
	case selfCPUUnknownIn(st):
		st.ShareBasis, partial = shareBasisSumSelfCPUUnknown, true
	default:
		st.ShareBasis = shareBasisSumSelfCPU
		for _, n := range st.Nodes {
			cpuDen += val(n.SelfCPUMs)
		}
	}
	for _, n := range st.Nodes {
		ioDen += val(n.LogicalReads)
	}
	for _, n := range st.Nodes {
		if !hasCounters(n) {
			continue
		}
		var shares []float64
		if cpuDen > 0 && n.SelfCPUMs != nil {
			n.CPUShare = ptr(*n.SelfCPUMs / cpuDen)
			shares = append(shares, *n.CPUShare)
		}
		if ioDen > 0 {
			n.IOShare = ptr(val(n.LogicalReads) / ioDen)
			shares = append(shares, *n.IOShare)
		}
		// An unknown self CPU gives no combined share: the I/O share
		// alone would be ranked next to nodes that average both.
		if len(shares) > 0 && !selfCPUUnknown(n) && !partial {
			var s float64
			for _, v := range shares {
				s += v
			}
			n.CombinedShare = ptr(s / float64(len(shares)))
		}
	}
	// The unattributed CPU row takes the rest of the CPU column, on the
	// CpuTime basis only: on the sum of self CPU there is no rest.
	if st.ShareBasis == shareBasisCPUTime && cpuDen > 0 && st.UnattributedCPUListed && st.UnattributedCPUMs != nil {
		st.UnattributedCPUShare = ptr(*st.UnattributedCPUMs / cpuDen)
	}
}

// val reads an optional value, nil counting as 0.
func val(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}
