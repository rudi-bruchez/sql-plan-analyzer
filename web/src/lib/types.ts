// The JSON of the API, field for field: plan/model.go (Plan, Statement, Node
// and what they hold), internal/layout (Result) and internal/server
// (PlanItem, PlanSummary, StatementResponse). A Go pointer is number | null
// here: null means "not available", never zero. A change in the Go structs
// is a change here.

export type Engine = 'sqlserver' | 'postgres';
export type PlanType = 'estimated' | 'actual' | 'actualNoTimes';
export type Severity = 'info' | 'warning' | 'critical';
export type Orientation = 'rtl' | 'ttb';

export interface Plan {
  engine: Engine;
  source: string;
  companionText: string;
  statements: Statement[];
}

export interface Statement {
  index: number;
  id: number;
  parentIndex: number;
  kind: string;
  text: string;
  textTruncated: boolean;
  textSource: string;
  type: PlanType;
  elapsedMs: number | null;
  cpuMs: number | null;
  udfElapsedMs: number | null;
  udfCpuMs: number | null;
  dop: number;
  estimatedCost: number;
  queryHash: string;
  queryPlanHash: string;
  statementSqlHandle: string;
  parentObjectId: string;
  databaseContextSettingsId: string;
  parameterizationType: string;
  parameterizedText: string;
  autoParameterized: boolean;

  nodes: Node[];
  unattributedCpuMs: number | null;
  /** The unattributed CPU over CpuTime; null on another share basis. */
  unattributedCpuShare: number | null;
  /** The unattributed CPU row is shown: counters consistent and the value at least 0 (Go decides). */
  unattributedCpuListed: boolean;
  countersInconsistent: boolean;
  arithmeticWarning: boolean;
  shareBasis: string;
  attributes: Attribute[];
  waits: Wait[];
  /** Sum of the wait times; null without waits (Go). */
  waitTotalMs: number | null;
  /** Wait total over elapsed, a ratio that can exceed 1 (spec 8.1.5); null without waits or elapsed (Go). */
  waitRatio: number | null;
  /** QueryPlan UsePlan="1": a USE PLAN hint or Query Store forced the plan (Go). */
  planForced: boolean;
  /** The root's actual rows, or the first operator's down the first-child line when the root has no counters (Go). */
  rowsReturned: number | null;
  /** SET options whose value is not the default (Go: analysis.SetOptionDefaults). */
  nonDefaultSetOptions: string[];
  memory: MemoryGrant | null;
  /** Operators with a memory fraction, in node order (Go). */
  memoryOperators: MemoryOperator[];
  statsUsage: StatsUsage[];
  parameters: Parameter[];
  missingIndexes: MissingIndex[];
  warnings: Warning[];
  findings: Finding[];
  tabs: Tabs;
}

export interface Node {
  id: number;
  parentId: number;
  children: number[];

  physicalOp: string;
  logicalOp: string;
  object: string;
  index: string;
  alias: string;

  estimatedMode: string;
  actualMode: string;
  parallel: boolean;
  exchange: boolean;

  estRows: number;
  /** EstimateRows could not be read: estRows and estTotalRows are 0 and shown as not available (format.estRowsOf). */
  estRowsUnknown?: boolean;
  estExecutions: number;
  estTotalRows: number;
  actualTotalRows: number | null;
  executions: number | null;
  actualRowsPerExecution: number | null;
  notExecuted: boolean;
  errorFactor: number | null;

  selfElapsedMs: number | null;
  selfCpuMs: number | null;
  exchangeRawElapsedMs: number | null;
  unexplainedExchangeWaitMs: number | null;
  /** The wait is above 10 % of the statement elapsed: Top Operations lists it (Go decides). */
  exchangeWaitListed: boolean;

  estRebinds: number;
  estRewinds: number;
  avgRowSize: number;
  tableCardinality: number;
  estRowsWithoutRowGoal: number | null;
  lookup: boolean;

  predicates: Predicate[];

  subtreeCost: number;
  ownCost: number | null;
  cpuShare: number | null;
  ioShare: number | null;
  combinedShare: number | null;

