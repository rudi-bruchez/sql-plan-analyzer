package sqlserver

import "github.com/rudi-bruchez/sql-plan-analyzer/plan"

// counterKey selects the per-thread counter a computation reads.
type counterKey int

const (
	elapsed counterKey = iota
	cpu
)

// threadValues returns the per-thread values of key for n, keyed by thread
// number. Threads without that counter are left out; a node without
// RunTimeInformation gives an empty map.
func threadValues(n *plan.Node, key counterKey) map[int]float64 {
	out := map[int]float64{}
	for _, t := range n.Threads {
		v := t.ElapsedMs
		if key == cpu {
			v = t.CPUMs
		}
		if v != nil {
			out[t.Thread] += *v
		}
	}
	return out
}

// isBatch reports whether n ran in batch mode: its actual mode, falling back
// on the estimated one when the counters do not say (spec 8.1.1).
func isBatch(n *plan.Node) bool {
	mode := n.ActualMode
	if mode == "" {
		mode = n.EstimatedMode
	}
	return mode == "Batch"
}

func hasCounters(n *plan.Node) bool { return len(n.Threads) > 0 }

func addInto(dst, src map[int]float64) {
	for t, v := range src {
		dst[t] += v
	}
}

// contribution returns what child contributes, thread by thread, to the
// operator whose own per-thread values are parentOwn (spec 8.1.2):
//   - a pass-through child (no counters) is looked through: the merged
//     contributions of its children, each capped against parentOwn, the
//     operator doing the subtraction, not the empty pass-through node;
//   - an exchange child gives its own consumer side value on t, never the
//     branch below it, capped at parentOwn on t when the parent has a value
//     on t, and left uncapped on a thread the parent lacks (a Gather Streams
//     on thread 0 above a Repartition Streams on threads 1 to n);
//   - a row mode child gives its own cumulative value;
//   - a batch child gives the sum of its contiguous batch zone: its own
//     value plus the contributions of its children by these same rules,
//     so the zone stops at exchanges and row mode operators, whose
//     contribution is added.
func contribution(child *plan.Node, parentOwn map[int]float64, key counterKey) map[int]float64 {
	out := map[int]float64{}
	switch {
	case !hasCounters(child):
		for _, c := range child.Children {
			addInto(out, contribution(c, parentOwn, key))
		}
	case child.Exchange:
		for t, v := range threadValues(child, key) {
			if p, ok := parentOwn[t]; ok {
				v = min(v, p)
			}
			out[t] = v
		}
	case isBatch(child):
		addInto(out, threadValues(child, key))
		for _, c := range child.Children {
			addInto(out, contribution(c, parentOwn, key))
		}
	default:
		addInto(out, threadValues(child, key))
	}
	return out
}

// selfPerThread returns the self values of n on each thread: own value for
// batch mode, own minus the children's contributions floored at zero for row
// mode. Exchanges and pass-through nodes are not handled here.
func selfPerThread(n *plan.Node, key counterKey) map[int]float64 {
	own := threadValues(n, key)
	if isBatch(n) {
		return own
	}
	sub := map[int]float64{}
	for _, c := range n.Children {
		addInto(sub, contribution(c, own, key))
	}
	self := map[int]float64{}
	for t, v := range own {
		self[t] = max(v-sub[t], 0)
	}
	return self
}

// aggregateElapsed is the maximum over worker threads (threads other than
// 0), or the value of thread 0 when it is the only thread with counters. It
// returns nil for an empty map.
func aggregateElapsed(per map[int]float64) *float64 {
	if len(per) == 0 {
		return nil
	}
	if len(per) == 1 {
		for _, v := range per {
			return &v
		}
	}
	var m float64
	first := true
	for t, v := range per {
		if t == 0 {
			continue
		}
		if first || v > m {
			m, first = v, false
		}
	}
	return &m
}

func sumValues(per map[int]float64) *float64 {
	if len(per) == 0 {
		return nil
	}
	var s float64
	for _, v := range per {
		s += v
	}
	return &s
}

