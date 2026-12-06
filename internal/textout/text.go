package textout

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
	"github.com/rudi-bruchez/sql-plan-analyzer/plan/analysis"
)

// DefaultTop is the number of rows of the top operator sections (spec 11.2).
const DefaultTop = 15

// segmentFold is the ratio under which a segment is folded into its parent
// segment: a parent within 10 % of its child says nothing the child does not
// (spec 9.7, "nearly the same weight"; the value is this tool's own).
const segmentFold = 1.10

// clean flattens a string to one line, as extract.py 1.6.1 clean does: every
// C0 and C1 control character is removed (newline and tab included), and DEL.
// It also removes the Unicode line and paragraph separators (U+2028, U+2029),
// which are not control characters but which some Markdown and JavaScript
// renderers break a line at.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == 0x2028 || r == 0x2029 {
			return -1
		}
		return r
	}, s)
}

// out writes lines. Every line goes through clean, so a plan string can
// never put a line break, and so a header, into the output. Only the
// statement text block prefixes its lines with "| " before they get here.
type out struct {
	w   *bufio.Writer
	err error
}

func (o *out) line(format string, args ...any) {
	if o.err != nil {
		return
	}
	s := format
	if len(args) > 0 {
		s = fmt.Sprintf(format, args...)
	}
	if _, err := o.w.WriteString(clean(s) + "\n"); err != nil {
		o.err = err
	}
}

// put writes s as one line.
func (o *out) put(s string) { o.line("%s", s) }

func (o *out) blank() { o.line("") }

func (o *out) section(title string) {
	o.blank()
	o.put("## " + title)
}

// Text writes the analysis of every statement of p in the order of spec 12.
// top is the number of rows of the top operator sections (DefaultTop when 0
// or less).
func Text(w io.Writer, p *plan.Plan, top int) error {
	if top <= 0 {
		top = DefaultTop
	}
	o := &out{w: bufio.NewWriter(w)}
	o.line("# Plan %s", p.Source)
	o.line("Engine: %s", engineName(p.Engine))
	if len(p.Statements) == 0 {
		o.line("No statement in this plan.")
	} else {
		o.line("Statements: %d", len(p.Statements))
	}
	for _, st := range p.Statements {
		statement(o, st, top)
	}
	if o.err != nil {
		return o.err
	}
	return o.w.Flush()
}

func engineName(e plan.Engine) string {
	switch e {
	case plan.EngineSQLServer:
		return "SQL Server"
	case plan.EnginePostgres:
		return "PostgreSQL"
	}
	return string(e)
}

func statement(o *out, st *plan.Statement, top int) {
	o.blank()
	head := fmt.Sprintf("# Statement %d (%s", st.Index+1, st.Kind)
	if st.ID != 0 {
		head += fmt.Sprintf(", StatementId %d", st.ID)
	}
	if st.ParentIndex >= 0 {
		head += fmt.Sprintf(", inside statement %d", st.ParentIndex+1)
	}
	o.put(head + ")")
	statementText(o, st)

	o.section("Plan type")
	planType(o, st)
	if len(st.Nodes) == 0 {
		o.line("No operator tree for this statement: nothing else to show.")
		return
	}
	o.section("Plan warnings")
	warnings(o, st)
	o.section("Timing")
	timing(o, st)
	topOperators(o, st, top)
	topSegments(o, st, top)
	o.section("Top operators by data volume")
	dataVolume(o, st, top)
	o.section("Estimate errors")
	estimateErrors(o, st)
	o.section("Parallelism")
	parallelism(o, st)
	o.section("Parameters")
	parameters(o, st)
	setOptions(o, st)
	o.section("Memory grant")
	memory(o, st)
	o.section("Waits")
	waits(o, st)
	o.section("Analysis findings")
	findings(o, st)
	o.section("Missing indexes (hints)")
	missingIndexes(o, st)
	o.section("Operator tree")
	tree(o, st)
}

