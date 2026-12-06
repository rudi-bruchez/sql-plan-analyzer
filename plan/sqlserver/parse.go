package sqlserver

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rudi-bruchez/sql-plan-analyzer/plan"
)

// ErrNotShowplan is wrapped by Read when the document's root element is not
// ShowPlanXML, or when the input holds no XML element at all.
var ErrNotShowplan = errors.New("not a SQL Server showplan")

// truncatedLength is the StatementText length from which a statement is
// probably truncated by SQL Server (spec 9.8, measured on 2022 CU26).
const truncatedLength = 3999

// Read reads one showplan file. It reads at most MaxPlanBytes+1 bytes and
// refuses a larger input.
func Read(r io.Reader, source string) (*plan.Plan, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxPlanBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	if len(raw) > MaxPlanBytes {
		return nil, fmt.Errorf("%s: plan file over the 64 MiB limit (more than %d bytes), refused", source, MaxPlanBytes)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("%s: empty file", source)
	}
	text, err := Decode(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	if err := prescan(text); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	root, err := parseTree(text)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	b := &builder{p: &plan.Plan{Engine: plan.EngineSQLServer, Source: source, Statements: []*plan.Statement{}}, qps: map[*plan.Statement]*elem{}, defines: map[*plan.Node]map[string]bool{}}
	b.build = root.str("Build")
	for _, seq := range root.all("BatchSequence") {
		for _, batch := range seq.all("Batch") {
			for _, stmts := range batch.all("Statements") {
				if err := b.statements(stmts, -1); err != nil {
					return nil, fmt.Errorf("%s: %w", source, err)
				}
			}
		}
	}
	for _, st := range b.p.Statements {
		computeRows(st)
		computeOutputSources(st, b.defines)
		computeSelfTimes(st)
		computeCosts(st)
		if err := computeTabs(st, b.qps[st]); err != nil {
			return nil, fmt.Errorf("%s: %w", source, err)
		}
		computeOverview(st)
	}
	return b.p, nil
}

// elem is one XML element: its local name, attributes and child elements.
// Showplan has dozens of operator elements with varying attributes, and every
// attribute must be kept (9.5), so the document is read into this generic
// tree and mapped to the model by name.
type elem struct {
	name  string
	attrs []xml.Attr
	kids  []*elem
}

func (e *elem) attr(name string) (string, bool) {
	for _, a := range e.attrs {
		if a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}

func (e *elem) str(name string) string {
	v, _ := e.attr(name)
	return v
}

// MaxNumber is the largest absolute value a number read from a plan may have;
// a larger one, NaN and the infinities are read as absent. Sums of at most
// MaxElements (2.5e6) such values stay below 1e37, ratios of such sums below
// 1e67 and products below 1e74, all finite in float64 (max 1.8e308). Estimates
// and costs reach about 1e20 in the worst real plans seen, far below it.
const MaxNumber = 1e30

// MinNumber is the smallest absolute value kept: a smaller non-zero one is
// read as 0, so that a quotient by it cannot overflow (1e30 / 1e-30 = 1e60).
const MinNumber = 1e-30

// parseFinite reads s as a number inside the bounds; ok is false for text that
// is not a number, NaN, an infinity or a value above MaxNumber.
func parseFinite(s string) (f float64, ok bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.Abs(f) > MaxNumber {
		return 0, false
	}
	if math.Abs(f) < MinNumber {
		f = 0
	}
	return f, true
}

func (e *elem) num(name string) float64 {
	v, _ := e.attr(name)
	f, _ := parseFinite(v)
	return f
}

// intAttr reads an attribute as an int: a value that is absent, not a number
// or beyond math.MaxInt32 in absolute value gives 0, since Go's conversion of
// an out-of-range float to int is implementation-defined (on amd64 it gives
// the minimum int64). IDs, thread numbers and degrees of parallelism in real
// plans are far below that bound.
func (e *elem) intAttr(name string) int {
	f := e.num(name)
	if math.Abs(f) > math.MaxInt32 {
		return 0
	}
	return int(f)
}

func (e *elem) numPtr(name string) *float64 {
	v, ok := e.attr(name)
	if !ok {
		return nil
	}
	f, ok := parseFinite(v)
	if !ok {
		return nil
	}
	return &f
}

func (e *elem) flag(name string) bool {
	v := e.str(name)
	return v == "1" || strings.EqualFold(v, "true")
}

// attrsOrNil returns the attributes of e, nil for a missing element.
func (e *elem) attrsOrNil() []xml.Attr {
	if e == nil {
		return nil
	}
	return e.attrs
}

func (e *elem) child(name string) *elem {
	if e == nil {
		return nil
	}
	for _, k := range e.kids {
		if k.name == name {
			return k
		}
	}
	return nil
}

func (e *elem) all(name string) []*elem {
	if e == nil {
		return nil
	}
	var out []*elem
	for _, k := range e.kids {
		if k.name == name {
			out = append(out, k)
		}
	}
	return out
}

// limitError is a refusal by one of the limits: its message names the limit
// and its value, and it wraps ErrLimit.
type limitError struct{ msg string }

func (e *limitError) Error() string { return e.msg }
func (e *limitError) Unwrap() error { return ErrLimit }

func overLimit(format string, args ...any) error {
	return &limitError{msg: fmt.Sprintf(format, args...)}
}

// prescan reads the markup of the decoded text once, before encoding/xml
// decodes it, and refuses a start tag with more than MaxAttributesPerElement
// attributes or a name longer than MaxNameLength. encoding/xml decodes a
// start tag whole before any count can refuse it, so this is the only place
// that bounds what one tag allocates. It skips comments, CDATA sections,
// processing instructions, end tags and the text between tags, and reads a
// quoted value (either quote) to its matching quote before it looks for the
// end of the tag, so neither SQL text nor a raw ">" in a value is counted.
// A declaration such as <!DOCTYPE, whose internal subset can hide quotes and
// comments from this scanner, is refused: a showplan has none. The scan
// stops at the root's end tag, as parseTree does, and at the first markup it
// cannot read, which encoding/xml then reports as invalid XML.
func prescan(text []byte) error {
	isSpace := func(c byte) bool { return c == ' ' || c == '\t' || c == '\r' || c == '\n' }
	nameEnd := func(j int) int {
		for j < len(text) {
			switch c := text[j]; {
			case isSpace(c), c == '=', c == '/', c == '>', c == '<', c == '"', c == '\'':
				return j
			}
			j++
		}
		return j
	}
	skipSpace := func(j int) int {
		for j < len(text) && isSpace(text[j]) {
			j++
		}
		return j
	}
	// skipTo returns the index after the first end found from j, or -1.
	skipTo := func(j int, end string) int {
		k := bytes.Index(text[j:], []byte(end))
		if k < 0 {
			return -1
		}
		return j + k + len(end)
	}
	depth := 0
	i := 0
	for i < len(text) {
		lt := bytes.IndexByte(text[i:], '<')
		if lt < 0 {
			return nil
		}
		i += lt
		rest := text[i:]
		switch {
		case bytes.HasPrefix(rest, []byte("<!--")):
			i = skipTo(i+4, "-->")
		case bytes.HasPrefix(rest, []byte("<![CDATA[")):
			i = skipTo(i+9, "]]>")
		case bytes.HasPrefix(rest, []byte("<!")):
			j := nameEnd(i + 2)
			decl := text[i+2 : min(j, i+2+32)]
			return overLimit("plan holding a <!%s declaration, refused: a showplan has none", decl)
		case bytes.HasPrefix(rest, []byte("<?")):
			i = skipTo(i+2, "?>")
		case bytes.HasPrefix(rest, []byte("</")):
			i = skipTo(i+2, ">")
			depth--
			if depth <= 0 {
				return nil
			}
		default:
			j := nameEnd(i + 1)
			if j-(i+1) > MaxNameLength {
				return overLimit("plan holding an element name over the %d-byte name length limit, refused", MaxNameLength)
			}
			if j == i+1 {
				return nil
			}
			attrs := 0
		tag:
			for {
				j = skipSpace(j)
				if j >= len(text) {
					return nil
				}
				switch text[j] {
				case '>':
					j++
					depth++
					break tag
				case '/':
					if j+1 < len(text) && text[j+1] == '>' {
						j += 2
						if depth == 0 {
							return nil
						}
						break tag
					}
					return nil
				}
				start := j
				j = nameEnd(j)
				if j == start {
					return nil
				}
				if j-start > MaxNameLength {
					return overLimit("plan holding an attribute name over the %d-byte name length limit, refused", MaxNameLength)
				}
				j = skipSpace(j)
				if j >= len(text) || text[j] != '=' {
					return nil
				}
				j = skipSpace(j + 1)
				if j >= len(text) || (text[j] != '"' && text[j] != '\'') {
					return nil
				}
				k := bytes.IndexByte(text[j+1:], text[j])
				if k < 0 {
					return nil
				}
				j += 1 + k + 1
				attrs++
				if attrs > MaxAttributesPerElement {
					return overLimit("plan over the %d attributes per element limit, refused", MaxAttributesPerElement)
				}
			}
			i = j
		}
		if i < 0 {
			return nil
		}
	}
	return nil
}

// parseTree reads the XML into an elem tree. It fails with ErrNotShowplan
// when the root element is not ShowPlanXML or there is no element. It counts
// elements, attributes, depth and RelOp elements, checks each attribute
// value's length as it reads, and stops at the first limit passed.
func parseTree(text []byte) (*elem, error) {
	dec := xml.NewDecoder(bytes.NewReader(text))
	var stack []*elem
	var root *elem
	elements, attributes, operators := 0, 0, 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			if root == nil {
				return nil, fmt.Errorf("%w: no XML element", ErrNotShowplan)
			}
			return nil, fmt.Errorf("unexpected end of the XML document")
		}
		if err != nil {
			if root == nil {
				return nil, fmt.Errorf("%w: %v", ErrNotShowplan, err)
			}
			return nil, fmt.Errorf("invalid XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			elements++
			if elements > MaxElements {
				return nil, overLimit("plan over the %d element limit, refused", MaxElements)
			}
			if len(stack)+1 > MaxDepth {
				return nil, overLimit("plan over the %d nesting depth limit, refused", MaxDepth)
			}
			attributes += len(t.Attr)
			if attributes > MaxAttributes {
				return nil, overLimit("plan over the %d attribute limit, refused", MaxAttributes)
			}
			for _, a := range t.Attr {
				if len(a.Value) > MaxAttributeValue {
					return nil, overLimit("plan holding an attribute value over the 4 MiB limit (%d bytes), refused", MaxAttributeValue)
				}
			}
			if t.Name.Local == "RelOp" {
				operators++
				if operators > MaxOperators {
					return nil, overLimit("plan over the %d operator (RelOp) limit, refused", MaxOperators)
				}
			}
			e := &elem{name: t.Name.Local, attrs: t.Copy().Attr}
			if root == nil {
				if e.name != "ShowPlanXML" {
					return nil, fmt.Errorf("%w: root element is %s", ErrNotShowplan, e.name)
				}
				root = e
			} else {
				parent := stack[len(stack)-1]
				parent.kids = append(parent.kids, e)
			}
			stack = append(stack, e)
		case xml.EndElement:
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				return root, nil
			}
		}
	}
}