// unexplainedWaitShare is the share of the statement elapsed above which an
// exchange wait not explained by its branch is listed as its own row of Top
// Operations and of the text output (spec 8.1.2).
const unexplainedWaitShare = 0.10

func maxValue(per map[int]float64) (float64, bool) {
	var m float64
	first := true
	for _, v := range per {
		if first || v > m {
			m, first = v, false
		}
	}
	return m, !first
}

// computeSelfTimes fills the self elapsed, self CPU and exchange fields of
// every node of an actual statement, and the statement's unattributed CPU and
// consistency flags (spec 8.1.1 and 8.1.2). On other statements every one of
// these fields is nil or false.
func computeSelfTimes(st *plan.Statement) {
	st.UnattributedCPUMs, st.CountersInconsistent, st.ArithmeticWarning = nil, false, false
	st.UnattributedCPUListed = false
	for _, n := range st.Nodes {
		n.SelfElapsedMs, n.SelfCPUMs, n.ExchangeRawElapsedMs, n.UnexplainedExchangeWaitMs = nil, nil, nil, nil
		n.ExchangeWaitListed = false
	}
	if st.Type != plan.PlanActual {
		return
	}
	serial := true
	for _, n := range st.Nodes {
		if n.Exchange {
			serial = false
			break
		}
	}
	for _, n := range st.Nodes {
		if !hasCounters(n) {
			continue
		}
		if n.Exchange {
			ownElapsed := threadValues(n, elapsed)
			if m, ok := maxValue(ownElapsed); ok {
				n.ExchangeRawElapsedMs = &m
				// Exchange wait not explained by its branch: the maximum of
				// the consumer side elapsed, each thread capped at the
				// statement elapsed when it is known, minus the maximum of
				// the child's contribution, both over threads (spec 8.1.2).
				// Without the cap a root Gather Streams reporting more than
				// the statement shows the whole statement as waiting.
				capped := m
				if st.ElapsedMs != nil {
					capped = min(m, *st.ElapsedMs)
				}
				sub := map[int]float64{}
				for _, c := range n.Children {
					addInto(sub, contribution(c, ownElapsed, elapsed))
				}
				if cm, ok := maxValue(sub); ok && capped-cm > 0 {
					w := capped - cm
					n.UnexplainedExchangeWaitMs = &w
					n.ExchangeWaitListed = st.ElapsedMs != nil && *st.ElapsedMs > 0 && w > unexplainedWaitShare**st.ElapsedMs
				}
			}
			n.SelfCPUMs = sumValues(threadValues(n, cpu))
			continue
		}
		n.SelfElapsedMs = aggregateElapsed(selfPerThread(n, elapsed))
		n.SelfCPUMs = sumValues(selfPerThread(n, cpu))
	}

	// Rounding tolerance: 1 ms per operator of the statement.
	tol := float64(len(st.Nodes))
	for _, n := range st.Nodes {
		if st.CPUMs != nil {
			if s := sumValues(threadValues(n, cpu)); s != nil && *s > *st.CPUMs+tol {
				st.CountersInconsistent = true
			}
		}
		if serial && st.ElapsedMs != nil {
			if m, ok := maxValue(threadValues(n, elapsed)); ok && m > *st.ElapsedMs+tol {
				st.CountersInconsistent = true
			}
		}
	}
	if st.CountersInconsistent {
		return
	}
	if st.CPUMs != nil {
		var sum float64
		for _, n := range st.Nodes {
			if n.SelfCPUMs != nil {
				sum += *n.SelfCPUMs
			}
		}
		u := *st.CPUMs - sum
		st.UnattributedCPUMs = &u
		st.UnattributedCPUListed = u >= 0
		if u < -tol {
			st.ArithmeticWarning = true
		}
	}
	if serial && st.ElapsedMs != nil {
		var sum float64
		for _, n := range st.Nodes {
			if n.SelfElapsedMs != nil {
				sum += *n.SelfElapsedMs
			}
		}
		if sum > *st.ElapsedMs+tol {
			st.ArithmeticWarning = true
		}
	}
}
