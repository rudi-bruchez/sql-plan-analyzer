// Package plan holds the engine-neutral execution plan model. The JSON field
// names are the API and the output of the -format json mode.
package plan

import "encoding/json"

// Engine names the database engine a plan comes from.
type Engine string

const (
	EngineSQLServer Engine = "sqlserver"
	EnginePostgres  Engine = "postgres"
)

// PlanType tells how much was measured.
type PlanType string

const (
	PlanEstimated     PlanType = "estimated"
	PlanActual        PlanType = "actual"
	PlanActualNoTimes PlanType = "actualNoTimes"
)

// Severity of a finding.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// Plan is one plan file.
type Plan struct {
	Engine        Engine       `json:"engine"`
	Source        string       `json:"source"`
	CompanionText string       `json:"companionText"`
	Statements    []*Statement `json:"statements"`
	// Weight is the live heap the plan took when it was loaded in the
	// child process (internal/probe), in bytes: what the registry counts
	// toward its cap on held memory. 0 when no child measured it.
	Weight int64 `json:"-"`
}

// Statement is one statement of a plan.
type Statement struct {
	Index         int    `json:"index"`
	ID            int    `json:"id"`
	ParentIndex   int    `json:"parentIndex"`
	Kind          string `json:"kind"`
	Text          string `json:"text"`
	TextTruncated bool   `json:"textTruncated"`
	TextSource    string `json:"textSource"`
	// TextOffset is the byte offset of Text in the plan's CompanionText
	// when TextSource is "companion" (spec 9.8), so that the text window
	// can mark the statement in the batch. Not part of the JSON: the server
	// answers it as a position in the batch text it sends.
	TextOffset                int      `json:"-"`
	Type                      PlanType `json:"type"`
	ElapsedMs                 *float64 `json:"elapsedMs"`
	CPUMs                     *float64 `json:"cpuMs"`
	UdfElapsedMs              *float64 `json:"udfElapsedMs"`
	UdfCPUMs                  *float64 `json:"udfCpuMs"`
	DOP                       int      `json:"dop"`
	EstimatedCost             float64  `json:"estimatedCost"`
	QueryHash                 string   `json:"queryHash"`
	QueryPlanHash             string   `json:"queryPlanHash"`
	StatementSqlHandle        string   `json:"statementSqlHandle"`
	ParentObjectID            string   `json:"parentObjectId"`
	DatabaseContextSettingsID string   `json:"databaseContextSettingsId"`
	ParameterizationType      string   `json:"parameterizationType"`
	ParameterizedText         string   `json:"parameterizedText"`
	AutoParameterized         bool     `json:"autoParameterized"`

	Nodes             []*Node  `json:"nodes"`
	UnattributedCPUMs *float64 `json:"unattributedCpuMs"`
	// UnattributedCPUShare is the unattributed CPU over CpuTime, the rest
	// of the CPU share column (spec 8.1.5); nil when the share basis is not
	// CpuTime or there is no unattributed CPU row.
	UnattributedCPUShare *float64 `json:"unattributedCpuShare"`
	// UnattributedCPUListed: the unattributed CPU row is shown (Top
	// Operations, Overview, text output): counters consistent and the value
	// at least 0. A small negative value from rounding is never shown
	// (spec 8.1.2).
	UnattributedCPUListed bool        `json:"unattributedCpuListed"`
	CountersInconsistent  bool        `json:"countersInconsistent"`
	ArithmeticWarning     bool        `json:"arithmeticWarning"`
	ShareBasis            string      `json:"shareBasis"`
	Attributes            []Attribute `json:"attributes"`
	Waits                 []Wait      `json:"waits"`
	// WaitTotalMs is the sum of the wait times; nil when the plan reports
	// no wait. WaitRatio is that total over ElapsedMs (spec 8.1.5): waits
	// add up over threads, so it can exceed 1 and is never a share of the
	// elapsed time; nil without waits or without a positive elapsed time.
	WaitTotalMs *float64 `json:"waitTotalMs"`
	WaitRatio   *float64 `json:"waitRatio"`
	// PlanForced: QueryPlan UsePlan="1", a plan forced by a USE PLAN hint
	// or by Query Store; the plan does not say which (spec 9.6).
	PlanForced bool         `json:"planForced"`
	Memory     *MemoryGrant `json:"memory"`
	// RowsReturned is the root's actual rows, or, when the root has no
	// counters (a Compute Scalar), those of the first operator down its
	// first-child line that has them; nil on an estimated plan or when none
	// has counters.
	RowsReturned *float64 `json:"rowsReturned"`
	// NonDefaultSetOptions names the SET options whose value differs from
	// analysis.SetOptionDefaults, in plan order (analysis.MarkSetOptions).
	NonDefaultSetOptions []string `json:"nonDefaultSetOptions"`
	// MemoryOperators are the operators with a memory fraction (sorts,
	// hashes, exchanges, spools), in node order, for the Overview.
	MemoryOperators []MemoryOperator `json:"memoryOperators"`
	StatsUsage      []StatsUsage     `json:"statsUsage"`
	Parameters      []Parameter      `json:"parameters"`
	MissingIndexes  []MissingIndex   `json:"missingIndexes"`
	Warnings        []Warning        `json:"warnings"`
	Findings        []Finding        `json:"findings"`
	Tabs            Tabs             `json:"tabs"`
}

