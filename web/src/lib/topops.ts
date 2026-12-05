// Rows of Top Operations and Plan Tree (spec 9.7). Every value is a field
// the server computed (plan/model.go); this file only arranges them into
// rows: one per operator, the unattributed CPU row, the exchange wait rows
// Go marked as listed, segment rows with folding (a display choice), and the
// indented rows of the plan tree.

import { filterRows, sortRows, type Dir } from './grid';
import type { Finding, Node, Statement } from './types';

export type RowKind = 'operator' | 'unattributed' | 'exchangeWait' | 'segment';

/** The basis of the measured cost share (spec 8.1.5), chosen by the reader. */
export type CostBasis = 'cpu' | 'io' | 'combined';
export const DEFAULT_COST_BASIS: CostBasis = 'combined';

export interface Row {
  key: string;
  kind: RowKind;
  /** The operator the row selects; null for the unattributed CPU row. */
  nodeId: number | null;
  operator: string;
  object: string;
  mode: string;
  exchange: boolean;
  parallel: boolean;
  lookup: boolean;
  notExecuted: boolean;
  /** Spill and warning marks, as text. */
  marks: string;

  selfElapsedMs: number | null;
  selfCpuMs: number | null;
  cpuShare: number | null;
  ioShare: number | null;
  combinedShare: number | null;
  /**
   * The measured cost share on the chosen basis (cpuShare, ioShare or
   * combinedShare; the segment ones on a segment row): the share shown next
   * to self elapsed, since spec 8.1.5 makes every share the same number.
   */
  share: number | null;
  exchangeRawElapsedMs: number | null;
  unexplainedWaitMs: number | null;
  executions: number | null;
  actualRowsPerExecution: number | null;
  actualTotalRows: number | null;
  errorFactor: number | null;
  logicalReads: number | null;
  physicalReads: number | null;
  readAheadReads: number | null;
  lobLogicalReads: number | null;
  rowsRead: number | null;
  segmentReads: number | null;
  segmentSkips: number | null;

  estRows: number | null;
  estExecutions: number | null;
  estTotalRows: number | null;
  estRowsWithoutRowGoal: number | null;
  estRebinds: number | null;
  estRewinds: number | null;
  avgRowSize: number | null;
  tableCardinality: number | null;
  dataBytes: number | null;
  actualRowsShare: number | null;
  rowsReadShare: number | null;
  dataBytesShare: number | null;
  ownCost: number | null;
  subtreeCost: number | null;

  segmentElapsedMs: number | null;
  segmentCpuMs: number | null;
  segmentRows: number | null;
  segmentDataBytes: number | null;
  segmentLogicalReads: number | null;
  segmentCpuShare: number | null;
  segmentIoShare: number | null;
  segmentCombinedShare: number | null;
  segmentRowsShare: number | null;
  segmentRowsRead: number | null;
  segmentRowsReadShare: number | null;
  segmentDataBytesShare: number | null;

  /** Segments folded under this one (segment rows only). */
  folded: number[];
  /** Plan Tree: depth from the root, whether the node has children. */
  depth: number;
  hasChildren: boolean;
}

export function operatorName(n: Pick<Node, 'physicalOp' | 'logicalOp'>): string {
  return n.logicalOp && n.logicalOp !== n.physicalOp ? `${n.physicalOp} (${n.logicalOp})` : n.physicalOp;
}

export function objectName(n: Pick<Node, 'object' | 'index' | 'alias'>): string {
  if (!n.object) return '';
  let s = n.index ? `${n.object}.${n.index}` : n.object;
  if (n.alias) s += ` AS ${n.alias}`;
  return s;
}

function marks(n: Node, spill: Set<number>): string {
  const out: string[] = [];
  if (spill.has(n.id)) out.push('spill');
  if (n.warnings.length) out.push(n.warnings.length === 1 ? '1 warning' : `${n.warnings.length} warnings`);
  return out.join(', ');
}