  segmentCpuMs: number | null;
  segmentElapsedMs: number | null;
  segmentRows: number | null;
  segmentDataBytes: number | null;
  dataBytes: number | null;
  /** Shares of the statement's sums over operators (spec 9.7); segment shares are subtree sums. */
  actualRowsShare: number | null;
  rowsReadShare: number | null;
  dataBytesShare: number | null;
  segmentRowsShare: number | null;
  segmentRowsRead: number | null;
  segmentRowsReadShare: number | null;
  segmentDataBytesShare: number | null;
  /** Sums over the subtree, for a collapsed subtree; null when no node of it has the value. */
  segmentLogicalReads: number | null;
  segmentCpuShare: number | null;
  segmentIoShare: number | null;
  segmentCombinedShare: number | null;

  logicalReads: number | null;
  physicalReads: number | null;
  readAheadReads: number | null;
  lobLogicalReads: number | null;
  rowsRead: number | null;
  segmentReads: number | null;
  segmentSkips: number | null;

  threads: ThreadCounters[];
  /** The worker thread with the most actual rows (Go decides); null when fewer than two workers or no rows. */
  busiestThread: number | null;
  /** The OutputList columns, as SSMS writes them. */
  outputList: string[];
  /** For each outputList column, the operator below that produces it (Go decides); -1 for none. */
  outputSources: number[];
  /** A predicate or a defined value holds CONVERT_IMPLICIT (Go decides). */
  implicitConversion: boolean;
  warnings: Warning[];
  attributes: Attribute[];
}

export interface ThreadCounters {
  thread: number;
  rows: number;
  /** ActualRows could not be read: rows is 0 and shown as not available (format.threadRows). */
  rowsUnknown?: boolean;
  executions: number;
  elapsedMs: number | null;
  cpuMs: number | null;
  logicalReads: number | null;
  physicalReads: number | null;
  readAheadReads: number | null;
  lobLogicalReads: number | null;
  rowsRead: number | null;
  segmentReads: number | null;
  segmentSkips: number | null;
  mode: string;
}

/** kind: seek, residual, probeResidual, hashKeysBuild, hashKeysProbe, outerReferences. */
export interface Predicate {
  kind: string;
  raw: string;
  formatted: string;
}

export interface Attribute {
  name: string;
  value: string;
  unit: string;
  group: string;
}

/** nodeId is -1 for the statement. */
export interface Warning {
  kind: string;
  message: string;
  nodeId: number;
}

/** nodeId is -1 for the statement. */
export interface Finding {
  ruleId: string;
  severity: Severity;
  nodeId: number;
  message: string;
  explanation: string;
}

export interface Wait {
  type: string;
  timeMs: number;
  count: number;
}

/** Sizes in KB, grantWaitTimeMs in milliseconds. */
export interface MemoryGrant {
  serialRequiredMemory: number | null;
  serialDesiredMemory: number | null;
  requiredMemory: number | null;
  desiredMemory: number | null;
  requestedMemory: number | null;
  grantedMemory: number | null;
  maxUsedMemory: number | null;
  maxQueryMemory: number | null;
  grantWaitTimeMs: number | null;
  lastRequestedMemory: number | null;
  feedbackAdjusted: string;
  /** Max used over granted (Go); null when either is missing. */
  usedFraction: number | null;
}

/** usedKb sums UsedMemoryGrant over threads; usedOfGrant is that over the granted memory (Go). */
export interface MemoryOperator {
  nodeId: number;
  fractionInput: number | null;
  fractionOutput: number | null;
  usedKb: number | null;
  usedOfGrant: number | null;
}

export interface StatsUsage {
  table: string;
  name: string;
  lastUpdate: string;
  modificationCount: number | null;
  samplingPercent: number | null;
  /** Highlights decided by Go (analysis.MarkStatistics): older than 30 days at load, modifications over max(500, 20 % of the table), sampled under 10 %. */
  old: boolean;
  highModifications: boolean;
  lowSampling: boolean;
}

export interface Parameter {
  name: string;
  type: string;
  compiled: string;
  runtime: string;
  /** Both values given and different (Go). */
  differs: boolean;
}