// statementText prints the statement text line by line, each line prefixed
// by "| " so that none can start like a header.
func statementText(o *out, st *plan.Statement) {
	if st.Kind == "CursorOperation" {
		o.line("Cursor operation: %s", st.Text)
		return
	}
	if st.Text == "" {
		o.line("Text: none in the plan.")
		return
	}
	switch st.TextSource {
	case "companion":
		o.line("Text (from the companion .sql file):")
	default:
		o.line("Text (from the plan):")
	}
	t := strings.ReplaceAll(st.Text, "\r\n", "\n")
	t = strings.ReplaceAll(t, "\r", "\n")
	t = strings.ReplaceAll(t, "\t", "    ")
	for _, l := range strings.Split(t, "\n") {
		o.put("| " + l)
	}
	if st.TextTruncated {
		o.line("Text probably truncated by SQL Server (%s characters).", count(float64(utf8.RuneCountInString(st.Text))))
	}
}

func planType(o *out, st *plan.Statement) {
	switch st.Type {
	case plan.PlanActual:
		o.line("Actual plan with operator times (measured).")
	case plan.PlanActualNoTimes:
		o.line("Actual plan without operator times: rows and executions are measured, times are not.")
	default:
		o.line("Estimated plan: nothing was measured, every cost is an estimate.")
	}
	o.line("Estimated statement cost: %s (estimated)", cost(st.EstimatedCost))
	if st.DOP > 0 {
		o.line("Degree of parallelism: %d", st.DOP)
	}
	if st.QueryHash != "" {
		o.line("QueryHash: %s", st.QueryHash)
	}
	if st.QueryPlanHash != "" {
		o.line("QueryPlanHash: %s", st.QueryPlanHash)
	}
	if st.StatementSqlHandle != "" {
		o.line("StatementSqlHandle: %s", st.StatementSqlHandle)
	}
	if st.ParentObjectID != "" {
		o.line("ParentObjectId: %s", st.ParentObjectID)
	}
	if st.DatabaseContextSettingsID != "" {
		o.line("DatabaseContextSettingsId: %s", st.DatabaseContextSettingsID)
	}
	if st.AutoParameterized {
		o.line("Auto-parameterized by SQL Server.")
	}
}

func warnings(o *out, st *plan.Statement) {
	n := 0
	for _, w := range st.Warnings {
		o.line("- statement: %s: %s", w.Kind, w.Message)
		n++
	}
	for _, nd := range st.Nodes {
		for _, w := range nd.Warnings {
			o.line("- node %d (%s): %s: %s", nd.ID, nd.PhysicalOp, w.Kind, w.Message)
			n++
		}
	}
	if n == 0 {
		o.line("None.")
	}
}

func serial(st *plan.Statement) bool {
	for _, n := range st.Nodes {
		if n.Exchange {
			return false
		}
	}
	return true
}

func timing(o *out, st *plan.Statement) {
	if st.Type == plan.PlanEstimated {
		o.line("Not measured (estimated plan).")
		return
	}
	o.line("Elapsed: %s", measuredMs(st.ElapsedMs, "not available (the plan has no QueryTimeStats)"))
	o.line("CPU: %s", measuredMs(st.CPUMs, "not available (the plan has no QueryTimeStats)"))
	if st.UdfElapsedMs != nil || st.UdfCPUMs != nil {
		o.line("Scalar UDF elapsed: %s", measuredMs(st.UdfElapsedMs, "not available"))
		o.line("Scalar UDF CPU: %s", measuredMs(st.UdfCPUMs, "not available"))
	}
	if st.Type != plan.PlanActual {
		o.line("No operator times in this plan: self times are not available.")
		return
	}
	switch {
	case st.CountersInconsistent:
		o.line("The counters are inconsistent: operator counters exceed the statement totals.")
		if st.ShareBasis == "sumSelfCpuUnknown" {
			o.line("CPU not reported by any operator: not shown. CPU shares: not available.")
		} else {
			o.line("CPU not reported by any operator: not shown. CPU shares use the sum of self CPU as their basis.")
		}
	case st.UnattributedCPUListed && st.UnattributedCPUMs != nil:
		o.line("CPU not reported by any operator: %s (measured)", ms(*st.UnattributedCPUMs))
	}
	if st.ArithmeticWarning {
		o.line("Warning: the sum of self values exceeds the statement totals; this tool's arithmetic is at fault, not the plan.")
	}
	if !serial(st) {
		o.line("Parallel plan: the sum of self elapsed is neither bounded by the elapsed time nor equal to it (branches run at the same time, exchanges have no self elapsed).")
	}
}