const EMPTY: Omit<Row, 'key' | 'kind' | 'nodeId' | 'operator'> = {
  object: '',
  mode: '',
  exchange: false,
  parallel: false,
  lookup: false,
  notExecuted: false,
  marks: '',
  selfElapsedMs: null,
  selfCpuMs: null,
  cpuShare: null,
  ioShare: null,
  combinedShare: null,
  share: null,
  exchangeRawElapsedMs: null,
  unexplainedWaitMs: null,
  executions: null,
  actualRowsPerExecution: null,
  actualTotalRows: null,
  errorFactor: null,
  logicalReads: null,
  physicalReads: null,
  readAheadReads: null,
  lobLogicalReads: null,
  rowsRead: null,
  segmentReads: null,
  segmentSkips: null,
  estRows: null,
  estExecutions: null,
  estTotalRows: null,
  estRowsWithoutRowGoal: null,
  estRebinds: null,
  estRewinds: null,
  avgRowSize: null,
  tableCardinality: null,
  dataBytes: null,
  actualRowsShare: null,
  rowsReadShare: null,
  dataBytesShare: null,
  ownCost: null,
  subtreeCost: null,
  segmentElapsedMs: null,
  segmentCpuMs: null,
  segmentRows: null,
  segmentDataBytes: null,
  segmentLogicalReads: null,
  segmentCpuShare: null,
  segmentIoShare: null,
  segmentCombinedShare: null,
  segmentRowsShare: null,
  segmentRowsRead: null,
  segmentRowsReadShare: null,
  segmentDataBytesShare: null,
  folded: [],
  depth: 0,
  hasChildren: false,
};

/** The measured cost share of a node or its segment on the chosen basis (spec 8.1.5). */
export function costShare(n: Node, basis: CostBasis, segment: boolean): number | null {
  if (segment) return basis === 'cpu' ? n.segmentCpuShare : basis === 'io' ? n.segmentIoShare : n.segmentCombinedShare;
  return basis === 'cpu' ? n.cpuShare : basis === 'io' ? n.ioShare : n.combinedShare;
}

function nodeRow(n: Node, kind: RowKind, spill: Set<number>, basis: CostBasis = DEFAULT_COST_BASIS): Row {
  return {
    ...EMPTY,
    key: `${kind}:${n.id}`,
    kind,
    nodeId: n.id,
    operator: operatorName(n),
    object: objectName(n),
    mode: n.actualMode || n.estimatedMode,
    exchange: n.exchange,
    parallel: n.parallel,
    lookup: n.lookup,
    notExecuted: n.notExecuted,
    marks: marks(n, spill),
    selfElapsedMs: n.selfElapsedMs,
    selfCpuMs: n.selfCpuMs,
    cpuShare: n.cpuShare,
    ioShare: n.ioShare,
    combinedShare: n.combinedShare,
    share: costShare(n, basis, kind === 'segment'),
    exchangeRawElapsedMs: n.exchangeRawElapsedMs,
    unexplainedWaitMs: n.unexplainedExchangeWaitMs,
    executions: n.executions,
    actualRowsPerExecution: n.actualRowsPerExecution,
    actualTotalRows: n.actualTotalRows,
    errorFactor: n.errorFactor,
    logicalReads: n.logicalReads,
    physicalReads: n.physicalReads,
    readAheadReads: n.readAheadReads,
    lobLogicalReads: n.lobLogicalReads,
    rowsRead: n.rowsRead,
    segmentReads: n.segmentReads,
    segmentSkips: n.segmentSkips,
    estRows: n.estRows,
    estExecutions: n.estExecutions,
    estTotalRows: n.estTotalRows,
    estRowsWithoutRowGoal: n.estRowsWithoutRowGoal,
    estRebinds: n.estRebinds,
    estRewinds: n.estRewinds,
    avgRowSize: n.avgRowSize,
    tableCardinality: n.tableCardinality,
    dataBytes: n.dataBytes,
    actualRowsShare: n.actualRowsShare,
    rowsReadShare: n.rowsReadShare,
    dataBytesShare: n.dataBytesShare,
    ownCost: n.ownCost,
    subtreeCost: n.subtreeCost,
    segmentElapsedMs: n.segmentElapsedMs,
    segmentCpuMs: n.segmentCpuMs,
    segmentRows: n.segmentRows,
    segmentDataBytes: n.segmentDataBytes,
    segmentLogicalReads: n.segmentLogicalReads,
    segmentCpuShare: n.segmentCpuShare,
    segmentIoShare: n.segmentIoShare,
    segmentCombinedShare: n.segmentCombinedShare,
    segmentRowsShare: n.segmentRowsShare,
    segmentRowsRead: n.segmentRowsRead,
    segmentRowsReadShare: n.segmentRowsReadShare,
    segmentDataBytesShare: n.segmentDataBytesShare,
  };
}