// NewStatement returns a statement with ParentIndex -1 and empty slices.
func NewStatement() *Statement {
	return &Statement{
		ParentIndex:          -1,
		Nodes:                []*Node{},
		Attributes:           []Attribute{},
		Waits:                []Wait{},
		StatsUsage:           []StatsUsage{},
		Parameters:           []Parameter{},
		MissingIndexes:       []MissingIndex{},
		MemoryOperators:      []MemoryOperator{},
		NonDefaultSetOptions: []string{},
		Warnings:             []Warning{},
		Findings:             []Finding{},
		Tabs:                 NewTabs(),
	}
}

// Root returns the first node (the root of the operator tree), or nil.
func (s *Statement) Root() *Node {
	if len(s.Nodes) == 0 {
		return nil
	}
	return s.Nodes[0]
}

// Node returns the node with the given id, or nil.
func (s *Statement) Node(id int) *Node {
	for _, n := range s.Nodes {
		if n.ID == id {
			return n
		}
	}
	return nil
}

// Node is one operator of a plan.
type Node struct {
	ID       int     `json:"id"`
	ParentID int     `json:"parentId"`
	ChildIDs []int   `json:"children"`
	Children []*Node `json:"-"`
	Parent   *Node   `json:"-"`

	PhysicalOp string `json:"physicalOp"`
	LogicalOp  string `json:"logicalOp"`
	Object     string `json:"object"`
	Index      string `json:"index"`
	Alias      string `json:"alias"`

	EstimatedMode string `json:"estimatedMode"`
	ActualMode    string `json:"actualMode"`
	Parallel      bool   `json:"parallel"`
	Exchange      bool   `json:"exchange"`

	EstRows float64 `json:"estRows"`
	// EstRowsUnknown: EstimateRows is absent or not a readable finite
	// number. EstRows and EstTotalRows are then 0 and shown as not
	// available, never as an estimate of 0 rows.
	EstRowsUnknown         bool     `json:"estRowsUnknown,omitempty"`
	EstExecutions          float64  `json:"estExecutions"`
	EstTotalRows           float64  `json:"estTotalRows"`
	ActualTotalRows        *float64 `json:"actualTotalRows"`
	Executions             *float64 `json:"executions"`
	ActualRowsPerExecution *float64 `json:"actualRowsPerExecution"`
	NotExecuted            bool     `json:"notExecuted"`
	ErrorFactor            *float64 `json:"errorFactor"`

	SelfElapsedMs             *float64 `json:"selfElapsedMs"`
	SelfCPUMs                 *float64 `json:"selfCpuMs"`
	ExchangeRawElapsedMs      *float64 `json:"exchangeRawElapsedMs"`
	UnexplainedExchangeWaitMs *float64 `json:"unexplainedExchangeWaitMs"`
	// ExchangeWaitListed: the unexplained exchange wait exceeds 10 % of the
	// statement elapsed, so Top Operations lists it as its own row (spec
	// 8.1.2). The text output and the page both read this flag.
	ExchangeWaitListed bool `json:"exchangeWaitListed"`

	EstRebinds            float64  `json:"estRebinds"`
	EstRewinds            float64  `json:"estRewinds"`
	AvgRowSize            float64  `json:"avgRowSize"`
	TableCardinality      float64  `json:"tableCardinality"`
	EstRowsWithoutRowGoal *float64 `json:"estRowsWithoutRowGoal"`
	Lookup                bool     `json:"lookup"`

	Predicates []Predicate `json:"predicates"`

	SubtreeCost   float64  `json:"subtreeCost"`
	OwnCost       *float64 `json:"ownCost"`
	CPUShare      *float64 `json:"cpuShare"`
	IOShare       *float64 `json:"ioShare"`
	CombinedShare *float64 `json:"combinedShare"`

	SegmentCPUMs     *float64 `json:"segmentCpuMs"`
	SegmentElapsedMs *float64 `json:"segmentElapsedMs"`
	SegmentRows      *float64 `json:"segmentRows"`
	SegmentDataBytes *float64 `json:"segmentDataBytes"`
	DataBytes        *float64 `json:"dataBytes"`

	// Data volume shares (spec 9.7): the node's value over the sum of that
	// value over the statement's operators; nil when the value is unknown or
	// the sum is 0. The segment shares are the sums of these over the
	// subtree, so they have the same denominators and add up.
	ActualRowsShare       *float64 `json:"actualRowsShare"`
	RowsReadShare         *float64 `json:"rowsReadShare"`
	DataBytesShare        *float64 `json:"dataBytesShare"`
	SegmentRowsShare      *float64 `json:"segmentRowsShare"`
	SegmentRowsRead       *float64 `json:"segmentRowsRead"`
	SegmentRowsReadShare  *float64 `json:"segmentRowsReadShare"`
	SegmentDataBytesShare *float64 `json:"segmentDataBytesShare"`

	// Sums over the subtree, for a collapsed subtree of the diagram (spec
	// 9.4): nil when no operator of the subtree has the value.
	SegmentLogicalReads  *float64 `json:"segmentLogicalReads"`
	SegmentCPUShare      *float64 `json:"segmentCpuShare"`
	SegmentIOShare       *float64 `json:"segmentIoShare"`
	SegmentCombinedShare *float64 `json:"segmentCombinedShare"`

	LogicalReads    *float64 `json:"logicalReads"`
	PhysicalReads   *float64 `json:"physicalReads"`
	ReadAheadReads  *float64 `json:"readAheadReads"`
	LobLogicalReads *float64 `json:"lobLogicalReads"`
	RowsRead        *float64 `json:"rowsRead"`
	SegmentReads    *float64 `json:"segmentReads"`
	SegmentSkips    *float64 `json:"segmentSkips"`

	Threads []ThreadCounters `json:"threads"`
	// BusiestThread is the worker thread (not thread 0, the coordinator)
	// with the most actual rows, the lowest number on a tie; nil when the
	// node has fewer than two worker threads or none returned a row. The
	// properties panel marks it in the per-thread table (spec 9.5).
	BusiestThread *int `json:"busiestThread"`
	// OutputList holds the columns of the RelOp's OutputList, written as
	// SSMS writes them (columnRef).
	OutputList []string `json:"outputList"`
	// OutputSources gives, for each OutputList column, the id of the
	// operator it comes from. The column is followed down through the
	// single child that outputs it, and the walk stops at an operator whose
	// DefinedValues define it, which is the source. When no child outputs
	// the column, or more than one does, the source is the last operator on
	// the path. The value is -1 when that operator is the node itself.
	OutputSources []int `json:"outputSources"`
	// ImplicitConversion: a predicate or a defined value of the node holds
	// CONVERT_IMPLICIT (spec 9.5 highlights it).
	ImplicitConversion bool        `json:"implicitConversion"`
	Warnings           []Warning   `json:"warnings"`
	Attributes         []Attribute `json:"attributes"`
}

