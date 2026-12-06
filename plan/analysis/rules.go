// Package analysis runs the analysis rules of spec section 10 on a computed
// statement. It imports only the standard library and package plan.
package analysis

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// Rule ids, one per bullet of spec 10 (SQL Server set).
const (
	RulePlanWarning     = "plan-warning"
	RuleEstimateError   = "estimate-error"
	RuleFixedGuess      = "fixed-guess"
	RuleLookupMany      = "lookup-many"
	RuleResidualScan    = "residual-scan"
	RuleLateFilter      = "late-filter"
	RuleNLInnerMany     = "nl-inner-many"
	RuleEagerIndexSpool = "eager-index-spool"
	RuleParallelSkew    = "parallel-skew"
	RuleMemoryGrant     = "memory-grant"
	RuleScalarUDF       = "scalar-udf"
	RuleParamMismatch   = "param-mismatch"
	RuleRowGoal         = "row-goal"
	RuleSerialPlan      = "serial-plan"
)

type rule func(st *plan.Statement) []plan.Finding

var rules = []rule{
	planWarnings, estimateError, fixedGuess, lookupMany, residualScan, lateFilter,
	nlInnerMany, eagerIndexSpool, parallelSkew, memoryGrant, scalarUDF,
	paramMismatch, rowGoal, serialPlan,
}

// Run returns the findings of every rule on st, by severity (critical
// first), then node id (the statement, -1, before its nodes), then rule id.
// It never returns nil.
func Run(st *plan.Statement) []plan.Finding {
	out := []plan.Finding{}
	if st == nil {
		return out
	}
	for _, r := range rules {
		out = append(out, r(st)...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ra, rb := severityRank(a.Severity), severityRank(b.Severity); ra != rb {
			return ra < rb
		}
		if a.NodeID != b.NodeID {
			return a.NodeID < b.NodeID
		}
		return a.RuleID < b.RuleID
	})
	return out
}

func severityRank(s plan.Severity) int {
	switch s {
	case plan.SeverityCritical:
		return 0
	case plan.SeverityWarning:
		return 1
	}
	return 2
}

func finding(id string, sev plan.Severity, nodeID int, msg, expl string) plan.Finding {
	return plan.Finding{RuleID: id, Severity: sev, NodeID: nodeID, Message: msg, Explanation: expl}
}

// count formats a row or execution count.
func count(v float64) string {
	if v >= 1 || v == 0 {
		return withCommas(math.Round(v))
	}
	return fmt.Sprintf("%.2g", v)
}