/**
 * Operators mode: one row per operator with its own values; the row "CPU
 * not reported by any operator" when the statement has unattributed CPU
 * (spec 8.1.2); a row "wait at exchange N not explained by its branch" for
 * each exchange Go marked as listed (above 10 % of the statement elapsed),
 * with the wait in the self elapsed column so that it ranks by that value.
 */
export function operatorRows(st: Statement, spillNodeIds: number[] = [], basis: CostBasis = DEFAULT_COST_BASIS): Row[] {
  const spill = new Set(spillNodeIds);
  const rows = st.nodes.map((n) => nodeRow(n, 'operator', spill, basis));
  // Go decides whether the row is shown (never a negative value, never on
  // inconsistent counters): the text output reads the same flag.
  if (st.unattributedCpuListed && st.unattributedCpuMs !== null) {
    rows.push({
      ...EMPTY,
      key: 'unattributed',
      kind: 'unattributed',
      nodeId: null,
      operator: 'CPU not reported by any operator',
      selfCpuMs: st.unattributedCpuMs,
      cpuShare: st.unattributedCpuShare,
      // Its share is the rest of the CPU column only: on another basis the
      // row has none.
      share: basis === 'cpu' ? st.unattributedCpuShare : null,
    });
  }
  for (const n of st.nodes) {
    if (!n.exchangeWaitListed || n.unexplainedExchangeWaitMs === null) continue;
    rows.push({
      ...EMPTY,
      key: `exchangeWait:${n.id}`,
      kind: 'exchangeWait',
      nodeId: n.id,
      operator: `wait at exchange ${n.id} not explained by its branch`,
      exchange: true,
      selfElapsedMs: n.unexplainedExchangeWaitMs,
      unexplainedWaitMs: n.unexplainedExchangeWaitMs,
    });
  }
  return rows;
}

/** A serial statement has no Parallelism operator (Global Constraints). */
export function isParallel(st: Statement): boolean {
  return st.nodes.some((n) => n.exchange);
}

export const SEGMENT_KEYS = [
  'segmentElapsedMs',
  'segmentCpuMs',
  'segmentRows',
  'segmentDataBytes',
  'segmentLogicalReads',
  'segmentCpuShare',
  'segmentIoShare',
  'segmentCombinedShare',
  'segmentRowsShare',
  'segmentRowsRead',
  'segmentRowsReadShare',
  'segmentDataBytesShare',
  'subtreeCost',
] as const;
export type SegmentKey = (typeof SEGMENT_KEYS)[number];

/**
 * The default ranking of segments: elapsed on a serial actual plan, CPU on
 * a parallel one (no counter gives a segment's wall clock there, spec
 * 8.1.5), estimated subtree cost otherwise.
 */
export function defaultSegmentKey(st: Statement): SegmentKey {
  if (st.type !== 'actual') return 'subtreeCost';
  return isParallel(st) ? 'segmentCpuMs' : 'segmentElapsedMs';
}

/**
 * A child segment is folded under its parent segment when the parent's
 * value of the current sort metric is at most 1.1 times the child's: the
 * parent adds almost nothing of that metric. The factor 1.1 is this tool's
 * call for "nearly the same weight" (spec 9.7), the same as the text output.
 */
export const SEGMENT_FOLD = 1.1;

/**
 * Segments mode: one row per subtree with its cumulative values, the
 * segments folded under a parent of nearly the same weight left out and
 * listed in the parent's folded. key is the sort metric; a key that is not
 * a segment metric (a text column) folds by the default metric.
 */