// NewNode returns a node with ParentID -1 and empty slices.
func NewNode() *Node {
	return &Node{
		ParentID:   -1,
		ChildIDs:   []int{},
		Predicates: []Predicate{},
		Threads:    []ThreadCounters{},
		Warnings:   []Warning{},
		Attributes: []Attribute{},
	}
}

// ThreadCounters holds the actual counters of one thread of a node.
type ThreadCounters struct {
	Thread int     `json:"thread"`
	Rows   float64 `json:"rows"`
	// RowsUnknown: ActualRows is absent or not a readable finite number;
	// Rows is then 0 and the node has no actual rows.
	RowsUnknown     bool     `json:"rowsUnknown,omitempty"`
	Executions      float64  `json:"executions"`
	ElapsedMs       *float64 `json:"elapsedMs"`
	CPUMs           *float64 `json:"cpuMs"`
	LogicalReads    *float64 `json:"logicalReads"`
	PhysicalReads   *float64 `json:"physicalReads"`
	ReadAheadReads  *float64 `json:"readAheadReads"`
	LobLogicalReads *float64 `json:"lobLogicalReads"`
	RowsRead        *float64 `json:"rowsRead"`
	SegmentReads    *float64 `json:"segmentReads"`
	SegmentSkips    *float64 `json:"segmentSkips"`
	Mode            string   `json:"mode"`
}