func shareBasisNote(st *plan.Statement) string {
	switch st.ShareBasis {
	case "cpuTime":
		return "CPU share of the statement CpuTime"
	case "sumSelfCpu":
		return "CPU share of the sum of self CPU"
	case "sumSelfCpuUnknown":
		return "no CPU or combined share (the statement has no usable CpuTime and an operator's self CPU is not available, so the sum of self CPU is not known)"
	}
	return ""
}

// noShareBasis reports whether no node of st has a CPU or I/O share.
func noShareBasis(st *plan.Statement) bool {
	for _, n := range st.Nodes {
		if n.CPUShare != nil || n.IOShare != nil {
			return false
		}
	}
	return true
}

func topOperators(o *out, st *plan.Statement, top int) {
	if st.Type != plan.PlanActual {
		title := "Top operators by estimated own cost (estimated"
		if st.Type == plan.PlanActualNoTimes {
			title += ", the plan has no operator times"
		}
		o.section(title + ")")
		topByOwnCost(o, st, top)
		return
	}
	o.section("Top operators by self elapsed (measured)")
	type row struct {
		v    float64
		line string
	}
	var rows []row
	for _, n := range st.Nodes {
		if n.SelfElapsedMs == nil || n.Exchange {
			continue
		}
		rows = append(rows, row{*n.SelfElapsedMs, operatorRow(st, n)})
	}
	// The 10 % threshold of spec 8.1.2 is applied in plan/sqlserver, so the
	// page and this output list the same rows.
	for _, n := range st.Nodes {
		if n.ExchangeWaitListed && n.UnexplainedExchangeWaitMs != nil {
			rows = append(rows, row{*n.UnexplainedExchangeWaitMs,
				fmt.Sprintf("wait at exchange %d not explained by its branch: %s (measured)", n.ID, ms(*n.UnexplainedExchangeWaitMs))})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].v > rows[j].v })
	if len(rows) == 0 {
		o.line("No operator has a self elapsed time.")
	}
	for i, r := range rows {
		if i >= top {
			o.line("(%d more)", len(rows)-top)
			break
		}
		o.line("%d. %s", i+1, r.line)
	}
	if note := shareBasisNote(st); note != "" {
		o.line("Shares: %s; I/O share of the sum of logical reads.", note)
	}
	if noShareBasis(st) && st.ShareBasis != "sumSelfCpuUnknown" {
		o.line("Shares: not available (no CPU time and no logical reads to divide by).")
	}
	if st.UnattributedCPUListed && st.UnattributedCPUMs != nil {
		line := "CPU not reported by any operator: " + ms(*st.UnattributedCPUMs)
		if st.UnattributedCPUShare != nil {
			line += ", CPU share " + pct(*st.UnattributedCPUShare)
		}
		o.put(line + " (measured)")
	}
}

func opName(n *plan.Node) string {
	s := n.PhysicalOp
	if n.LogicalOp != "" && n.LogicalOp != n.PhysicalOp {
		s += " (" + n.LogicalOp + ")"
	}
	if n.Object != "" {
		s += " " + n.Object
		if n.Index != "" {
			s += "." + n.Index
		}
		if n.Alias != "" {
			s += " AS " + n.Alias
		}
	}
	return s
}