export function segmentRows(
  st: Statement,
  key?: string,
  spillNodeIds: number[] = [],
  basis: CostBasis = DEFAULT_COST_BASIS,
): Row[] {
  const spill = new Set(spillNodeIds);
  // The share column folds by the segment share of the chosen basis.
  const asKey =
    key === 'share' ? ({ cpu: 'segmentCpuShare', io: 'segmentIoShare', combined: 'segmentCombinedShare' } as const)[basis] : key;
  const k: SegmentKey = (SEGMENT_KEYS as readonly string[]).includes(asKey ?? '') ? (asKey as SegmentKey) : defaultSegmentKey(st);
  const byId = new Map(st.nodes.map((n) => [n.id, n]));
  const folded = new Set<number>();
  for (const n of st.nodes) {
    const p = byId.get(n.parentId);
    const v = n[k];
    const pv = p ? p[k] : null;
    if (p && v !== null && pv !== null && pv <= v * SEGMENT_FOLD) folded.add(n.id);
  }
  const rows = new Map<number, Row>();
  for (const n of st.nodes) if (!folded.has(n.id)) rows.set(n.id, nodeRow(n, 'segment', spill, basis));
  for (const id of folded) {
    let p = byId.get(id)?.parentId ?? -1;
    while (folded.has(p)) p = byId.get(p)?.parentId ?? -1;
    const r = rows.get(p);
    if (r) r.folded = [...r.folded, id];
  }
  return [...rows.values()];
}

/** The ids of a node and every node below it. */
export function subtreeIds(st: Statement, id: number): Set<number> {
  const byId = new Map(st.nodes.map((n) => [n.id, n]));
  const out = new Set<number>();
  const walk = (i: number) => {
    if (out.has(i)) return;
    out.add(i);
    for (const c of byId.get(i)?.children ?? []) walk(c);
  };
  if (byId.has(id)) walk(id);
  return out;
}

export interface TreeOptions {
  collapsed?: Set<number>;
  sortKey?: keyof Row | null;
  dir?: Dir;
  filters?: Record<string, string>;
  spillNodeIds?: number[];
  basis?: CostBasis;
}

/**
 * Plan Tree: the operator rows in tree order, indented by depth. Sorting
 * orders the children of each node; a filter keeps the matching rows and
 * their ancestors, so a match is always shown in its place.
 */
export function treeRows(st: Statement, opt: TreeOptions = {}): Row[] {
  const spill = new Set(opt.spillNodeIds ?? []);
  const collapsed = opt.collapsed ?? new Set<number>();
  const byId = new Map(st.nodes.map((n) => [n.id, n]));
  const rowOf = new Map(st.nodes.map((n) => [n.id, nodeRow(n, 'operator', spill, opt.basis)]));
  let keep: Set<number> | null = null;
  const filters = opt.filters ?? {};
  if (Object.values(filters).some((f) => f.trim() !== '')) {
    keep = new Set<number>();
    for (const r of filterRows([...rowOf.values()], filters)) {
      for (let id = r.nodeId ?? -1; id >= 0 && !keep.has(id); id = byId.get(id)?.parentId ?? -1) keep.add(id);
    }
  }
  const out: Row[] = [];
  const walk = (id: number, depth: number) => {
    const n = byId.get(id);
    const r = rowOf.get(id);
    if (!n || !r || (keep && !keep.has(id))) return;
    out.push({ ...r, depth, hasChildren: n.children.length > 0 });
    if (collapsed.has(id)) return;
    let kids = n.children.map((c) => rowOf.get(c)).filter((x): x is Row => !!x);
    if (opt.sortKey) kids = sortRows(kids, opt.sortKey, opt.dir ?? 'desc');
    for (const c of kids) walk(c.nodeId!, depth + 1);
  };
  for (const root of st.nodes.filter((n) => !byId.has(n.parentId))) walk(root.id, 0);
  return out;
}

/** Operators with a residual-scan finding (spec 10), for the Plan Tree highlight. */
export function residualScanIds(findings: Finding[]): Set<number> {
  return new Set(findings.filter((f) => f.ruleId === 'residual-scan' && f.nodeId >= 0).map((f) => f.nodeId));
}

