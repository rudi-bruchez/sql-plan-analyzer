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
// LowSampling when SamplingPercent is under StatsLowSamplingPercent.
func MarkStatistics(st *plan.Statement, now time.Time) {
	for i := range st.StatsUsage {
		s := &st.StatsUsage[i]
		if t, ok := statsDate(s.LastUpdate); ok {
			s.Old = now.Sub(t) > StatsOldAfter
		}
		s.LowSampling = s.SamplingPercent != nil && *s.SamplingPercent < StatsLowSamplingPercent
		var card float64
		for _, n := range st.Nodes {
			if s.Table != "" && (n.Object == s.Table || strings.HasSuffix(n.Object, "."+s.Table)) && n.TableCardinality > card {
				card = n.TableCardinality
			}
		}
		s.HighModifications = s.ModificationCount != nil && card > 0 &&
			*s.ModificationCount >= max(StatsModificationMin, StatsModificationFraction*card)
	}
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
