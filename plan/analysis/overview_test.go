package analysis

import (
	"slices"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

func fp(v float64) *float64 { return &v }

// TestMarkStatisticsBounds: the three highlights at their thresholds.
func TestMarkStatisticsBounds(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	day := func(d int) string {
		return now.Add(-time.Duration(d) * 24 * time.Hour).Format("2006-01-02T15:04:05.99")
	}
	st := plan.NewStatement()
	small := plan.NewNode()
	small.Object, small.TableCardinality = "[db].[dbo].[Small]", 2000
	big := plan.NewNode()
	big.Object, big.TableCardinality = "[db].[dbo].[Big]", 10000
	st.Nodes = []*plan.Node{small, big}
	st.StatsUsage = []plan.StatsUsage{
		{Table: "[dbo].[Small]", LastUpdate: day(29), ModificationCount: fp(499), SamplingPercent: fp(10)},
		{Table: "[dbo].[Small]", LastUpdate: day(31), ModificationCount: fp(500), SamplingPercent: fp(9.9)},
		{Table: "[dbo].[Big]", LastUpdate: "", ModificationCount: fp(1999)},
		{Table: "[dbo].[Big]", ModificationCount: fp(2000)},
		{Table: "[dbo].[NotRead]", ModificationCount: fp(1e9)},
	}
	MarkStatistics(st, now)
	type flags struct{ old, mods, low bool }
	want := []flags{{false, false, false}, {true, true, true}, {false, false, false}, {false, true, false}, {false, false, false}}
	for i, s := range st.StatsUsage {
		if got := (flags{s.Old, s.HighModifications, s.LowSampling}); got != want[i] {
			t.Errorf("row %d: old %v, high modifications %v, low sampling %v; want %+v", i, got.old, got.mods, got.low, want[i])
		}
	}
}

// TestMarkStatisticsPlan: compute_scalar_pass_through, statistics of
// 20 October 2026: [nix_activite_inscription] sampled at 2.88 % is low;
// all are old on 5 December 2026 and none on 1 November; no modification.
func TestMarkStatisticsPlan(t *testing.T) {
	st := read(t, testcorpus.Find(t, "compute_scalar_pass_through.sqlplan")).Statements[0]
	MarkStatistics(st, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	for i, s := range st.StatsUsage {
		if !s.Old || s.HighModifications || s.LowSampling != (i == 0) {
			t.Errorf("%s: old %v, high modifications %v, low sampling %v", s.Name, s.Old, s.HighModifications, s.LowSampling)
		}
	}
	MarkStatistics(st, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	for _, s := range st.StatsUsage {
		if s.Old {
			t.Errorf("%s old on 1 November", s.Name)
		}
	}
}

// TestMarkSetOptions: ANSI_NULLS off is listed, ARITHABORT is never judged.
func TestMarkSetOptions(t *testing.T) {
	st := plan.NewStatement()
	for k, v := range map[string]string{"ANSI_NULLS": "false", "ARITHABORT": "true", "QUOTED_IDENTIFIER": "true", "NUMERIC_ROUNDABORT": "false"} {
		st.Attributes = append(st.Attributes, plan.Attribute{Name: "SetOptions." + k, Value: v})
	}
	MarkSetOptions(st)
	if !slices.Equal(st.NonDefaultSetOptions, []string{"ANSI_NULLS"}) {
		t.Errorf("non-default %v, want [ANSI_NULLS]", st.NonDefaultSetOptions)
	}
}
