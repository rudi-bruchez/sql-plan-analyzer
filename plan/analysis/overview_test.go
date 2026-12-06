package analysis

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testcorpus"
	"github.com/rudi-bruchez/sql-plan-analyzer/internal/testplans"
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

// markStatisticsOld is the 1.0 MarkStatistics, a frozen 1.0 oracle: every
// statistics row compared with every node. Not to be edited to follow the
// new code.
func markStatisticsOld(st *plan.Statement, now time.Time) {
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

// statsStatement gives a statement of nodes reading object(i) with
// cardinality i+1 and rows statistics rows naming table(j), each with a
// modification count that the cardinality of a match makes high or not.
func statsStatement(nodes, rows int, object, table func(int) string) *plan.Statement {
	st := plan.NewStatement()
	for i := 0; i < nodes; i++ {
		n := plan.NewNode()
		n.Object, n.TableCardinality = object(i), float64(i+1)*1000
		st.Nodes = append(st.Nodes, n)
	}
	for j := 0; j < rows; j++ {
		st.StatsUsage = append(st.StatsUsage, plan.StatsUsage{Table: table(j), ModificationCount: fp(float64(j) * 300)})
	}
	return st
}

// TestHarmMarkStatisticsManyRows: 15,000 nodes and 35,000 statistics rows,
// with plain and with ten-part dotted names; 1.0 compared each row with
// each node (13 s). A hand-built statement and the corpus get the flags of
// the 1.0 loop.
func TestHarmMarkStatisticsManyRows(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	plain := statsStatement(15000, 35000,
		func(i int) string { return fmt.Sprintf("[db].[dbo].[T%d]", i) },
		func(j int) string { return fmt.Sprintf("[dbo].[T%d]", j%15000) })
	testplans.WithinTime(t, 2*time.Second, func() { MarkStatistics(plain, now) })
	if !plain.StatsUsage[14999].HighModifications {
		t.Errorf("row 14999 not flagged: its table is read with a cardinality of 15,000,000")
	}
	dotted := statsStatement(15000, 35000,
		func(i int) string { return fmt.Sprintf("[db].[s].[a.b.c.d.e.f.g.T%d]", i) },
		func(j int) string { return fmt.Sprintf("g.T%d]", j%15000) })
	testplans.WithinTime(t, 2*time.Second, func() { MarkStatistics(dotted, now) })
	if !dotted.StatsUsage[14999].HighModifications {
		t.Errorf("dotted row 14999 not flagged")
	}

	same := func(name string, build func() *plan.Statement) {
		t.Helper()
		a, b := build(), build()
		MarkStatistics(a, now)
		markStatisticsOld(b, now)
		if !reflect.DeepEqual(a.StatsUsage, b.StatsUsage) {
			t.Errorf("%s: flags %+v, 1.0 gives %+v", name, a.StatsUsage, b.StatsUsage)
		}
	}
	same("hand-built", func() *plan.Statement {
		st := plan.NewStatement()
		for _, o := range []struct {
			obj  string
			card float64
		}{{"[db].[dbo].[X]", 1000}, {"[db].[dbo].[X]", 4000}, {"[Y]", 500000}, {"[db].[dbo].[Z]", 0}, {"", 7000}} {
			n := plan.NewNode()
			n.Object, n.TableCardinality = o.obj, o.card
			st.Nodes = append(st.Nodes, n)
		}
		for _, r := range []string{"[dbo].[X]", "[Y]", "[db].[dbo].[X]", "X]", "dbo].[X]", "[Z]", "", "[W]"} {
			st.StatsUsage = append(st.StatsUsage, plan.StatsUsage{Table: r, ModificationCount: fp(2000)})
		}
		return st
	})
	for _, f := range testcorpus.Files(t) {
		a, b := read(t, f), read(t, f)
		for i := range a.Statements {
			MarkStatistics(a.Statements[i], now)
			markStatisticsOld(b.Statements[i], now)
			if !reflect.DeepEqual(a.Statements[i].StatsUsage, b.Statements[i].StatsUsage) {
				t.Errorf("%s statement %d: flags differ from 1.0", f, i)
			}
		}
	}
}