func operatorRow(st *plan.Statement, n *plan.Node) string {
	parts := []string{
		"self elapsed " + optMs(n.SelfElapsedMs),
		"self CPU " + optMs(n.SelfCPUMs),
		"CPU share " + optPct(n.CPUShare),
		"I/O share " + optPct(n.IOShare),
		"executions " + optCount(n.Executions),
		"rows per execution estimated " + estCount(n, n.EstRows) + ", actual " + optCount(n.ActualRowsPerExecution),
		"logical reads " + optCount(n.LogicalReads),
	}
	if n.PhysicalReads != nil && *n.PhysicalReads > 0 {
		parts = append(parts, "physical reads "+count(*n.PhysicalReads))
	}
	if len(n.Warnings) > 0 {
		parts = append(parts, fmt.Sprintf("%d warning(s)", len(n.Warnings)))
	}
	return fmt.Sprintf("node %d %s: %s", n.ID, opName(n), strings.Join(parts, ", "))
}

func topByOwnCost(o *out, st *plan.Statement, top int) {
	nodes := append([]*plan.Node(nil), st.Nodes...)
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i].OwnCost, nodes[j].OwnCost
		if (a == nil) != (b == nil) {
			return a != nil
		}
		return a != nil && *a > *b
	})
	for i, n := range nodes {
		if i >= top {
			o.line("(%d more)", len(nodes)-top)
			break
		}
		own := "unknown (subtree cost capped by SQL Server)"
		if n.OwnCost != nil {
			own = cost(*n.OwnCost)
			if st.EstimatedCost > 0 {
				own += " (" + pct(*n.OwnCost/st.EstimatedCost) + " of the statement)"
			}
		}
		line := fmt.Sprintf("%d. node %d %s: estimated own cost %s, estimated rows %s", i+1, n.ID, opName(n), own, estCount(n, n.EstTotalRows))
		if n.ActualTotalRows != nil {
			line += ", actual rows " + count(*n.ActualTotalRows) + " (measured)"
		} else if len(n.Threads) > 0 {
			line += ", actual rows " + notAvailable
		}
		o.put(line)
	}
}

// parentOf returns the parent node of n, nil for the root.
func parentOf(st *plan.Statement, n *plan.Node) *plan.Node {
	if n.Parent != nil {
		return n.Parent
	}
	if n.ParentID < 0 {
		return nil
	}
	return st.Node(n.ParentID)
}

func topSegments(o *out, st *plan.Statement, top int) {
	type metric struct {
		title string
		value func(*plan.Node) *float64
	}
	var m metric
	var note string
	// serial walks every node: computed once, not once per printed row.
	ser := serial(st)
	switch {
	case st.Type == plan.PlanActual && ser:
		m = metric{"Top segments by elapsed (measured)", func(n *plan.Node) *float64 { return n.SegmentElapsedMs }}
	case st.Type == plan.PlanActual:
		m = metric{"Top segments by CPU (measured)", func(n *plan.Node) *float64 { return n.SegmentCPUMs }}
		note = "Parallel plan: segment elapsed is not available, the branches overlap and no counter gives a segment's wall clock."
	default:
		m = metric{"Top segments by estimated subtree cost (estimated)", func(n *plan.Node) *float64 { v := n.SubtreeCost; return &v }}
	}
	o.section(m.title)
	if note != "" {
		o.put(note)
	}
	type seg struct {
		n *plan.Node
		v float64
	}
	var segs []seg
	for _, n := range st.Nodes {
		v := m.value(n)
		if v == nil || *v <= 0 {
			continue
		}
		// Folded into the parent segment when the parent weighs nearly the same.
		if p := parentOf(st, n); p != nil {
			if pv := m.value(p); pv != nil && *pv <= *v*segmentFold {
				continue
			}
		}
		segs = append(segs, seg{n, *v})
	}
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].v > segs[j].v })
	if len(segs) == 0 {
		o.line("None.")
	}
	for i, s := range segs {
		if i >= top {
			o.line("(%d more)", len(segs)-top)
			break
		}
		n := s.n
		parts := []string{}
		if st.Type == plan.PlanActual {
			if ser {
				parts = append(parts, "elapsed "+optMs(n.SegmentElapsedMs))
			}
			parts = append(parts, "CPU "+optMs(n.SegmentCPUMs))
		} else {
			parts = append(parts, "estimated subtree cost "+cost(n.SubtreeCost))
		}
		rowsLabel := "actual rows "
		if st.Type == plan.PlanEstimated {
			rowsLabel = "estimated rows "
		}
		parts = append(parts, rowsLabel+optCount(n.SegmentRows), "data "+optBytes(n.SegmentDataBytes))
		o.line("%d. segment at node %d %s: %s", i+1, n.ID, opName(n), strings.Join(parts, ", "))
	}
}