// Predicate kinds: seek, residual, probeResidual, hashKeysBuild,
// hashKeysProbe, outerReferences. Formatted is filled by a later task.
type Predicate struct {
	Kind      string `json:"kind"`
	Raw       string `json:"raw"`
	Formatted string `json:"formatted"`
}

// Attribute is one value shown in a properties grid. Name is the showplan
// attribute name, or Element.Attribute for a nested element.
type Attribute struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Unit  string `json:"unit"`
	Group string `json:"group"`
}

// Warning is a warning reported by the engine. NodeID is -1 for the statement.
type Warning struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	NodeID  int    `json:"nodeId"`
}

// Finding is the result of an analysis rule. NodeID is -1 for the statement.
type Finding struct {
	RuleID      string   `json:"ruleId"`
	Severity    Severity `json:"severity"`
	NodeID      int      `json:"nodeId"`
	Message     string   `json:"message"`
	Explanation string   `json:"explanation"`
}

// Wait is one wait type of the statement.
type Wait struct {
	Type   string  `json:"type"`
	TimeMs float64 `json:"timeMs"`
	Count  float64 `json:"count"`
}

// MemoryGrant mirrors MemoryGrantInfo. Sizes are in KB, GrantWaitTimeMs in
// milliseconds, FeedbackAdjusted is the attribute text as written.
type MemoryGrant struct {
	SerialRequiredMemory *float64 `json:"serialRequiredMemory"`
	SerialDesiredMemory  *float64 `json:"serialDesiredMemory"`
	RequiredMemory       *float64 `json:"requiredMemory"`
	DesiredMemory        *float64 `json:"desiredMemory"`
	RequestedMemory      *float64 `json:"requestedMemory"`
	GrantedMemory        *float64 `json:"grantedMemory"`
	MaxUsedMemory        *float64 `json:"maxUsedMemory"`
	MaxQueryMemory       *float64 `json:"maxQueryMemory"`
	GrantWaitTimeMs      *float64 `json:"grantWaitTimeMs"`
	LastRequestedMemory  *float64 `json:"lastRequestedMemory"`
	FeedbackAdjusted     string   `json:"feedbackAdjusted"`
	// UsedFraction is MaxUsedMemory over GrantedMemory (measured); nil
	// when either is missing or nothing was granted.
	UsedFraction *float64 `json:"usedFraction"`
}