func withCommas(v float64) string {
	s := fmt.Sprintf("%.0f", math.Abs(v))
	var b strings.Builder
	if v < 0 {
		b.WriteByte('-')
	}
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func measured(st *plan.Statement) bool { return st.Type != plan.PlanEstimated }

// inputRows returns the rows an operator receives from its first child:
// actual total rows on an actual plan, estimated total rows otherwise, and
// whether they are actual.
func inputRows(st *plan.Statement, n *plan.Node) (float64, bool, bool) {
	if len(n.Children) == 0 {
		return 0, false, false
	}
	return rowsOf(st, n.Children[0])
}

// rowsOf returns a node's total rows: actual when the plan has them, else
// estimated. ok is false for a node of an actual plan without counters.
func rowsOf(st *plan.Statement, n *plan.Node) (rows float64, actual, ok bool) {
	if measured(st) {
		if n.ActualTotalRows == nil {
			return 0, true, false
		}
		return *n.ActualTotalRows, true, true
	}
	if n.EstRowsUnknown {
		return 0, false, false
	}
	return n.EstTotalRows, false, true
}

// executionsOf returns a node's executions: actual when the plan has them,
// else 1 + EstimateRebinds + EstimateRewinds (spec 10, nested loops).
func executionsOf(st *plan.Statement, n *plan.Node) (float64, bool, bool) {
	if measured(st) {
		if n.Executions == nil {
			return 0, true, false
		}
		return *n.Executions, true, true
	}
	return n.EstExecutions, false, true
}

func kind(actual bool) string {
	if actual {
		return "actual"
	}
	return "estimated"
}

// matters reports whether a node's self time, rows or reads are large enough
// for an estimate error on it to be worth reporting (spec 10). Self time is
// read only on a plan with operator times whose counters are consistent;
// a plan without operator times falls back on rows (spec 8.1.6).
func matters(st *plan.Statement, n *plan.Node) bool {
	if st.Type == plan.PlanActual && !st.CountersInconsistent && n.SelfElapsedMs != nil && *n.SelfElapsedMs >= MatterSelfElapsedMs {
		return true
	}
	if n.LogicalReads != nil && *n.LogicalReads >= MatterLogicalReads {
		return true
	}
	actual := 0.0
	if n.ActualTotalRows != nil {
		actual = *n.ActualTotalRows
	}
	return math.Max(actual, n.EstTotalRows) >= MatterRows
}

// planWarnings reports every warning SQL Server wrote, on the statement and
// on its operators.
func planWarnings(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	add := func(w plan.Warning) {
		// An attribute warning written as false or 0 is no warning
		// (NoJoinPredicate="false"). An element warning's message lists its
		// attributes and may end in a zero counter; it is always kept.
		if w.Message == w.Kind+"=false" || w.Message == w.Kind+"=0" {
			return
		}
		sev, title, expl := warningText(w.Kind)
		msg := title
		if w.Message != "" && w.Message != w.Kind+"="+"true" && w.Message != w.Kind+"=1" {
			msg += ": " + w.Message
		}
		out = append(out, finding(RulePlanWarning, sev, w.NodeID, msg, expl))
	}
	for _, w := range st.Warnings {
		add(w)
	}
	for _, n := range st.Nodes {
		for _, w := range n.Warnings {
			add(w)
		}
	}
	return out
}

// IsSpill reports whether a warning kind is a spill to tempdb.
func IsSpill(kind string) bool {
	switch kind {
	case "SpillToTempDb", "SortSpillDetails", "HashSpillDetails", "ExchangeSpillDetails":
		return true
	}
	return false
}

func warningText(kind string) (plan.Severity, string, string) {
	if IsSpill(kind) {
		return plan.SeverityWarning, "Spill to tempdb (" + kind + ")",
			"The operator ran out of the memory it was granted and wrote rows to tempdb. The level and the pages written tell how much; a spill usually follows an underestimate of rows or row size."
	}
	switch kind {
	case "PlanAffectingConvert":
		return plan.SeverityWarning, "Conversion affecting the plan",
			"A conversion on a column can prevent a seek or blur the cardinality estimate. Check the data types compared on each side."
	case "NoJoinPredicate":
		return plan.SeverityInfo, "No join predicate (frequently benign)",
			"SQL Server joins two inputs without a predicate. This is often benign (a one-row input, a predicate moved elsewhere by the optimizer), but can be a missing join condition."
	case "ColumnsWithNoStatistics":
		return plan.SeverityWarning, "Columns without statistics",
			"The optimizer had no statistics on some columns and guessed their selectivity. Check whether automatic creation of statistics is off."
	case "UnmatchedIndexes":
		return plan.SeverityInfo, "Unmatched indexes",
			"A filtered index could not be used because the query is parameterized; the optimizer could not prove the filter matches."
	case "MemoryGrantWarning":
		return plan.SeverityWarning, "Memory grant warning",
			"SQL Server reports the grant as excessive, insufficient or late, as written in the warning."
	case "Wait":
		return plan.SeverityWarning, "Plan-affecting wait",
			"The query waited during execution on a resource the plan depends on (for example a memory grant)."
	}
	return plan.SeverityInfo, kind, "A warning written by SQL Server in the plan."
}

// estimateError reports operators whose actual rows per execution are off
// the estimate by EstimateErrorFactor or more, either way (spec 8.1.3).
func estimateError(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	if !measured(st) {
		return out
	}
	for _, n := range st.Nodes {
		if n.ErrorFactor == nil || n.Exchange || !matters(st, n) {
			continue
		}
		f := *n.ErrorFactor
		var dir string
		switch {
		case f >= EstimateErrorFactor:
			dir = "underestimated"
		case f <= 1.0/EstimateErrorFactor:
			dir = "overestimated"
			f = 1 / f
		default:
			continue
		}
		per := 0.0
		if n.ActualRowsPerExecution != nil {
			per = *n.ActualRowsPerExecution
		}
		msg := fmt.Sprintf("Rows %s %sx: estimated %s per execution, actual %s", dir, withCommas(f), count(n.EstRows), count(per))
		out = append(out, finding(RuleEstimateError, plan.SeverityWarning, n.ID, msg,
			"The estimate drives the choice of join, the memory grant and the order of the plan. Look at the statistics on the columns this operator filters or joins on, and at what feeds it."))
	}
	return out
}

// fixedGuess reports estimates whose selectivity against the table falls in
// one of the fixed-guess bands of extract.py (CEGuessBands). The finding
// names the fingerprint, never the guess.
func fixedGuess(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	for _, n := range st.Nodes {
		if n.EstRowsUnknown || n.TableCardinality < FixedGuessMinCardinality || !hasFilteringPredicate(n) {
			continue
		}
		sel := n.EstRows / n.TableCardinality
		for _, b := range CEGuessBands {
			if sel >= b[0] && sel <= b[1] {
				msg := fmt.Sprintf("Estimate is %.1f%% of the table's %s rows, a fixed-guess fingerprint", sel*100, count(n.TableCardinality))
				out = append(out, finding(RuleFixedGuess, plan.SeverityInfo, n.ID, msg,
					"The estimated rows fall in a band of selectivity the optimizer uses when it has nothing better to go on (a local variable, a function on a column, missing statistics). This is a fingerprint, not a proof: check whether statistics could be used for this predicate."))
				break
			}
		}
	}
	return out
}

func hasFilteringPredicate(n *plan.Node) bool {
	for _, p := range n.Predicates {
		if p.Kind == "seek" || p.Kind == "residual" {
			return true
		}
	}
	return false
}

// lookupMany reports key and RID lookups run LookupManyExecutions times or more.
func lookupMany(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	for _, n := range st.Nodes {
		if !n.Lookup && n.PhysicalOp != "RID Lookup" {
			continue
		}
		ex, actual, ok := executionsOf(st, n)
		if !ok || ex < LookupManyExecutions {
			continue
		}
		msg := fmt.Sprintf("Lookup run %s times (%s)", count(ex), kind(actual))
		out = append(out, finding(RuleLookupMany, plan.SeverityWarning, n.ID, msg,
			"Each execution reads the base table for one row, at least one random page read. An index that covers the columns this lookup fetches would avoid it, or a scan may read less."))
	}
	return out
}

// residualScan reports scans whose residual predicate discards most of the
// rows read. Only plans with operator times have ActualRowsRead (spec 10).
func residualScan(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	for _, n := range st.Nodes {
		if !strings.Contains(n.PhysicalOp, "Scan") || n.RowsRead == nil || n.ActualTotalRows == nil || !hasResidual(n) {
			continue
		}
		read, kept := *n.RowsRead, *n.ActualTotalRows
		if read < DiscardMinRows || kept > read*(1-DiscardFraction) {
			continue
		}
		msg := fmt.Sprintf("Scan read %s rows and returned %s", count(read), count(kept))
		out = append(out, finding(RuleResidualScan, plan.SeverityWarning, n.ID, msg,
			"The predicate is applied to every row read and discards most of them. An index whose keys match the predicate would read only the rows returned."))
	}
	return out
}

func hasResidual(n *plan.Node) bool {
	for _, p := range n.Predicates {
		if p.Kind == "residual" {
			return true
		}
	}
	return false
}

// lateFilter reports Filter operators that discard most of their input rows
// above other operators than a single read: rows were carried through the
// plan to be dropped at the end.
func lateFilter(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	for _, n := range st.Nodes {
		if n.PhysicalOp != "Filter" || len(n.Children) == 0 || len(n.Children[0].Children) == 0 {
			continue
		}
		in, actual, ok := inputRows(st, n)
		out1, _, ok2 := rowsOf(st, n)
		if !ok || !ok2 || in < DiscardMinRows || out1 > in*(1-DiscardFraction) {
			continue
		}
		msg := fmt.Sprintf("Filter keeps %s of %s rows (%s)", count(out1), count(in), kind(actual))
		out = append(out, finding(RuleLateFilter, plan.SeverityWarning, n.ID, msg,
			"Rows are produced by the operators below and then discarded here. A predicate the optimizer could push down (sargable, without a function on the column) would remove them earlier."))
	}
	return out
}

// nlInnerMany reports nested loops whose inner side runs many times: actual
// executions on an actual plan, 1 + EstimateRebinds + EstimateRewinds on an
// estimated plan (spec 10).
func nlInnerMany(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	for _, n := range st.Nodes {
		if n.PhysicalOp != "Nested Loops" || len(n.Children) < 2 {
			continue
		}
		ex, actual, ok := executionsOf(st, n.Children[1])
		if !ok || ex < NLInnerManyExecutions {
			continue
		}
		msg := fmt.Sprintf("Inner side runs %s times (%s)", count(ex), kind(actual))
		out = append(out, finding(RuleNLInnerMany, plan.SeverityWarning, n.ID, msg,
			"The inner side is executed once per outer row. With this many rows a hash or merge join often costs less; check the estimate of the outer side, which decided the join."))
	}
	return out
}

// eagerIndexSpool reports eager index spools. Eager table spools are not
// reported (Halloween protection, spec 10).
func eagerIndexSpool(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	for _, n := range st.Nodes {
		if n.PhysicalOp == "Index Spool" && strings.Contains(n.LogicalOp, "Eager") {
			out = append(out, finding(RuleEagerIndexSpool, plan.SeverityWarning, n.ID, "Eager index spool: the optimizer built an index for this query",
				"The spool reads its input and builds a temporary index on it in tempdb, every time the query runs, because no suitable index exists. Its seek predicate shows the key such an index would have."))
		}
	}
	return out
}

// parallelSkew reports parallel operators where one worker thread handled
// SkewShare or more of the rows, and SkewEvenFactor times its even share.
func parallelSkew(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	for _, n := range st.Nodes {
		if !n.Parallel {
			continue
		}
		var total, hi float64
		workers := 0
		for _, t := range n.Threads {
			if t.RowsUnknown {
				workers = 0 // a thread's rows unknown: no share can be told
				break
			}
			if t.Thread == 0 {
				continue
			}
			workers++
			total += t.Rows
			hi = math.Max(hi, t.Rows)
		}
		if workers < 2 || total < SkewMinRows || hi < total*SkewShare || hi < SkewEvenFactor*total/float64(workers) {
			continue
		}
		msg := fmt.Sprintf("One thread of %d handled %.0f%% of the %s rows", workers, hi/total*100, count(total))
		out = append(out, finding(RuleParallelSkew, plan.SeverityWarning, n.ID, msg,
			"The rows were not spread across the threads, so this branch runs close to serial speed. Look at how rows are distributed by the exchange below (partitioning column, few distinct values)."))
	}
	return out
}

// memoryGrant reports a grant far above use, and a grant wait.
func memoryGrant(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	m := st.Memory
	if m == nil {
		return out
	}
	if m.GrantWaitTimeMs != nil && *m.GrantWaitTimeMs > 0 {
		out = append(out, finding(RuleMemoryGrant, plan.SeverityWarning, -1,
			fmt.Sprintf("Waited %s ms for its memory grant", count(*m.GrantWaitTimeMs)),
			"The query could not start until memory was available. Other queries held the memory, or this one asked for a large grant."))
	}
	if m.GrantedMemory != nil && m.MaxUsedMemory != nil && *m.GrantedMemory >= MemoryGrantMinKB &&
		*m.MaxUsedMemory <= *m.GrantedMemory*MemoryGrantUsedFraction {
		out = append(out, finding(RuleMemoryGrant, plan.SeverityWarning, -1,
			fmt.Sprintf("Granted %s KB, used %s KB", count(*m.GrantedMemory), count(*m.MaxUsedMemory)),
			"Memory granted and not used is unavailable to other queries for the whole execution. The grant follows estimated rows and row sizes; an overestimate below the sorts and hashes is the usual cause."))
	}
	return out
}

// scalarUDF reports time spent in non-inlined scalar UDFs (UdfElapsedTime).
func scalarUDF(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	if st.UdfElapsedMs == nil || *st.UdfElapsedMs <= 0 {
		return out
	}
	msg := fmt.Sprintf("Scalar UDF elapsed %s ms", count(*st.UdfElapsedMs))
	if st.ElapsedMs != nil {
		msg += fmt.Sprintf(" of %s ms for the statement", count(*st.ElapsedMs))
	}
	out = append(out, finding(RuleScalarUDF, plan.SeverityWarning, -1, msg,
		"A scalar UDF that is not inlined runs once per row, in its own context, and its time does not show on any operator. It also prevents a parallel plan."))
	return out
}

// paramMismatch reports parameters whose compiled and runtime values differ.
func paramMismatch(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	var diffs []string
	for _, p := range st.Parameters {
		if p.Differs {
			diffs = append(diffs, fmt.Sprintf("%s compiled %s, runtime %s", p.Name, p.Compiled, p.Runtime))
		}
	}
	if len(diffs) == 0 {
		return out
	}
	out = append(out, finding(RuleParamMismatch, plan.SeverityInfo, -1,
		"Compiled and runtime parameter values differ: "+strings.Join(diffs, "; "),
		"The plan was built for other values than those it ran with. When the estimates are also wrong, the plan may suit the compiled values only (parameter sensitivity)."))
	return out
}

// rowGoal reports operators whose estimate was lowered by a row goal and
// whose actual rows per execution far exceed it.
func rowGoal(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	for _, n := range st.Nodes {
		if n.EstRowsUnknown || n.EstRowsWithoutRowGoal == nil || *n.EstRowsWithoutRowGoal <= n.EstRows || n.ActualRowsPerExecution == nil {
			continue
		}
		per := *n.ActualRowsPerExecution
		if per < math.Max(n.EstRows, 1)*RowGoalFactor {
			continue
		}
		msg := fmt.Sprintf("Row goal estimate %s rows per execution, actual %s (%s without the row goal)", count(n.EstRows), count(per), count(*n.EstRowsWithoutRowGoal))
		out = append(out, finding(RuleRowGoal, plan.SeverityWarning, n.ID, msg,
			"A TOP, FAST, EXISTS or IN made the optimizer expect to stop early, and it did not. The plan chosen for few rows ran on many."))
	}
	return out
}

// serialPlan reports a statement with no Parallelism operator whose plan
// gives a reason that blocked parallelism (NonParallelPlanReason).
func serialPlan(st *plan.Statement) []plan.Finding {
	var out []plan.Finding
	reason := ""
	for _, a := range st.Attributes {
		if a.Name == "QueryPlan.NonParallelPlanReason" {
			reason = a.Value
		}
	}
	if reason == "" {
		return out
	}
	for _, n := range st.Nodes {
		if n.Exchange {
			return out
		}
	}
	sev := plan.SeverityWarning
	switch reason {
	case "MaxDOPSetToOne", "EstimatedDOPIsOne", "NoParallelPlansInDesktopOrExpressEdition":
		// A setting or an edition, not something in the query.
		sev = plan.SeverityInfo
	}
	out = append(out, finding(RuleSerialPlan, sev, -1, "Serial plan: "+reason,
		"SQL Server gives this reason for not considering a parallel plan. When the reason is in the query (a scalar UDF, a table variable modification, some functions), rewriting that part allows parallelism."))
	return out
}