export type Format = 'text' | 'id' | 'ms' | 'count' | 'bytes' | 'share' | 'factor' | 'cost' | 'flag';

export interface Column {
  key: keyof Row & string;
  label: string;
  format: Format;
  /** An estimate (the header says so) rather than a measurement. */
  estimate?: boolean;
  title?: string;
}

/** Every column of Operators mode and Plan Tree: the attributes of spec 8.1. */
export const OPERATOR_COLUMNS: Column[] = [
  { key: 'nodeId', label: 'Node', format: 'id' },
  { key: 'operator', label: 'Operator', format: 'text' },
  { key: 'object', label: 'Object and index', format: 'text' },
  { key: 'mode', label: 'Mode', format: 'text' },
  { key: 'selfElapsedMs', label: 'Self elapsed', format: 'ms', title: 'Measured. On a wait row: the exchange wait not explained by its branch.' },
  { key: 'selfCpuMs', label: 'Self CPU', format: 'ms', title: 'Measured, summed over threads' },
  { key: 'share', label: 'Actual %', format: 'share', title: 'Measured cost share on the basis chosen above (spec 8.1.5)' },
  { key: 'cpuShare', label: 'Actual % CPU', format: 'share', title: 'Measured share of the statement CPU (spec 8.1.5)' },
  { key: 'ioShare', label: 'Actual % I/O', format: 'share', title: 'Measured share of the logical reads' },
  { key: 'combinedShare', label: 'Actual % CPU and I/O', format: 'share', title: 'Mean of the CPU and I/O shares' },
  { key: 'exchangeRawElapsedMs', label: 'Raw exchange elapsed', format: 'ms', title: 'Unreliable: an exchange counter mixes work and waiting' },
  { key: 'unexplainedWaitMs', label: 'Unexplained exchange wait', format: 'ms' },
  { key: 'executions', label: 'Executions', format: 'count' },
  { key: 'estRows', label: 'Est. rows per execution', format: 'count', estimate: true },
  { key: 'actualRowsPerExecution', label: 'Actual rows per execution', format: 'count' },
  { key: 'errorFactor', label: 'Error factor', format: 'factor', title: 'Actual rows over the estimate, per execution' },
  { key: 'logicalReads', label: 'Logical reads', format: 'count' },
  { key: 'physicalReads', label: 'Physical reads', format: 'count' },
  { key: 'readAheadReads', label: 'Read-ahead reads', format: 'count' },
  { key: 'lobLogicalReads', label: 'LOB logical reads', format: 'count' },
  { key: 'actualTotalRows', label: 'Actual rows', format: 'count', title: 'Total over executions' },
  { key: 'actualRowsShare', label: 'Actual rows %', format: 'share', title: "Share of the statement's actual rows, summed over operators" },
  { key: 'rowsRead', label: 'Rows read', format: 'count' },
  { key: 'rowsReadShare', label: 'Rows read %', format: 'share', title: "Share of the statement's rows read" },
  { key: 'dataBytes', label: 'Est. data size', format: 'bytes', estimate: true, title: 'Rows times estimated row size (spec 8.3)' },
  { key: 'dataBytesShare', label: 'Est. data size %', format: 'share', estimate: true, title: 'Share of the summed operator output' },
  { key: 'segmentReads', label: 'Segment reads', format: 'count' },
  { key: 'segmentSkips', label: 'Segment skips', format: 'count' },
  { key: 'estExecutions', label: 'Est. executions', format: 'count', estimate: true },
  { key: 'estTotalRows', label: 'Est. rows', format: 'count', estimate: true, title: 'Estimated rows over all executions' },
  { key: 'estRowsWithoutRowGoal', label: 'Est. rows without row goal', format: 'count', estimate: true },
  { key: 'estRebinds', label: 'Est. rebinds', format: 'count', estimate: true },
  { key: 'estRewinds', label: 'Est. rewinds', format: 'count', estimate: true },
  { key: 'avgRowSize', label: 'Est. row size', format: 'count', estimate: true },
  { key: 'tableCardinality', label: 'Table cardinality', format: 'count', estimate: true },
  { key: 'ownCost', label: 'Est. own cost', format: 'cost', estimate: true },
  { key: 'subtreeCost', label: 'Est. subtree cost', format: 'cost', estimate: true },
  { key: 'parallel', label: 'Parallel', format: 'flag' },
  { key: 'lookup', label: 'Lookup', format: 'flag' },
  { key: 'notExecuted', label: 'Not executed', format: 'flag' },
  { key: 'marks', label: 'Marks', format: 'text', title: 'Spill and warning marks' },
];