func dataVolume(o *out, st *plan.Statement, top int) {
	nodes := []*plan.Node{}
	for _, n := range st.Nodes {
		if n.DataBytes != nil && *n.DataBytes > 0 {
			nodes = append(nodes, n)
		}
	}
	sort.SliceStable(nodes, func(i, j int) bool { return *nodes[i].DataBytes > *nodes[j].DataBytes })
	if len(nodes) == 0 {
		o.line("None.")
	}
	for i, n := range nodes {
		if i >= top {
			o.line("(%d more)", len(nodes)-top)
			break
		}
		rows := estCount(n, n.EstTotalRows) + " rows (estimated)"
		if n.ActualTotalRows != nil {
			rows = count(*n.ActualTotalRows) + " rows (measured)"
		}
		line := fmt.Sprintf("%d. node %d %s: %s, data %s (%s of the summed operator output)", i+1, n.ID, opName(n), rows, bytesStr(*n.DataBytes), optPct(n.DataBytesShare))
		if n.RowsRead != nil {
			line += ", rows read " + count(*n.RowsRead)
		}
		o.put(line)
	}
}

func estimateErrors(o *out, st *plan.Statement) {
	if st.Type == plan.PlanEstimated {
		o.line("Not available on an estimated plan.")
		return
	}
	type e struct {
		n *plan.Node
		f float64
	}
	var es []e
	for _, n := range st.Nodes {
		if n.ErrorFactor == nil || n.Exchange {
			continue
		}
		f := *n.ErrorFactor
		if f >= analysis.EstimateErrorFactor || f <= 1.0/analysis.EstimateErrorFactor {
			es = append(es, e{n, f})
		}
	}
	mag := func(f float64) float64 { return math.Max(f, 1/f) }
	sort.SliceStable(es, func(i, j int) bool { return mag(es[i].f) > mag(es[j].f) })
	if len(es) == 0 {
		o.line("None beyond a factor of %d.", analysis.EstimateErrorFactor)
	}
	for _, x := range es {
		dir := "underestimated"
		if x.f < 1 {
			dir = "overestimated"
		}
		o.line("- node %d %s: %s %sx, estimated %s rows per execution, actual %s", x.n.ID, opName(x.n), dir, count(mag(x.f)), estCount(x.n, x.n.EstRows), optCount(x.n.ActualRowsPerExecution))
	}
}

func attr(st *plan.Statement, name string) string {
	for _, a := range st.Attributes {
		if a.Name == name {
			return a.Value
		}
	}
	return ""
}

func parallelism(o *out, st *plan.Statement) {
	if serial(st) {
		o.line("Serial plan (no Parallelism operator).")
	} else {
		o.line("Parallel plan, degree of parallelism %d.", st.DOP)
	}
	if r := attr(st, "QueryPlan.NonParallelPlanReason"); r != "" {
		o.line("NonParallelPlanReason: %s", r)
	}
	for _, n := range st.Nodes {
		if !n.Exchange {
			continue
		}
		line := fmt.Sprintf("- exchange node %d %s", n.ID, opName(n))
		if st.Type == plan.PlanActual {
			line += ": raw consumer side elapsed " + optMs(n.ExchangeRawElapsedMs) + " (unreliable: mixes work and waiting), self CPU " + optMs(n.SelfCPUMs) + " (unreliable)"
			if n.UnexplainedExchangeWaitMs != nil {
				line += ", wait not explained by its branch " + ms(*n.UnexplainedExchangeWaitMs)
			}
		}
		o.put(line)
	}
}

