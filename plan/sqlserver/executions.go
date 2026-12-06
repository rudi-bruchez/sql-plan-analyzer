package sqlserver

import "github.com/rudi-bruchez/sql-plan-analyzer/plan"

// computeRows fills the row, execution and estimate fields of every node of
// a statement (spec 8.1.3).
//
// Estimated executions are 1 + EstimateRebinds + EstimateRewinds: showplan
// has no EstimateExecutions on the builds of the corpus, and SSMS shows that
// sum as "Estimated Number of Executions" (extract.py Node.__init__, est_exec).
//
// Logical executions are decided by the operator's position, not by the
// pattern of its counters (extract.py logical_executions): in a serial
// statement, the ActualExecutions of thread 0; in a parallel one, the sum
// over threads when threadLocal says each thread runs whole executions, the
// maximum otherwise, since threads then share each execution.
func computeRows(st *plan.Statement) {
	serial := true
	for _, n := range st.Nodes {
		if n.Exchange {
			serial = false
			break
		}
	}
	for _, n := range st.Nodes {
		n.EstExecutions = 1 + n.EstRebinds + n.EstRewinds
		n.EstTotalRows = n.EstRows * n.EstExecutions
		n.ActualTotalRows, n.Executions, n.ActualRowsPerExecution, n.ErrorFactor = nil, nil, nil, nil
		n.NotExecuted = false
		if len(n.Threads) == 0 {
			continue
		}
		var rows float64
		rowsKnown := true
		for _, t := range n.Threads {
			rows += t.Rows
			rowsKnown = rowsKnown && !t.RowsUnknown
		}
		execs := logicalExecutions(n, serial)
		n.Executions = &execs
		// A thread whose ActualRows cannot be read leaves the node without
		// actual rows: a sum without it would be a partial value labeled
		// measured.
		if rowsKnown {
			n.ActualTotalRows = &rows
		}
		if execs == 0 {
			n.NotExecuted = true
			continue
		}
		if !rowsKnown {
			continue
		}
		perExec := rows / execs
		n.ActualRowsPerExecution = &perExec
		// The error factor compares rows per execution with EstimateRows,
		// actual over estimated. Comparing totals would report 16x on
		// nl_spool_dop16 node 5, whose single estimated execution is
		// replicated on each thread by the lazy spool. The execution count
		// error (Executions against EstExecutions) is kept apart. Both
		// sides are floored at 1 row per execution: an executed operator
		// that returned 0 rows against an estimate of 1,000,000 shows a
		// 1,000,000x overestimate instead of no factor at all, and an inner
		// side estimated at 0.3 rows per execution that returned 0.3 is
		// exact, not a 3.3x underestimate.
		if n.EstRows != 0 && !n.EstRowsUnknown {
			f := max(perExec, 1) / max(n.EstRows, 1)
			n.ErrorFactor = &f
		}
	}
}

// logicalExecutions returns how many times n ran as a whole, the unit
// EstimateRows is per (extract.py logical_executions).
//
// A serial statement whose node has no thread 0 (never seen in testdata)
// falls through to the maximum over its threads.
func logicalExecutions(n *plan.Node, serial bool) float64 {
	if serial {
		for _, t := range n.Threads {
			if t.Thread == 0 {
				return t.Executions
			}
		}
	}
	var sum, max float64
	for i, t := range n.Threads {
		sum += t.Executions
		if i == 0 || t.Executions > max {
			max = t.Executions
		}
	}
	if !serial && threadLocal(n) {
		return sum
	}
	return max
}

// threadLocal reports whether each thread runs whole executions of n by
// itself: n is on the inner side of a Nested Loops, or the third input of an
// Adaptive Join (extract.py rebinds_child), with no exchange between n and
// that join (extract.py Node.__init__: a child is thread_local when
// rebinds_child, or when its parent is thread_local and not an exchange,
// since an exchange starts a new set of threads). Unlike extract.py, an
// exchange is never thread-local itself, even directly on the inner side of
// a Nested Loops (spec 8.1.3, corpus batch_hash_table_build: one outer row,
// 1 execution on each of 12 threads, one real execution).
func threadLocal(n *plan.Node) bool {
	if n.Exchange {
		return false
	}
	for cur := n; cur.Parent != nil; cur = cur.Parent {
		p := cur.Parent
		if rebindsChild(p.PhysicalOp, childIndex(p, cur)) {
			return true
		}
		if p.Exchange {
			return false
		}
	}
	return false
}

// rebindsChild reports whether input index of an operator is opened again
// for every outer row (extract.py rebinds_child): the inner input of Nested
// Loops, and the third input of an Adaptive Join.
func rebindsChild(physicalOp string, index int) bool {
	switch physicalOp {
	case "Nested Loops":
		return index >= 1
	case "Adaptive Join":
		return index >= 2
	}
	return false
}

func childIndex(p, c *plan.Node) int {
	for i, k := range p.Children {
		if k == c {
			return i
		}
	}
	return -1
}
