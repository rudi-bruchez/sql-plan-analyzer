// What the diagram draws for each operator and edge (spec 9.4): the metric
// chosen for labels and colors, the edge value, the icon. Every value comes
// from the API (types.ts); this file only picks, formats and scales.

import { bytes, count, estTotalRowsOf, ms, NA, num, share } from './format';
import type { Node, PlanType } from './types';

/** The operator icons in public/icons, by file name without .png. */
const ICONS = [
  'AdaptiveJoin',
  'ArithmeticExpression',
  'Assert',
  'Assign',
  'BatchHashTableBuild',
  'Bitmap',
  'BookmarkLookup',
  'Catchall',
  'ClusteredIndexDelete',
  'ClusteredIndexInsert',
  'ClusteredIndexMerge',
  'ClusteredIndexScan',
  'ClusteredIndexSeek',
  'ClusteredIndexUpdate',
  'Collapse',
  'ColumnStoreIndexDelete',
  'ColumnStoreIndexInsert',
  'ColumnStoreIndexMerge',
  'ColumnStoreIndexScan',
  'ColumnStoreIndexUpdate',
  'ComputeScalar',
  'Concatenation',
  'ConstantScan',
  'Convert',
  'CursorCatchall',
  'Declare',
  'DeletedScan',
  'Delete',
  'DistributeStreams',
  'Dynamic',
  'EagerSpool',
  'FastForward',
  'FetchQuery',
  'Filter',
  'GatherStreams',
  'HashMatch',
  'HashMatchRoot',
  'HashMatchTeam',
  'If',
  'IndexDelete',
  'IndexInsert',
  'IndexScan',
  'IndexSeek',
  'IndexSpool',
  'IndexUpdate',
  'InsertedScan',
  'Insert',
  'Intrinsic',
  'IteratorCatchall',
  'KeyLookup',
  'Keyset',
  'LanguageElementCatchall',
  'LazySpool',
  'LogRowScan',
  'MergeInterval',
  'MergeJoin',
  'NestedLoops',
  'NonclusteredIndexDelete',
  'NonclusteredIndexInsert',
  'NonclusteredIndexSpool',
  'NonclusteredIndexUpdate',
  'OnlineIndexInsert',
  'ParameterTableScan',
  'PopulateQuery',
  'RefreshQuery',
  'RemoteDelete',
  'RemoteInsert',
  'RemoteQuery',
  'RemoteScan',
  'RemoteUpdate',
  'RepartitionStreams',
  'Result',
  'RIDLookup',
  'RowCountSpool',
  'Segment',
  'Sequence',
  'SequenceProject',
  'SnapShot',
  'Sort',
  'Split',
  'Spool',
  'Statement',
  'StmtCond',
  'StmtCursor',
  'StreamAggregate',
  'Switch',
  'TableDelete',
  'TableInsert',
  'TableMerge',
  'TableScan',
  'TableSpool',
  'TableUpdate',
  'TableValuedFunction',
  'Top',
  'UDX',
  'Update',
  'While',
  'WindowAggregate',
  'WindowSpool',
];

const iconByKey = new Map(ICONS.map((name) => [name.toLowerCase(), name]));

function iconKey(s: string): string {
  return s.replace(/[^A-Za-z]/g, '').toLowerCase();
}

/**
 * The icon of an operator, as a path to one of the files of public/icons.
 * The operator name only selects an entry of that list: no plan text ever
 * reaches the href.
 */
export function iconFor(n: Pick<Node, 'physicalOp' | 'logicalOp' | 'lookup'>): string {
  const tries: string[] = [];
  if (n.lookup) tries.push(n.physicalOp.startsWith('RID') ? 'RIDLookup' : 'KeyLookup');
  // An exchange is drawn by what it does: Gather, Repartition, Distribute.
  if (n.physicalOp === 'Parallelism') tries.push(n.logicalOp);
  tries.push(n.physicalOp, n.logicalOp);
  for (const t of tries) {
    const name = iconByKey.get(iconKey(t));
    if (name) return `/icons/${name}.png`;
  }
  return '/icons/IteratorCatchall.png';
}

export type MetricKey =
  | 'actualCpu'
  | 'actualIo'
  | 'actualCombined'
  | 'selfElapsed'
  | 'selfCpu'
  | 'logicalReads'
  | 'ownCost'
  | 'subtreeCost'
  | 'errorFactor';

export interface Metric {
  key: MetricKey;
  label: string;
  /** A measurement (true) or an estimate (false): the legend says which. */
  measured: boolean;
  /** times: needs operator times; actual: needs an actual plan. */
  needs: 'times' | 'actual' | 'none';
  value(n: Node): number | null;
  /** The value of a collapsed subtree, from the API; null when it has none. */
  total(n: Node): number | null;
  format(v: number | null): string;
  /** What the color scale and the cost filter compare: larger is hotter. */
  weight(v: number | null): number | null;
}

const same = (v: number | null) => v;

/** An error factor as actual over estimated rows, written both ways. */
export function factor(v: number | null): string {
  if (v === null) return NA;
  if (v >= 1) return `x${num(v)}`;
  return `/${num(1 / v)}`;
}

