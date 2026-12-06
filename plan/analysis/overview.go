package analysis

import (
	"strings"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// Annotate sets the statement's Overview decisions that need a threshold
// (spec 9.6): the statistics highlights, judged against now (the load time
// of the plan), and the non-default SET options.
func Annotate(st *plan.Statement, now time.Time) {
	MarkStatistics(st, now)
	MarkSetOptions(st)
}

// statsDate reads a StatisticsInfo LastUpdate (no time zone in showplan;
// read as UTC, an hour's error being nothing against a month).
func statsDate(s string) (time.Time, bool) {
	for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// MarkStatistics flags each statistics row: Old when LastUpdate is more
// than StatsOldAfter before now; HighModifications when ModificationCount
// reaches max(StatsModificationMin, StatsModificationFraction x the
// TableCardinality of an operator reading that table), the largest one
// when several do, no flag when no operator gives the cardinality;
// LowSampling when SamplingPercent is under StatsLowSamplingPercent. An
// operator reads the row's table when its Object is the row's name or ends
// with "." and the name.
//
// The rows' names go into a trie of reversed names, and each operator's
// Object is walked from its end down it once: a name ending at the
// Object's start or just after one of its dots is read by the operator. The
// pass costs the total length of the names and Objects, where comparing
// every row with every operator was quadratic.
func MarkStatistics(st *plan.Statement, now time.Time) {
	if len(st.StatsUsage) == 0 {
		return
	}
	var root statsTrie
	ends := make([]*statsTrie, len(st.StatsUsage))
	for i, s := range st.StatsUsage {
		if s.Table != "" {
			ends[i] = root.insert(s.Table)
		}
	}
	for _, n := range st.Nodes {
		if n.TableCardinality <= 0 {
			continue
		}
		o := n.Object
		cur := &root
		for i := len(o) - 1; i >= 0 && cur != nil; i-- {
			cur = cur.child(o[i])
			if cur != nil && cur.name && (i == 0 || o[i-1] == '.') {
				cur.card = max(cur.card, n.TableCardinality)
			}
		}
	}
	for i := range st.StatsUsage {
		s := &st.StatsUsage[i]
		if t, ok := statsDate(s.LastUpdate); ok {
			s.Old = now.Sub(t) > StatsOldAfter
		}
		s.LowSampling = s.SamplingPercent != nil && *s.SamplingPercent < StatsLowSamplingPercent
		var card float64
		if ends[i] != nil {
			card = ends[i].card
		}
		s.HighModifications = s.ModificationCount != nil && card > 0 &&
			*s.ModificationCount >= max(StatsModificationMin, StatsModificationFraction*card)
	}
}

// statsTrie is a node of the trie of reversed statistics table names. Its
// children are a small slice: most nodes have one, and a map per byte of
// name would cost several times the memory.
type statsTrie struct {
	kids []statsTrieKid
	// name is set where a name ends; card is then the largest
	// TableCardinality of an operator reading it.
	name bool
	card float64
}

type statsTrieKid struct {
	b    byte
	node *statsTrie
}

func (t *statsTrie) child(b byte) *statsTrie {
	for _, k := range t.kids {
		if k.b == b {
			return k.node
		}
	}
	return nil
}

// insert adds name, read from its end, and returns the node where it ends.
func (t *statsTrie) insert(name string) *statsTrie {
	cur := t
	for i := len(name) - 1; i >= 0; i-- {
		next := cur.child(name[i])
		if next == nil {
			next = &statsTrie{}
			cur.kids = append(cur.kids, statsTrieKid{name[i], next})
		}
		cur = next
	}
	cur.name = true
	return cur
}

// MarkSetOptions lists the SET options (attributes SetOptions.<option>)
// whose value differs from SetOptionDefaults.
func MarkSetOptions(st *plan.Statement) {
	st.NonDefaultSetOptions = []string{}
	for _, a := range st.Attributes {
		opt, ok := strings.CutPrefix(a.Name, "SetOptions.")
		if !ok {
			continue
		}
		if def, known := SetOptionDefaults[opt]; known && !strings.EqualFold(def, a.Value) {
			st.NonDefaultSetOptions = append(st.NonDefaultSetOptions, opt)
		}
	}
}