// MemoryOperator is an operator that takes part of the memory grant: its
// memory fractions as the plan gives them, the memory it used summed over
// threads (UsedMemoryGrant, KB, actual plans only) and that use over the
// statement's granted memory.
type MemoryOperator struct {
	NodeID         int      `json:"nodeId"`
	FractionInput  *float64 `json:"fractionInput"`
	FractionOutput *float64 `json:"fractionOutput"`
	UsedKB         *float64 `json:"usedKb"`
	UsedOfGrant    *float64 `json:"usedOfGrant"`
}

// StatsUsage is one statistics object used by the optimizer.
type StatsUsage struct {
	Table             string   `json:"table"`
	Name              string   `json:"name"`
	LastUpdate        string   `json:"lastUpdate"`
	ModificationCount *float64 `json:"modificationCount"`
	SamplingPercent   *float64 `json:"samplingPercent"`
	// Old, HighModifications and LowSampling are the Overview's highlights
	// (spec 9.6), decided by analysis.MarkStatistics with the thresholds of
	// plan/analysis/thresholds.go; false when the value is unknown.
	Old               bool `json:"old"`
	HighModifications bool `json:"highModifications"`
	LowSampling       bool `json:"lowSampling"`
}

// Parameter is one parameter of the statement.
type Parameter struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Compiled string `json:"compiled"`
	Runtime  string `json:"runtime"`
	// Differs: both values are given and they are not the same text.
	Differs bool `json:"differs"`
}

// MissingIndex is one missing index suggestion.
type MissingIndex struct {
	Impact     float64  `json:"impact"`
	Table      string   `json:"table"`
	Equality   []string `json:"equality"`
	Inequality []string `json:"inequality"`
	Include    []string `json:"include"`
}

// Tabs holds the contents of the secondary tabs.
type Tabs struct {
	QueryColumns  []QueryColumn  `json:"queryColumns"`
	Joins         []JoinEdge     `json:"joins"`
	JoinInstances []JoinInstance `json:"joinInstances"`
	Expressions   []Expression   `json:"expressions"`
	TableIO       []TableIO      `json:"tableIo"`
}

// NewTabs returns empty tabs.
func NewTabs() Tabs {
	return Tabs{
		QueryColumns:  []QueryColumn{},
		Joins:         []JoinEdge{},
		JoinInstances: []JoinInstance{},
		Expressions:   []Expression{},
		TableIO:       []TableIO{},
	}
}

type QueryColumn struct {
	Column     string  `json:"column"`
	Table      string  `json:"table"`
	Alias      string  `json:"alias"`
	NodeID     int     `json:"nodeId"`
	Index      string  `json:"index"`
	FromLookup bool    `json:"fromLookup"`
	EstRows    float64 `json:"estRows"`
	// EstRowsUnknown: the operator's EstimateRows is not available.
	EstRowsUnknown bool `json:"estRowsUnknown,omitempty"`
}

// JoinEdge: an instance is the alias, or table#nodeId without alias.
type JoinEdge struct {
	LeftInstance  string `json:"leftInstance"`
	RightInstance string `json:"rightInstance"`
	LeftColumn    string `json:"leftColumn"`
	RightColumn   string `json:"rightColumn"`
	JoinKind      string `json:"joinKind"`
	NodeID        int    `json:"nodeId"`
}

// JoinInstance is one box of the join diagram: a table or an indexed view
// read by the plan, named as JoinEdge names its ends, with the first node
// that reads it. A table read but joined to nothing still has its box.
type JoinInstance struct {
	Name   string `json:"name"`
	Table  string `json:"table"`
	NodeID int    `json:"nodeId"`
}