export const METRICS: Metric[] = [
  {
    key: 'actualCombined',
    label: 'Actual % (CPU and I/O)',
    measured: true,
    needs: 'times',
    value: (n) => n.combinedShare,
    total: (n) => n.segmentCombinedShare,
    format: share,
    weight: same,
  },
  {
    key: 'actualCpu',
    label: 'Actual % (CPU)',
    measured: true,
    needs: 'times',
    value: (n) => n.cpuShare,
    total: (n) => n.segmentCpuShare,
    format: share,
    weight: same,
  },
  {
    key: 'actualIo',
    label: 'Actual % (I/O)',
    measured: true,
    needs: 'times',
    value: (n) => n.ioShare,
    total: (n) => n.segmentIoShare,
    format: share,
    weight: same,
  },
  {
    key: 'selfElapsed',
    label: 'Self elapsed',
    measured: true,
    needs: 'times',
    value: (n) => n.selfElapsedMs,
    total: (n) => n.segmentElapsedMs,
    format: ms,
    weight: same,
  },
  {
    key: 'selfCpu',
    label: 'Self CPU',
    measured: true,
    needs: 'times',
    value: (n) => n.selfCpuMs,
    total: (n) => n.segmentCpuMs,
    format: ms,
    weight: same,
  },
  {
    key: 'logicalReads',
    label: 'Logical reads',
    measured: true,
    needs: 'times',
    value: (n) => n.logicalReads,
    total: (n) => n.segmentLogicalReads,
    format: count,
    weight: same,
  },
  {
    key: 'ownCost',
    label: 'Estimated own cost',
    measured: false,
    needs: 'none',
    value: (n) => n.ownCost,
    total: (n) => n.subtreeCost,
    format: num,
    weight: same,
  },
  {
    key: 'subtreeCost',
    label: 'Estimated cumulative cost',
    measured: false,
    needs: 'none',
    value: (n) => n.subtreeCost,
    total: (n) => n.subtreeCost,
    format: num,
    weight: same,
  },
  {
    key: 'errorFactor',
    label: 'Estimate error factor',
    measured: true,
    needs: 'actual',
    value: (n) => n.errorFactor,
    total: () => null,
    format: factor,
    weight: (v) => (v === null || !(v > 0) ? null : Math.max(v, 1 / v)),
  },
];

/**
 * The weight a box is colored, filtered and drawn in the minimap by: its own
 * value, or the subtree total from the API when the subtree is collapsed.
 */
export function shownWeight(m: Metric, n: Node, collapsed: boolean): number | null {
  return m.weight(collapsed ? m.total(n) : m.value(n));
}

/** Whether a metric has values on a plan of this type (spec 8.1.6). */
export function available(m: Metric, type: PlanType): boolean {
  if (m.needs === 'times') return type === 'actual';
  if (m.needs === 'actual') return type !== 'estimated';
  return true;
}

/**
 * The metric to draw: the chosen one when the plan type has it, else the
 * default, self elapsed on an actual plan with operator times and estimated
 * own cost on the two other types.
 */
export function metricFor(chosen: string, type: PlanType): Metric {
  const m = METRICS.find((x) => x.key === chosen);
  if (m && available(m, type)) return m;
  const key: MetricKey = type === 'actual' ? 'selfElapsed' : 'ownCost';
  return METRICS.find((x) => x.key === key)!;
}

export type EdgeKey = 'actualRows' | 'estRows' | 'dataSize';

export interface EdgeMetric {
  key: EdgeKey;
  label: string;
  value(child: Node): number | null;
  format(v: number | null): string;
}

export const EDGE_METRICS: EdgeMetric[] = [
  { key: 'actualRows', label: 'Actual rows', value: (n) => n.actualTotalRows, format: count },
  { key: 'estRows', label: 'Estimated rows', value: (n) => estTotalRowsOf(n), format: count },
  { key: 'dataSize', label: 'Data size (estimate)', value: (n) => n.dataBytes, format: bytes },
];

/** The edge measure: the chosen one, else actual rows when known. */
export function edgeMetricFor(chosen: string, type: PlanType): EdgeMetric {
  const m = EDGE_METRICS.find((x) => x.key === chosen);
  if (m && !(m.key === 'actualRows' && type === 'estimated')) return m;
  return EDGE_METRICS[type === 'estimated' ? 1 : 0];
}

/** Edge stroke width, 1 to 10 pixels, on a log scale of value up to max. */
export function edgeWidth(value: number | null, max: number): number {
  if (value === null || !(value > 0) || !(max > 0)) return 1;
  return 1 + (9 * Math.log1p(value)) / Math.log1p(max);
}

function unbracket(s: string): string {
  return s.replace(/^\[|\]$/g, '');
}

/** The object of an operator, full: database, schema, table, index. */
export function fullObject(n: Pick<Node, 'object' | 'index'>): string {
  return [n.object, n.index].filter(Boolean).join('.');
}

/** The object of an operator, short: table, and index when there is one. */
export function shortObject(n: Pick<Node, 'object' | 'index'>): string {
  if (!n.object) return '';
  const parts = n.object.split('].[');
  const table = unbracket(parts[parts.length - 1]);
  return n.index ? `${table}.${unbracket(n.index)}` : table;
}

/** s cut to max characters, with an ellipsis when cut. */
export function clip(s: string, max: number): string {
  return s.length > max ? s.slice(0, max - 1) + '…' : s;
}

/** Where the value of an edge is written: the middle of its middle segment. */
export function labelPoint(points: [number, number][]): [number, number] {
  if (points.length === 0) return [0, 0];
  const i = Math.max(0, Math.floor((points.length - 1) / 2));
  const a = points[i];
  const b = points[Math.min(i + 1, points.length - 1)];
  return [(a[0] + b[0]) / 2, (a[1] + b[1]) / 2];
}

/** Whether node n matches the search text: id, operator, object, predicate. */
export function matches(n: Node, q: string): boolean {
  const s = q.trim().toLowerCase();
  if (!s) return false;
  // Digits are a node id or a literal in a predicate ([Year]=2024): both.
  if (/^\d+$/.test(s) && n.id === Number(s)) return true;
  const hay = [n.physicalOp, n.logicalOp, n.object, n.index, n.alias, ...n.predicates.map((p) => p.formatted || p.raw)];
  return hay.some((h) => h && h.toLowerCase().includes(s));
}