export interface MissingIndex {
  impact: number;
  table: string;
  equality: string[];
  inequality: string[];
  include: string[];
}

export interface Tabs {
  queryColumns: QueryColumn[];
  joins: JoinEdge[];
  joinInstances: JoinInstance[];
  expressions: Expression[];
  tableIo: TableIO[];
}

export interface QueryColumn {
  column: string;
  table: string;
  alias: string;
  nodeId: number;
  index: string;
  fromLookup: boolean;
  estRows: number;
  estRowsUnknown?: boolean;
}

export interface JoinEdge {
  leftInstance: string;
  rightInstance: string;
  leftColumn: string;
  rightColumn: string;
  joinKind: string;
  nodeId: number;
}

export interface JoinInstance {
  name: string;
  table: string;
  nodeId: number;
}

export interface Expression {
  name: string;
  nodeId: number;
  text: string;
  references: string[];
  referencedBy: string[];
}

export interface TableIO {
  object: string;
  logicalReads: number;
  physicalReads: number;
  readAheadReads: number;
  lobLogicalReads: number;
  segmentReads: number;
  segmentSkips: number;
}

// internal/layout

export interface Box {
  id: number;
  x: number;
  y: number;
  w: number;
  h: number;
}

/** points is the polyline of the edge, [x, y] pairs. */
export interface Edge {
  from: number;
  to: number;
  points: [number, number][];
}

export interface LayoutResult {
  boxes: Box[];
  edges: Edge[];
  width: number;
  height: number;
}

// internal/server

export interface StatementResponse {
  statement: Statement;
  layout: LayoutResult;
  orientation: Orientation;
  /** Operators with a spill warning, decided by the server. */
  spillNodeIds: number[];
  /** Operators whose estimate is off by a factor of 10 or more, each way. */
  underestimatedNodeIds: number[];
  overestimatedNodeIds: number[];
}

export interface PlanItem {
  id: string;
  name: string;
  folder: string;
  path: string;
  size: number;
  engine: Engine;
  err: string;
  changed: boolean;
  missing: boolean;
  notLoaded: boolean;
  /** The plan type of the statements, or "mixed" when they differ; "" when not loaded. */
  planType: PlanType | 'mixed' | '';
  statementCount: number;
  elapsedMs: number | null;
}

export interface StatementSummary {
  index: number;
  parentIndex: number;
  kind: string;
  firstLine: string;
  type: PlanType;
  elapsedMs: number | null;
  cpuMs: number | null;
  estimatedCost: number;
  estRows: number | null;
  /** The statement's RowsReturned, as the Overview shows it (Go). */
  actualRows: number | null;
  operationCount: number;
  warningCount: number;
  /** Operators with a spill warning, each counted once. */
  spillCount: number;
  /** Estimated cost over the batch total; null when the total is 0. */
  estimatedCostShare: number | null;
  /** Elapsed over the batch elapsed; null when either is missing (Go). */
  elapsedShare: number | null;
  waits: Wait[];
  warnings: Warning[];
  /** Where the statement's text lies in the batch text of GET /text, in UTF-16 code units (JavaScript indexes); -1 when it is not in it (Go). */
  textStart: number;
  textEnd: number;
  /** The statement's own text when it is not in the batch text (a statement the companion did not match); empty otherwise. */
  planText: string;
  textTruncated: boolean;
  textSource: string;
  /** The attributes that identify the text elsewhere (spec 9.8); empty when the plan lacks them. */
  queryHash: string;
  statementSqlHandle: string;
  parentObjectId: string;
  databaseContextSettingsId: string;
}

/** The batch totals are computed by the server (batchTotals); the page shows them. */
export interface PlanSummary {
  id: string;
  name: string;
  engine: Engine;
  /** Where the batch text comes from: the companion .sql file, or the plan. */
  textSource: 'companion' | 'plan';
  statements: StatementSummary[];
  elapsedMs: number | null;
  cpuMs: number | null;
  /** Waits of all statements added up by type, longest first. */
  waits: Wait[];
  waitTotalMs: number | null;
  waitRatio: number | null;
}