type Expression struct {
	Name         string   `json:"name"`
	NodeID       int      `json:"nodeId"`
	Text         string   `json:"text"`
	References   []string `json:"references"`
	ReferencedBy []string `json:"referencedBy"`
}

type TableIO struct {
	Object          string  `json:"object"`
	LogicalReads    float64 `json:"logicalReads"`
	PhysicalReads   float64 `json:"physicalReads"`
	ReadAheadReads  float64 `json:"readAheadReads"`
	LobLogicalReads float64 `json:"lobLogicalReads"`
	SegmentReads    float64 `json:"segmentReads"`
	SegmentSkips    float64 `json:"segmentSkips"`
}

// The MarshalJSON methods below make the zero value safe: every nil slice is
// written as [], never null. Pointer fields stay null on purpose (not
// available). The alias type drops the methods and avoids recursion.

func (p Plan) MarshalJSON() ([]byte, error) {
	type alias Plan
	a := alias(p)
	if a.Statements == nil {
		a.Statements = []*Statement{}
	}
	return json.Marshal(a)
}

func (s Statement) MarshalJSON() ([]byte, error) {
	type alias Statement
	a := alias(s)
	if a.Nodes == nil {
		a.Nodes = []*Node{}
	}
	if a.Attributes == nil {
		a.Attributes = []Attribute{}
	}
	if a.Waits == nil {
		a.Waits = []Wait{}
	}
	if a.StatsUsage == nil {
		a.StatsUsage = []StatsUsage{}
	}
	if a.Parameters == nil {
		a.Parameters = []Parameter{}
	}
	if a.MemoryOperators == nil {
		a.MemoryOperators = []MemoryOperator{}
	}
	if a.NonDefaultSetOptions == nil {
		a.NonDefaultSetOptions = []string{}
	}
	if a.MissingIndexes == nil {
		a.MissingIndexes = []MissingIndex{}
	}
	if a.Warnings == nil {
		a.Warnings = []Warning{}
	}
	if a.Findings == nil {
		a.Findings = []Finding{}
	}
	return json.Marshal(a)
}

func (n Node) MarshalJSON() ([]byte, error) {
	type alias Node
	a := alias(n)
	if a.ChildIDs == nil {
		a.ChildIDs = []int{}
	}
	if a.Predicates == nil {
		a.Predicates = []Predicate{}
	}
	if a.Threads == nil {
		a.Threads = []ThreadCounters{}
	}
	if a.OutputList == nil {
		a.OutputList = []string{}
	}
	if a.OutputSources == nil {
		a.OutputSources = []int{}
	}
	if a.Warnings == nil {
		a.Warnings = []Warning{}
	}
	if a.Attributes == nil {
		a.Attributes = []Attribute{}
	}
	return json.Marshal(a)
}

func (t Tabs) MarshalJSON() ([]byte, error) {
	type alias Tabs
	a := alias(t)
	if a.QueryColumns == nil {
		a.QueryColumns = []QueryColumn{}
	}
	if a.Joins == nil {
		a.Joins = []JoinEdge{}
	}
	if a.JoinInstances == nil {
		a.JoinInstances = []JoinInstance{}
	}
	if a.Expressions == nil {
		a.Expressions = []Expression{}
	}
	if a.TableIO == nil {
		a.TableIO = []TableIO{}
	}
	return json.Marshal(a)
}

func (m MissingIndex) MarshalJSON() ([]byte, error) {
	type alias MissingIndex
	a := alias(m)
	if a.Equality == nil {
		a.Equality = []string{}
	}
	if a.Inequality == nil {
		a.Inequality = []string{}
	}
	if a.Include == nil {
		a.Include = []string{}
	}
	return json.Marshal(a)
}

func (e Expression) MarshalJSON() ([]byte, error) {
	type alias Expression
	a := alias(e)
	if a.References == nil {
		a.References = []string{}
	}
	if a.ReferencedBy == nil {
		a.ReferencedBy = []string{}
	}
	return json.Marshal(a)
}
