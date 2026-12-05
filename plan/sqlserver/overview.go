package sqlserver

import (
	"regexp"
	"strconv"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// perThreadUsedMemory matches the per-thread UsedMemoryGrant attribute
// that relOp keeps on a node.
var perThreadUsedMemory = regexp.MustCompile(`^RunTimeCountersPerThread\[\d+\]\.UsedMemoryGrant$`)

// computeOverview fills the statement values the Overview shows and that
// are computed rather than read (spec 9.6): wait total and ratio, the
// forced plan flag, the share of the grant used, and the operators that
// take part of the grant.
func computeOverview(st *plan.Statement) {
	if len(st.Waits) > 0 {
		var total float64
		for _, w := range st.Waits {
			total += w.TimeMs
		}
		st.WaitTotalMs = &total
		if st.ElapsedMs != nil && *st.ElapsedMs > 0 {
			r := total / *st.ElapsedMs
			st.WaitRatio = &r
		}
	}
	for _, a := range st.Attributes {
		if a.Name == "QueryPlan.UsePlan" && (a.Value == "1" || a.Value == "true") {
			st.PlanForced = true
		}
	}
	if st.Type != plan.PlanEstimated {
		for n := st.Root(); n != nil; {
			if n.ActualTotalRows != nil {
				v := *n.ActualTotalRows
				st.RowsReturned = &v
				break
			}
			if len(n.Children) == 0 {
				break
			}
			n = n.Children[0]
		}
	}
	m := st.Memory
	if m != nil && m.GrantedMemory != nil && m.MaxUsedMemory != nil && *m.GrantedMemory > 0 {
		f := *m.MaxUsedMemory / *m.GrantedMemory
		m.UsedFraction = &f
	}
	for _, n := range st.Nodes {
		var op plan.MemoryOperator
		has := false
		var used float64
		threads := 0
		for _, a := range n.Attributes {
			switch {
			case a.Name == "MemoryFractions.Input":
				op.FractionInput, has = parseNum(a.Value), true
			case a.Name == "MemoryFractions.Output":
				op.FractionOutput, has = parseNum(a.Value), true
			case perThreadUsedMemory.MatchString(a.Name):
				if v := parseNum(a.Value); v != nil {
					used += *v
					threads++
				}
			}
		}
		if !has {
			continue
		}
		op.NodeID = n.ID
		if threads > 0 {
			op.UsedKB = &used
			if m != nil && m.GrantedMemory != nil && *m.GrantedMemory > 0 {
				f := used / *m.GrantedMemory
				op.UsedOfGrant = &f
			}
		}
		st.MemoryOperators = append(st.MemoryOperators, op)
	}
}

func parseNum(s string) *float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &f
}