func parameters(o *out, st *plan.Statement) {
	if len(st.Parameters) == 0 {
		o.line("None.")
		return
	}
	if st.Type == plan.PlanEstimated {
		o.line("Estimated plan: only the compiled values exist.")
	}
	for _, p := range st.Parameters {
		line := fmt.Sprintf("- %s %s: compiled %s", p.Name, p.Type, orNone(p.Compiled))
		if st.Type != plan.PlanEstimated {
			line += ", runtime " + orNone(p.Runtime)
			if p.Differs {
				line += " (differs)"
			}
		}
		o.put(line)
	}
}

// setOptions prints, at the end of the Parameters section, the SET
// options that differ from the defaults (analysis.SetOptionDefaults,
// decided in st.NonDefaultSetOptions); nothing when none does.
func setOptions(o *out, st *plan.Statement) {
	if len(st.NonDefaultSetOptions) == 0 {
		return
	}
	var parts []string
	for _, name := range st.NonDefaultSetOptions {
		parts = append(parts, name+" "+attr(st, "SetOptions."+name))
	}
	o.line("SET options not at their default: %s.", strings.Join(parts, ", "))
}

func orNone(s string) string {
	if s == "" {
		return "not given"
	}
	return s
}

func memory(o *out, st *plan.Statement) {
	m := st.Memory
	if m == nil {
		o.line("No memory grant.")
		return
	}
	kb := func(label string, v *float64) {
		if v != nil {
			o.line("%s: %s KB", label, count(*v))
		}
	}
	kb("Serial required memory", m.SerialRequiredMemory)
	kb("Serial desired memory", m.SerialDesiredMemory)
	kb("Required memory", m.RequiredMemory)
	kb("Desired memory", m.DesiredMemory)
	kb("Requested memory", m.RequestedMemory)
	kb("Granted memory", m.GrantedMemory)
	kb("Max used memory", m.MaxUsedMemory)
	kb("Max query memory", m.MaxQueryMemory)
	kb("Last requested memory", m.LastRequestedMemory)
	if m.GrantWaitTimeMs != nil {
		o.line("Grant wait time: %s", ms(*m.GrantWaitTimeMs))
	}
	if m.FeedbackAdjusted != "" {
		o.line("Memory grant feedback: %s", m.FeedbackAdjusted)
	}
	if m.GrantedMemory != nil && m.MaxUsedMemory != nil && *m.GrantedMemory > 0 {
		o.line("Used: %s of the grant (measured)", pct(*m.MaxUsedMemory / *m.GrantedMemory))
	}
}

func waits(o *out, st *plan.Statement) {
	if len(st.Waits) == 0 {
		o.line("None reported.")
		return
	}
	ws := append([]plan.Wait(nil), st.Waits...)
	sort.SliceStable(ws, func(i, j int) bool { return ws[i].TimeMs > ws[j].TimeMs })
	var total float64
	for _, w := range ws {
		total += w.TimeMs
		o.line("- %s: %s, %s waits", w.Type, ms(w.TimeMs), count(w.Count))
	}
	line := "Total wait time: " + ms(total) + " (measured)"
	if st.ElapsedMs != nil && *st.ElapsedMs > 0 {
		line += fmt.Sprintf(", %s times the elapsed time (waits add up over threads: a ratio, not a share)", strconv.FormatFloat(total / *st.ElapsedMs, 'f', 2, 64))
	}
	o.put(line)
}

func findings(o *out, st *plan.Statement) {
	if len(st.Findings) == 0 {
		o.line("None.")
		return
	}
	for _, f := range st.Findings {
		where := "statement"
		if f.NodeID >= 0 {
			where = fmt.Sprintf("node %d", f.NodeID)
		}
		o.line("- [%s] %s, %s: %s", f.Severity, f.RuleID, where, f.Message)
		if f.Explanation != "" {
			o.line("  %s", f.Explanation)
		}
	}
}

