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

// lacksValue reports whether one of n's own threads has no value for key.
// Only n's own thread list is read: an exchange and the branch below it run
// on different threads by design (spec 8.1.1).
func lacksValue(n *plan.Node, key counterKey) bool {
	for _, t := range n.Threads {
		v := t.ElapsedMs
		if key == cpu {
			v = t.CPUMs
		}
		if v == nil {
			return true
		}
	}
	return false
}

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
//
// The second result is false when the contribution is unknown: an operator
// it would add has counters but one of its own threads lacks the value for
// key. Subtracting what is there would show the missing part as the
// parent's own time.
func contribution(child *plan.Node, parentOwn map[int]float64, key counterKey) (map[int]float64, bool) {
	out := map[int]float64{}
	switch {
	case !hasCounters(child):
		for _, c := range child.Children {
			v, ok := contribution(c, parentOwn, key)
			if !ok {
				return nil, false
			}
			addInto(out, v)
		}
	case lacksValue(child, key):
		return nil, false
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
			v, ok := contribution(c, parentOwn, key)
			if !ok {
				return nil, false
			}
			addInto(out, v)
		}
	default:
		addInto(out, threadValues(child, key))
	}
	return out, true
}

// selfPerThread returns the self values of n on each thread: own value for
// batch mode, own minus the children's contributions floored at zero for row
// mode. Exchanges and pass-through nodes are not handled here. The second
// result is false when the self values are unknown: n lacks the value on one
// of its own threads, or a child's contribution is unknown.
func selfPerThread(n *plan.Node, key counterKey) (map[int]float64, bool) {
	if lacksValue(n, key) {
		return nil, false
	}
	own := threadValues(n, key)
	if isBatch(n) {
		return own, true
	}
	sub := map[int]float64{}
	for _, c := range n.Children {
		v, ok := contribution(c, own, key)
		if !ok {
			return nil, false
		}
		addInto(sub, v)
	}
	self := map[int]float64{}
	for t, v := range own {
		self[t] = max(v-sub[t], 0)
	}
	return self, true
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

// selfCPUUnknown reports whether n has counters but no self CPU: its own
// threads or a child's contribution lack the CPU value.
func selfCPUUnknown(n *plan.Node) bool { return hasCounters(n) && n.SelfCPUMs == nil }

func selfCPUUnknownIn(st *plan.Statement) bool {
	for _, n := range st.Nodes {
		if selfCPUUnknown(n) {
			return true
		}
	}
	return false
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
			// An exchange lacking the elapsed time on one of its own
			// threads has neither a raw elapsed nor a wait: the maximum of
			// the values present would pass for the whole.
			ownElapsed := threadValues(n, elapsed)
			if m, ok := maxValue(ownElapsed); ok && !lacksValue(n, elapsed) {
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
				// Unknown when its branch lacks the elapsed time on one
				// of its own threads.
				known := true
				sub := map[int]float64{}
				for _, c := range n.Children {
					v, ok := contribution(c, ownElapsed, elapsed)
					if !ok {
						known = false
						break
					}
					addInto(sub, v)
				}
				if cm, ok := maxValue(sub); known && ok && capped-cm > 0 {
					w := capped - cm
					n.UnexplainedExchangeWaitMs = &w
					n.ExchangeWaitListed = st.ElapsedMs != nil && *st.ElapsedMs > 0 && w > unexplainedWaitShare**st.ElapsedMs
				}
			}
			if !lacksValue(n, cpu) {
				n.SelfCPUMs = sumValues(threadValues(n, cpu))
			}
			continue
		}
		if per, ok := selfPerThread(n, elapsed); ok {
			n.SelfElapsedMs = aggregateElapsed(per)
		}
		if per, ok := selfPerThread(n, cpu); ok {
			n.SelfCPUMs = sumValues(per)
		}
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
	// The unattributed CPU is unknown when an operator with counters has an
	// unknown self CPU: CpuTime minus a partial sum would show that
	// operator's CPU as reported by none.
	if st.CPUMs != nil && !selfCPUUnknownIn(st) {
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