type builder struct {
	p *plan.Plan
	// runtime and times record, while a statement's nodes are read, whether
	// some node had RunTimeInformation and some thread had ActualElapsedms.
	runtime, times bool
	// qps keeps the QueryPlan element of each statement that has one, for
	// the tabs computed after the numbers.
	qps map[*plan.Statement]*elem
	// defines holds, per node, the columns (as columnRef writes them) that
	// the DefinedValues of its operator element define.
	defines map[*plan.Node]map[string]bool
	// build is the ShowPlanXML Build attribute: the SQL Server build that
	// produced the plan, kept on every statement for its Overview.
	build string
}

// statements reads the statement elements of a Statements element.
func (b *builder) statements(stmts *elem, parent int) error {
	for _, c := range stmts.kids {
		if !strings.HasPrefix(c.name, "Stmt") {
			continue
		}
		if c.name == "StmtCursor" {
			// Each operation copies all the cursor's attributes: count them
			// across the CursorPlans before building any.
			ops := 0
			for _, cp := range c.all("CursorPlan") {
				ops += len(cp.all("Operation"))
			}
			if ops > MaxCursorOperations {
				return overLimit("plan over the %d cursor operations limit (one cursor holds %d), refused", MaxCursorOperations, ops)
			}
		}
		st, err := b.statement(c, c.name, parent)
		if err != nil {
			return err
		}
		switch c.name {
		case "StmtCond":
			if err := b.queryPlan(st, c.child("Condition").child("QueryPlan")); err != nil {
				return err
			}
			for _, branch := range []string{"Then", "Else"} {
				for _, s := range c.child(branch).all("Statements") {
					if err := b.statements(s, st.Index); err != nil {
						return err
					}
				}
			}
		case "StmtCursor":
			// The cursor statement has no operator tree; each operation of
			// its cursor plan is a statement of its own under it.
			for _, cp := range c.all("CursorPlan") {
				for _, op := range cp.all("Operation") {
					os, err := b.statement(c, "CursorOperation", st.Index)
					if err != nil {
						return err
					}
					os.Text = op.str("OperationType")
					os.TextTruncated = false
					if err := b.queryPlan(os, op.child("QueryPlan")); err != nil {
						return err
					}
				}
			}
		default:
			if err := b.queryPlan(st, c.child("QueryPlan")); err != nil {
				return err
			}
			// Nested calls: statements of a procedure or function called by this one.
			for _, k := range c.kids {
				if k.name == "StoredProc" || k.name == "UDF" {
					for _, s := range k.all("Statements") {
						if err := b.statements(s, st.Index); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	return nil
}

// statement appends a statement read from the attributes of el. It refuses
// the plan past MaxStatements.
func (b *builder) statement(el *elem, kind string, parent int) (*plan.Statement, error) {
	if len(b.p.Statements) >= MaxStatements {
		return nil, overLimit("plan over the %d statement limit, refused", MaxStatements)
	}
	st := plan.NewStatement()
	st.Index = len(b.p.Statements)
	st.ParentIndex = parent
	st.Kind = kind
	st.ID = el.intAttr("StatementId")
	st.Text = el.str("StatementText")
	st.TextTruncated = utf8.RuneCountInString(st.Text) >= truncatedLength
	st.TextSource = "plan"
	st.Type = plan.PlanEstimated
	st.EstimatedCost = el.num("StatementSubTreeCost")
	st.QueryHash = el.str("QueryHash")
	st.QueryPlanHash = el.str("QueryPlanHash")
	st.StatementSqlHandle = el.str("StatementSqlHandle")
	st.ParentObjectID = el.str("ParentObjectId")
	st.DatabaseContextSettingsID = el.str("DatabaseContextSettingsId")
	st.ParameterizationType = el.str("StatementParameterizationType")
	st.ParameterizedText = el.str("ParameterizedText")
	// Measured in Task 0: an actual plan writes type 2 for an
	// auto-parameterized statement; an estimated plan writes no type and
	// gives the statement a ParameterizedText instead.
	_, hasType := el.attr("StatementParameterizationType")
	st.AutoParameterized = st.ParameterizationType == "2" || (!hasType && st.ParameterizedText != "")
	b.statementAttributes(st, el)
	b.p.Statements = append(b.p.Statements, st)
	return st, nil
}

// statementAttributes keeps what the Overview's Compilation group shows
// (spec 9.6) as statement attributes, beside the QueryPlan.<attribute> ones:
// the statement element's attributes as Statement.<attribute> (optimization
// level, cardinality estimation model, plan guide, Query Store hint, the
// names recorded in lab/capture/README.md), the SET options as
// SetOptions.<option>, the parameter sensitive plan dispatcher as
// Dispatcher.ParameterSensitivePredicate[i].<attribute>, and the build as
// ShowPlanXML.Build. The statement texts are typed fields already.
func (b *builder) statementAttributes(st *plan.Statement, el *elem) {
	add := func(name, value string) {
		st.Attributes = append(st.Attributes, plan.Attribute{Name: name, Value: value, Group: groupOther})
	}
	for _, a := range el.attrs {
		switch a.Name.Local {
		case "StatementText", "ParameterizedText":
			continue
		}
		add("Statement."+a.Name.Local, a.Value)
	}
	for _, a := range el.child("StatementSetOptions").attrsOrNil() {
		add("SetOptions."+a.Name.Local, a.Value)
	}
	for i, p := range el.child("Dispatcher").all("ParameterSensitivePredicate") {
		pre := fmt.Sprintf("Dispatcher.ParameterSensitivePredicate[%d].", i)
		for _, a := range p.attrs {
			add(pre+a.Name.Local, a.Value)
		}
		if s := scalarString(p.child("Predicate")); s != "" {
			add(pre+"Predicate", s)
		}
	}
	if b.build != "" {
		add("ShowPlanXML.Build", b.build)
	}
}

// queryPlan reads a QueryPlan element (nil allowed) into the statement: its
// statement-level values and its operator tree, then the plan type.
func (b *builder) queryPlan(st *plan.Statement, qp *elem) error {
	if qp == nil {
		return nil
	}
	b.qps[st] = qp
	// The QueryPlan attributes are kept as statement attributes, named
	// QueryPlan.<attribute> as a nested element's are on a node. The
	// analysis rules read NonParallelPlanReason from them (spec 10).
	for _, a := range qp.attrs {
		st.Attributes = append(st.Attributes, plan.Attribute{Name: "QueryPlan." + a.Name.Local, Value: a.Value, Group: groupOther})
	}
	st.DOP = qp.intAttr("DegreeOfParallelism")
	if qts := qp.child("QueryTimeStats"); qts != nil {
		st.ElapsedMs = qts.numPtr("ElapsedTime")
		st.CPUMs = qts.numPtr("CpuTime")
		st.UdfElapsedMs = qts.numPtr("UdfElapsedTime")
		st.UdfCPUMs = qts.numPtr("UdfCpuTime")
	}
	if mg := qp.child("MemoryGrantInfo"); mg != nil {
		// Attribute names measured on the corpus and lab plans: the grant
		// wait is GrantWaitTime (ms) and the feedback flag is the text of
		// IsMemoryGrantFeedbackAdjusted ("No: First Execution" and the like).
		st.Memory = &plan.MemoryGrant{
			SerialRequiredMemory: mg.numPtr("SerialRequiredMemory"),
			SerialDesiredMemory:  mg.numPtr("SerialDesiredMemory"),
			RequiredMemory:       mg.numPtr("RequiredMemory"),
			DesiredMemory:        mg.numPtr("DesiredMemory"),
			RequestedMemory:      mg.numPtr("RequestedMemory"),
			GrantedMemory:        mg.numPtr("GrantedMemory"),
			MaxUsedMemory:        mg.numPtr("MaxUsedMemory"),
			MaxQueryMemory:       mg.numPtr("MaxQueryMemory"),
			GrantWaitTimeMs:      mg.numPtr("GrantWaitTime"),
			LastRequestedMemory:  mg.numPtr("LastRequestedMemory"),
			FeedbackAdjusted:     mg.str("IsMemoryGrantFeedbackAdjusted"),
		}
	}
	// WaitStats: one Wait per element, longest first (spec 9.6); showplan
	// gives no signal time.
	// A Wait without a readable WaitTimeMs is skipped: it is not a wait of
	// 0 ms, and a measured zero must not be shown for it.
	for _, w := range qp.child("WaitStats").all("Wait") {
		t := w.numPtr("WaitTimeMs")
		if t == nil {
			continue
		}
		st.Waits = append(st.Waits, plan.Wait{Type: w.str("WaitType"), TimeMs: *t, Count: w.num("WaitCount")})
	}
	sort.SliceStable(st.Waits, func(i, j int) bool { return st.Waits[i].TimeMs > st.Waits[j].TimeMs })
	if ts := qp.child("ThreadStat"); ts != nil {
		for _, a := range ts.attrs {
			st.Attributes = append(st.Attributes, plan.Attribute{Name: "ThreadStat." + a.Name.Local, Value: a.Value, Group: groupOther})
		}
		for _, r := range ts.all("ThreadReservation") {
			st.Attributes = append(st.Attributes, plan.Attribute{Name: "ThreadStat.ThreadReservation[" + r.str("NodeId") + "].ReservedThreads", Value: r.str("ReservedThreads"), Group: groupOther})
		}
	}
	// Trace flags: one attribute per kind (compile time or run time), the
	// flags written "value (scope)" and comma separated.
	for _, tfs := range qp.all("TraceFlags") {
		kind := "Runtime"
		if tfs.flag("IsCompileTime") {
			kind = "Compile"
		}
		var flags []string
		for _, tf := range tfs.all("TraceFlag") {
			s := tf.str("Value")
			if sc := tf.str("Scope"); sc != "" {
				s += " (" + sc + ")"
			}
			flags = append(flags, s)
		}
		st.Attributes = append(st.Attributes, plan.Attribute{Name: "TraceFlags." + kind, Value: strings.Join(flags, ", "), Group: groupOther})
	}
	for _, si := range qp.child("OptimizerStatsUsage").all("StatisticsInfo") {
		var parts []string
		for _, k := range []string{"Schema", "Table"} {
			if v := si.str(k); v != "" {
				parts = append(parts, v)
			}
		}
		st.StatsUsage = append(st.StatsUsage, plan.StatsUsage{
			Table: strings.Join(parts, "."), Name: si.str("Statistics"), LastUpdate: si.str("LastUpdate"),
			ModificationCount: si.numPtr("ModificationCount"), SamplingPercent: si.numPtr("SamplingPercent"),
		})
	}
	st.Warnings = append(st.Warnings, readWarnings(qp.child("Warnings"), -1)...)
	st.Parameters = append(st.Parameters, readParameters(qp.child("ParameterList"))...)
	st.MissingIndexes = append(st.MissingIndexes, readMissingIndexes(qp.child("MissingIndexes"))...)
	b.runtime, b.times = false, false
	if root := qp.child("RelOp"); root != nil {
		if err := b.relOp(st, root, nil); err != nil {
			return err
		}
	}
	switch {
	case b.times:
		st.Type = plan.PlanActual
	case b.runtime:
		st.Type = plan.PlanActualNoTimes
	default:
		st.Type = plan.PlanEstimated
	}
	return nil
}

// RelOp attributes mapped to typed Node fields; the others are kept in group Other.
var relOpMapped = map[string]bool{
	"NodeId": true, "PhysicalOp": true, "LogicalOp": true, "EstimatedExecutionMode": true,
	"Parallel": true, "EstimateRows": true, "EstimateRebinds": true, "EstimateRewinds": true,
	"AvgRowSize": true, "TableCardinality": true, "EstimateRowsWithoutRowGoal": true,
	"EstimatedTotalSubtreeCost": true,
}

// Operator element attributes mapped to typed Node fields.
var opMapped = map[string]bool{"Lookup": true}

// RunTimeCountersPerThread attributes mapped to ThreadCounters fields.
var threadMapped = map[string]bool{
	"Thread": true, "ActualRows": true, "ActualExecutions": true, "ActualElapsedms": true,
	"ActualCPUms": true, "ActualLogicalReads": true, "ActualPhysicalReads": true,
	"ActualReadAheads": true, "ActualLobLogicalReads": true, "ActualRowsRead": true,
	"SegmentReads": true, "SegmentSkips": true, "ActualExecutionMode": true,
}

// Children of a RelOp that are not its operator element.
var relOpNonOperator = map[string]bool{
	"OutputList": true, "Warnings": true, "MemoryFractions": true, "RunTimeInformation": true,
	"RunTimePartitionSummary": true, "InternalInfo": true,
}

const groupOther = "Other"

// relOp appends the node of el and, in pre-order, its descendants. It
// refuses the plan past MaxOperatorsPerStatement nodes in st.
func (b *builder) relOp(st *plan.Statement, el *elem, parent *plan.Node) error {
	if len(st.Nodes) >= MaxOperatorsPerStatement {
		return overLimit("plan over the %d operators per statement limit, refused", MaxOperatorsPerStatement)
	}
	n := plan.NewNode()
	n.ID = el.intAttr("NodeId")
	n.PhysicalOp = el.str("PhysicalOp")
	n.LogicalOp = el.str("LogicalOp")
	n.EstimatedMode = el.str("EstimatedExecutionMode")
	n.Parallel = el.flag("Parallel")
	n.Exchange = n.PhysicalOp == "Parallelism"
	if v := el.numPtr("EstimateRows"); v != nil {
		n.EstRows = *v
	} else {
		n.EstRowsUnknown = true
	}
	n.EstRebinds = el.num("EstimateRebinds")
	n.EstRewinds = el.num("EstimateRewinds")
	n.AvgRowSize = el.num("AvgRowSize")
	n.TableCardinality = el.num("TableCardinality")
	n.EstRowsWithoutRowGoal = el.numPtr("EstimateRowsWithoutRowGoal")
	n.SubtreeCost = el.num("EstimatedTotalSubtreeCost")
	for _, a := range el.attrs {
		if !relOpMapped[a.Name.Local] {
			n.Attributes = append(n.Attributes, plan.Attribute{Name: a.Name.Local, Value: a.Value, Group: groupOther})
		}
	}
	if parent != nil {
		n.ParentID = parent.ID
		n.Parent = parent
		parent.ChildIDs = append(parent.ChildIDs, n.ID)
		parent.Children = append(parent.Children, n)
	}
	st.Nodes = append(st.Nodes, n)

	var op *elem
	for _, k := range el.kids {
		switch {
		case k.name == "RunTimeInformation":
			b.runtime = true
			b.threads(n, k)
		case k.name == "Warnings":
			n.Warnings = append(n.Warnings, readWarnings(k, n.ID)...)
		case k.name == "OutputList":
			for _, c := range k.all("ColumnReference") {
				n.OutputList = append(n.OutputList, columnRef(c))
			}
		case k.name == "MemoryFractions":
			for _, a := range k.attrs {
				n.Attributes = append(n.Attributes, plan.Attribute{Name: "MemoryFractions." + a.Name.Local, Value: a.Value, Group: groupOther})
			}
		case op == nil && k.name != "RelOp" && !relOpNonOperator[k.name]:
			op = k
		}
	}
	if op != nil {
		b.operator(n, op)
		n.ImplicitConversion = implicitConversion(n, op)
		for _, dv := range op.child("DefinedValues").all("DefinedValue") {
			if refs := dv.all("ColumnReference"); len(refs) > 0 {
				if b.defines[n] == nil {
					b.defines[n] = map[string]bool{}
				}
				b.defines[n][columnRef(refs[0])] = true
			}
		}
	}
	for _, c := range childRelOps(el) {
		if err := b.relOp(st, c, n); err != nil {
			return err
		}
	}
	return nil
}

// operator reads the operator element of a RelOp (IndexScan, Hash, ...).
func (b *builder) operator(n *plan.Node, op *elem) {
	n.Lookup = op.flag("Lookup")
	for _, a := range op.attrs {
		if !opMapped[a.Name.Local] {
			n.Attributes = append(n.Attributes, plan.Attribute{Name: op.name + "." + a.Name.Local, Value: a.Value, Group: groupOther})
		}
	}
	if obj := op.child("Object"); obj != nil {
		var parts []string
		for _, k := range []string{"Database", "Schema", "Table"} {
			if v := obj.str(k); v != "" {
				parts = append(parts, v)
			}
		}
		n.Object = strings.Join(parts, ".")
		n.Index = obj.str("Index")
		n.Alias = obj.str("Alias")
	}
	for _, k := range op.kids {
		switch k.name {
		case "SeekPredicates", "SeekPredicateNew":
			// An index seek wraps its keys in SeekPredicates; an index spool
			// writes SeekPredicateNew directly under Spool.
			if raw := seekPredicates(k); raw != "" {
				n.Predicates = append(n.Predicates, plan.Predicate{Kind: "seek", Raw: raw})
			}
		case "Predicate", "Residual":
			if raw := scalarString(k); raw != "" {
				n.Predicates = append(n.Predicates, plan.Predicate{Kind: "residual", Raw: raw})
			}
		case "ProbeResidual":
			if raw := scalarString(k); raw != "" {
				n.Predicates = append(n.Predicates, plan.Predicate{Kind: "probeResidual", Raw: raw})
			}
		case "HashKeysBuild", "HashKeysProbe", "OuterReferences":
			kind := map[string]string{"HashKeysBuild": "hashKeysBuild", "HashKeysProbe": "hashKeysProbe", "OuterReferences": "outerReferences"}[k.name]
			if raw := columnList(k); raw != "" {
				n.Predicates = append(n.Predicates, plan.Predicate{Kind: kind, Raw: raw})
			}
		}
	}
}

// threads reads the RunTimeCountersPerThread of a RunTimeInformation element.
func (b *builder) threads(n *plan.Node, rti *elem) {
	sums := map[string]**float64{
		"ActualLogicalReads":    &n.LogicalReads,
		"ActualPhysicalReads":   &n.PhysicalReads,
		"ActualReadAheads":      &n.ReadAheadReads,
		"ActualLobLogicalReads": &n.LobLogicalReads,
		"ActualRowsRead":        &n.RowsRead,
		"SegmentReads":          &n.SegmentReads,
		"SegmentSkips":          &n.SegmentSkips,
	}
	for _, t := range rti.all("RunTimeCountersPerThread") {
		tc := plan.ThreadCounters{
			Thread:          t.intAttr("Thread"),
			RowsUnknown:     t.numPtr("ActualRows") == nil,
			Rows:            t.num("ActualRows"),
			Executions:      t.num("ActualExecutions"),
			ElapsedMs:       t.numPtr("ActualElapsedms"),
			CPUMs:           t.numPtr("ActualCPUms"),
			LogicalReads:    t.numPtr("ActualLogicalReads"),
			PhysicalReads:   t.numPtr("ActualPhysicalReads"),
			ReadAheadReads:  t.numPtr("ActualReadAheads"),
			LobLogicalReads: t.numPtr("ActualLobLogicalReads"),
			RowsRead:        t.numPtr("ActualRowsRead"),
			SegmentReads:    t.numPtr("SegmentReads"),
			SegmentSkips:    t.numPtr("SegmentSkips"),
			Mode:            t.str("ActualExecutionMode"),
		}
		if tc.ElapsedMs != nil {
			b.times = true
		}
		if n.ActualMode == "" {
			n.ActualMode = tc.Mode
		}
		for name, dst := range sums {
			if v := t.numPtr(name); v != nil {
				if *dst == nil {
					*dst = new(float64)
				}
				**dst += *v
			}
		}
		for _, a := range t.attrs {
			if !threadMapped[a.Name.Local] {
				n.Attributes = append(n.Attributes, plan.Attribute{
					Name:  fmt.Sprintf("RunTimeCountersPerThread[%d].%s", tc.Thread, a.Name.Local),
					Value: a.Value,
					Group: groupOther,
				})
			}
		}
		n.Threads = append(n.Threads, tc)
	}
	n.BusiestThread = busiestThread(n.Threads)
}

// childRelOps returns the RelOp elements nested in el without crossing
// another RelOp, as extract.py child_relops does: RelOps sit inside operator
// elements (NestedLoops, Hash, ...) and inside scalar subqueries.
func childRelOps(el *elem) []*elem {
	var out []*elem
	var walk func(*elem)
	walk = func(e *elem) {
		for _, k := range e.kids {
			if k.name == "RelOp" {
				out = append(out, k)
			} else {
				walk(k)
			}
		}
	}
	walk(el)
	return out
}

// readWarnings turns a Warnings element into warnings: one per attribute
// (NoJoinPredicate="true") and one per child element (SpillToTempDb, ...),
// the message giving the element's attributes as written.
func readWarnings(w *elem, nodeID int) []plan.Warning {
	if w == nil {
		return nil
	}
	var out []plan.Warning
	for _, a := range w.attrs {
		out = append(out, plan.Warning{Kind: a.Name.Local, Message: a.Name.Local + "=" + a.Value, NodeID: nodeID})
	}
	for _, k := range w.kids {
		var parts []string
		for _, a := range k.attrs {
			parts = append(parts, a.Name.Local+"="+a.Value)
		}
		out = append(out, plan.Warning{Kind: k.name, Message: strings.Join(parts, ", "), NodeID: nodeID})
	}
	return out
}

// readParameters reads the ParameterList of a QueryPlan. An estimated plan
// has no ParameterRuntimeValue, so Runtime stays empty.
func readParameters(pl *elem) []plan.Parameter {
	var out []plan.Parameter
	for _, c := range pl.all("ColumnReference") {
		out = append(out, plan.Parameter{
			Name:     c.str("Column"),
			Type:     c.str("ParameterDataType"),
			Compiled: c.str("ParameterCompiledValue"),
			Runtime:  c.str("ParameterRuntimeValue"),
		})
		p := &out[len(out)-1]
		p.Differs = p.Compiled != "" && p.Runtime != "" && p.Compiled != p.Runtime
	}
	return out
}

// readMissingIndexes reads the MissingIndexes of a QueryPlan, one entry per
// MissingIndex, columns by usage, brackets removed. No DDL is built (9.7).
func readMissingIndexes(mis *elem) []plan.MissingIndex {
	var out []plan.MissingIndex
	for _, g := range mis.all("MissingIndexGroup") {
		for _, mi := range g.all("MissingIndex") {
			var parts []string
			for _, k := range []string{"Database", "Schema", "Table"} {
				if v := mi.str(k); v != "" {
					parts = append(parts, v)
				}
			}
			m := plan.MissingIndex{Impact: g.num("Impact"), Table: strings.Join(parts, "."), Equality: []string{}, Inequality: []string{}, Include: []string{}}
			for _, cg := range mi.all("ColumnGroup") {
				var cols []string
				for _, c := range cg.all("Column") {
					cols = append(cols, unbracket(c.str("Name")))
				}
				switch cg.str("Usage") {
				case "EQUALITY":
					m.Equality = append(m.Equality, cols...)
				case "INEQUALITY":
					m.Inequality = append(m.Inequality, cols...)
				case "INCLUDE":
					m.Include = append(m.Include, cols...)
				}
			}
			out = append(out, m)
		}
	}
	return out
}

// scalarString returns the ScalarString of the ScalarOperator under el.
func scalarString(el *elem) string {
	if so := el.child("ScalarOperator"); so != nil {
		return so.str("ScalarString")
	}
	return ""
}

// columnRef formats a ColumnReference as SSMS does:
// [db].[schema].[table].[column], followed by "as [alias].[column]" when the
// reference has an alias.
func columnRef(c *elem) string {
	col := c.str("Column")
	if col != "" && !strings.HasPrefix(col, "[") {
		col = "[" + col + "]"
	}
	var parts []string
	for _, k := range []string{"Database", "Schema", "Table"} {
		if v := c.str(k); v != "" {
			parts = append(parts, v)
		}
	}
	parts = append(parts, col)
	s := strings.Join(parts, ".")
	if alias := c.str("Alias"); alias != "" {
		s += " as " + alias + "." + col
	}
	return s
}

func columnList(el *elem) string {
	var cols []string
	for _, c := range el.all("ColumnReference") {
		cols = append(cols, columnRef(c))
	}
	return strings.Join(cols, ", ")
}

var scanOps = map[string]string{"EQ": "=", "GE": ">=", "GT": ">", "LE": "<=", "LT": "<", "NE": "<>"}

// seekPredicates formats a SeekPredicates element as SSMS shows it:
// Seek Keys[1]: Prefix: col = Scalar Operator(expr), Start: ...
// A RelOp nested in it is not searched: its keys are its own.
func seekPredicates(sp *elem) string {
	var keys []string
	var collect func(*elem)
	collect = func(e *elem) {
		var ranges []string
		for _, part := range e.kids {
			rc, rx := part.child("RangeColumns"), part.child("RangeExpressions")
			if rc == nil {
				continue
			}
			var cols, exprs []string
			for _, c := range rc.all("ColumnReference") {
				cols = append(cols, columnRef(c))
			}
			if rx != nil {
				for _, so := range rx.all("ScalarOperator") {
					exprs = append(exprs, "Scalar Operator("+so.str("ScalarString")+")")
				}
			}
			op := part.str("ScanType")
			if s, ok := scanOps[op]; ok {
				op = s
			}
			var terms []string
			for i, c := range cols {
				t := c + " " + op
				if i < len(exprs) {
					t += " " + exprs[i]
				}
				terms = append(terms, t)
			}
			label := part.name
			if label == "StartRange" {
				label = "Start"
			} else if label == "EndRange" {
				label = "End"
			}
			ranges = append(ranges, label+": "+strings.Join(terms, ", "))
		}
		if len(ranges) > 0 {
			keys = append(keys, fmt.Sprintf("Seek Keys[%d]: %s", len(keys)+1, strings.Join(ranges, ", ")))
			return
		}
		for _, k := range e.kids {
			// What a nested operator seeks belongs to it.
			if k.name != "RelOp" {
				collect(k)
			}
		}
	}
	collect(sp)
	return strings.Join(keys, ", ")
}

// busiestThread returns the worker thread with the most actual rows, the
// lowest thread number on a tie, or nil when there are fewer than two
// worker threads or none returned a row. Thread 0, the coordinator, is left
// out, as in the parallel-skew rule: its rows are not the branch's work.
func busiestThread(ts []plan.ThreadCounters) *int {
	workers := 0
	best := -1
	var most float64
	for _, t := range ts {
		if t.Thread == 0 {
			continue
		}
		workers++
		if t.Rows > most || (t.Rows == most && most > 0 && t.Thread < best) {
			best, most = t.Thread, t.Rows
		}
	}
	if workers < 2 || best < 0 {
		return nil
	}
	return &best
}

// computeOutputSources fills OutputSources: for each OutputList column of a
// node, the operator below that produces it (spec 9.5 links the column to
// it). The column is followed down from the node through the children that
// output it. It stops at an operator whose DefinedValues define it, which
// is the source (-1 when it is the node itself, as a column redefined under
// the same name is the node's own). Otherwise the source is the last
// operator on that path: none of its children outputs the column, or more
// than one does and the path cannot tell which (-1 when that is the node).
// A child that does not output the column is never searched, so a column
// is never linked into an unrelated branch. defines holds, per node, the columns its
// DefinedValues define. Nodes are decided bottom-up (st.Nodes is in
// pre-order, read backwards), each column of a node from its child's
// decision for it, so the pass is linear in the OutputList entries.
func computeOutputSources(st *plan.Statement, defines map[*plan.Node]map[string]bool) {
	// arrive holds, for a node whose parent is not decided yet, the source
	// of each of its columns as seen from above: itself when it defines
	// the column or when the path down cannot go on, otherwise its child's.
	arrive := map[*plan.Node]map[string]int{}
	type outputBy struct {
		child *plan.Node
		count int
	}
	for i := len(st.Nodes) - 1; i >= 0; i-- {
		n := st.Nodes[i]
		by := map[string]outputBy{}
		for _, c := range n.Children {
			for _, col := range c.OutputList {
				// A child listing a column twice outputs it once.
				if e := by[col]; e.child != c {
					by[col] = outputBy{c, e.count + 1}
				}
			}
		}
		n.OutputSources = make([]int, len(n.OutputList))
		mine := make(map[string]int, len(n.OutputList))
		for k, col := range n.OutputList {
			e := by[col]
			switch {
			case defines[n][col]:
				// Redefined here: n's own, the source of its parent.
				n.OutputSources[k] = -1
				mine[col] = n.ID
			case e.count == 1:
				// Output by one child: the source is where the path
				// from that child ends.
				n.OutputSources[k] = arrive[e.child][col]
				mine[col] = arrive[e.child][col]
			default:
				// No child or several: the path ends at n.
				n.OutputSources[k] = -1
				mine[col] = n.ID
			}
		}
		for _, c := range n.Children {
			delete(arrive, c)
		}
		arrive[n] = mine
	}
}

// implicitConversion reports whether a predicate of n or a defined value of
// its operator element op holds CONVERT_IMPLICIT. A defined value is read
// from its own ScalarString, which writes the whole expression, so a RelOp
// nested in a subquery is not searched.
func implicitConversion(n *plan.Node, op *elem) bool {
	const mark = "CONVERT_IMPLICIT("
	for _, p := range n.Predicates {
		if strings.Contains(p.Raw, mark) {
			return true
		}
	}
	for _, dv := range op.child("DefinedValues").all("DefinedValue") {
		if so := dv.child("ScalarOperator"); so != nil && strings.Contains(so.str("ScalarString"), mark) {
			return true
		}
	}
	return false
}