func missingIndexes(o *out, st *plan.Statement) {
	if len(st.MissingIndexes) == 0 {
		o.line("None.")
		return
	}
	for _, m := range st.MissingIndexes {
		line := fmt.Sprintf("- impact %s %%, table %s", strconv.FormatFloat(m.Impact, 'f', -1, 64), m.Table)
		if len(m.Equality) > 0 {
			line += "; equality: " + strings.Join(m.Equality, ", ")
		}
		if len(m.Inequality) > 0 {
			line += "; inequality: " + strings.Join(m.Inequality, ", ")
		}
		if len(m.Include) > 0 {
			line += "; include: " + strings.Join(m.Include, ", ")
		}
		o.put(line)
	}
	o.line("Hints about predicates the existing indexes do not serve: the optimizer proposes them without weighing write cost or overlap with existing indexes.")
}

func tree(o *out, st *plan.Statement) {
	root := st.Root()
	if root == nil {
		o.line("None.")
		return
	}
	seen := map[*plan.Node]bool{}
	var walk func(n *plan.Node, depth int)
	walk = func(n *plan.Node, depth int) {
		if n == nil || seen[n] {
			return
		}
		seen[n] = true
		parts := []string{"estimated rows " + estCount(n, n.EstTotalRows)}
		if n.ActualTotalRows != nil {
			parts = append(parts, "actual rows "+count(*n.ActualTotalRows))
		} else if len(n.Threads) > 0 {
			parts = append(parts, "actual rows "+notAvailable)
		}
		if n.SelfElapsedMs != nil {
			parts = append(parts, "self elapsed "+ms(*n.SelfElapsedMs))
		}
		if n.Exchange && n.ExchangeRawElapsedMs != nil {
			parts = append(parts, "raw elapsed "+ms(*n.ExchangeRawElapsedMs)+" (unreliable)")
		}
		if n.NotExecuted {
			parts = append(parts, "not executed")
		}
		o.line("%snode %d %s: %s", strings.Repeat("  ", depth), n.ID, opName(n), strings.Join(parts, ", "))
		kids := n.Children
		if kids == nil {
			for _, id := range n.ChildIDs {
				kids = append(kids, st.Node(id))
			}
		}
		for _, c := range kids {
			walk(c, depth+1)
		}
	}
	walk(root, 0)
}

// Number formatting.

// count formats a number with thousands separators, without decimals when
// it is whole, else with up to two.
func count(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	s := strconv.FormatFloat(math.Abs(v), 'f', 2, 64)
	whole, dec, _ := strings.Cut(s, ".")
	dec = strings.TrimRight(dec, "0")
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := b.String()
	if dec != "" {
		out += "." + dec
	}
	if v < 0 && out != "0" {
		out = "-" + out
	}
	return out
}

func ms(v float64) string { return count(v) + " ms" }

func cost(v float64) string { return strconv.FormatFloat(v, 'g', 6, 64) }

func pct(v float64) string { return strconv.FormatFloat(v*100, 'f', 1, 64) + " %" }

func bytesStr(v float64) string {
	switch {
	case v >= 1<<30:
		return strconv.FormatFloat(v/(1<<30), 'f', 1, 64) + " GB"
	case v >= 1<<20:
		return strconv.FormatFloat(v/(1<<20), 'f', 1, 64) + " MB"
	case v >= 1<<10:
		return strconv.FormatFloat(v/(1<<10), 'f', 1, 64) + " KB"
	}
	return count(v) + " bytes"
}

const notAvailable = "not available"

func optMs(p *float64) string {
	if p == nil {
		return notAvailable
	}
	return ms(*p)
}

func optPct(p *float64) string {
	if p == nil {
		return notAvailable
	}
	return pct(*p)
}

// estCount writes v, an estimate of rows of n, as not available when n's
// EstimateRows could not be read.
func estCount(n *plan.Node, v float64) string {
	if n.EstRowsUnknown {
		return notAvailable
	}
	return count(v)
}

func optCount(p *float64) string {
	if p == nil {
		return notAvailable
	}
	return count(*p)
}

func measuredMs(p *float64, missing string) string {
	if p == nil {
		return missing
	}
	return ms(*p) + " (measured)"
}

func optBytes(p *float64) string {
	if p == nil {
		return notAvailable
	}
	return bytesStr(*p)
}