/**
 * The Segments mode columns for a plan type: segment rows are actual rows
 * on a plan that has them, estimated rows on an estimated plan (Go decides
 * which), and the header says which.
 */
export function segmentColumns(type: Statement['type']): Column[] {
  if (type !== 'estimated') return SEGMENT_COLUMNS;
  return SEGMENT_COLUMNS.map((c) =>
    c.key === 'segmentRows'
      ? { ...c, label: 'Est. rows', estimate: true, title: 'Estimated rows of the operator and everything below it' }
      : c,
  );
}

/** Every column of Segments mode (a plan with actual rows). */
export const SEGMENT_COLUMNS: Column[] = [
  { key: 'nodeId', label: 'Node', format: 'id' },
  { key: 'operator', label: 'Segment root', format: 'text' },
  { key: 'object', label: 'Object and index', format: 'text' },
  { key: 'segmentElapsedMs', label: 'Segment elapsed', format: 'ms', title: 'Serial plans only (spec 8.1.5)' },
  { key: 'segmentCpuMs', label: 'Segment CPU', format: 'ms' },
  { key: 'share', label: 'Actual %', format: 'share', title: 'Measured cost share on the basis chosen above (spec 8.1.5)' },
  { key: 'segmentCpuShare', label: 'Actual % CPU', format: 'share' },
  { key: 'segmentIoShare', label: 'Actual % I/O', format: 'share' },
  { key: 'segmentCombinedShare', label: 'Actual % CPU and I/O', format: 'share' },
  { key: 'segmentLogicalReads', label: 'Logical reads', format: 'count' },
  {
    key: 'segmentRows',
    label: 'Actual rows',
    format: 'count',
    title: 'Actual rows of the operators of the subtree that report them (an operator without counters adds none)',
  },
  { key: 'segmentRowsShare', label: 'Actual rows %', format: 'share', title: "Share of the statement's actual rows" },
  { key: 'segmentRowsRead', label: 'Rows read', format: 'count' },
  { key: 'segmentRowsReadShare', label: 'Rows read %', format: 'share' },
  { key: 'segmentDataBytes', label: 'Est. data size', format: 'bytes', estimate: true },
  { key: 'segmentDataBytesShare', label: 'Est. data size %', format: 'share', estimate: true },
  { key: 'subtreeCost', label: 'Est. subtree cost', format: 'cost', estimate: true },
  { key: 'marks', label: 'Marks', format: 'text' },
];

export const DEFAULT_OPERATOR_COLUMNS: string[] = [
  'nodeId',
  'operator',
  'object',
  'selfElapsedMs',
  'share',
  'selfCpuMs',
  'cpuShare',
  'executions',
  'estRows',
  'actualRowsPerExecution',
  'errorFactor',
  'logicalReads',
  'physicalReads',
  'readAheadReads',
  'actualTotalRows',
  'actualRowsShare',
  'rowsRead',
  'rowsReadShare',
  'dataBytes',
  'dataBytesShare',
  'marks',
];

export const DEFAULT_ESTIMATED_COLUMNS: string[] = [
  'nodeId',
  'operator',
  'object',
  'ownCost',
  'subtreeCost',
  'estRows',
  'estExecutions',
  'estTotalRows',
  'dataBytes',
  'dataBytesShare',
  'marks',
];

export const DEFAULT_SEGMENT_COLUMNS: string[] = [
  'nodeId',
  'operator',
  'object',
  'segmentElapsedMs',
  'segmentCpuMs',
  'share',
  'segmentLogicalReads',
  'segmentRows',
  'segmentRowsShare',
  'segmentRowsRead',
  'segmentDataBytes',
  'segmentDataBytesShare',
  'subtreeCost',
  'marks',
];
