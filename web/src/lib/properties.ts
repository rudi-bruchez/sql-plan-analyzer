// The properties panel (spec 9.5): every property of a node, grouped and
// ordered to be read. Every value is a field or attribute the server sent;
// this file only formats, groups and orders them. What deserves attention is
// decided by Go (the estimate error lists, the spill list, the findings, the
// busiest thread) and highlight() only maps those decisions to rows.

import { factor } from './diagram';
import { bytes, count, estRowsOf, estTotalRowsOf, ms, NA, num, share, threadRows } from './format';
import { DEFAULT_COST_BASIS, costShare, type CostBasis } from './topops';
import type { Finding, Node, Severity, Statement, StatementResponse } from './types';

/** The server's per-statement decisions that highlight() follows. */
export type Decisions = Pick<StatementResponse, 'underestimatedNodeIds' | 'overestimatedNodeIds' | 'spillNodeIds'>;

export interface Prop {
  label: string;
  /** Showplan and API names the row shows: what the filter searches, and each attribute appears in one row only. */
  names: string[];
  /** A single value; or estimated and actual side by side. */
  value?: string;
  estimated?: string;
  actual?: string;
  /** Default or empty: false flag, zero counter, no value. */
  muted: boolean;
  /** The value is SQL text (a predicate or an expression), shown with coloring. */
  sql?: boolean;
  /** The predicate as SQL Server wrote it, one click away. */
  raw?: string;
  /** An Expr name: hovering shows its text, clicking opens it in the Expressions tab. */
  expr?: string;
  exprText?: string;
  /** The operator the value comes from, when it is another one. */
  nodeLink?: number;
  /** A warning or a finding. */
  severity?: Severity;
  /** A note after the label: "estimate", "measured", "basis". */
  note?: string;
  /** Overview: the length of a bar, 0 to 1. */
  bar?: number;
  /** Overview: a tab the row opens (missing indexes). */
  tab?: string;
  /** Overview of a batch: the statement the row opens. */
  statement?: number;
}

export interface ThreadRow {
  thread: number;
  rows: number | null;
  elapsedMs: number | null;
  cpuMs: number | null;
  logicalReads: number | null;
  executions: number;
  coordinator: boolean;
  busiest: boolean;
}

export interface Group {
  name: string;
  rows: Prop[];
  /** The per-thread table, in the parallelism group. */
  threads?: ThreadRow[];
}

export const GROUPS = [
  'Summary',
  'Warnings and findings',
  'Predicates',
  'Rows and executions',
  'Time and CPU',
  'I/O',
  'Memory',
  'Output list and defined values',
  'Parallelism and per-thread counters',
  'Estimated costs',
  'Other attributes',
] as const;
type GroupName = (typeof GROUPS)[number];

const MUTED = new Set(['', NA, '0', 'false', 'no', '0 ms']);
const isMuted = (...vs: (string | undefined)[]) => vs.every((v) => v === undefined || MUTED.has(v));

function one(label: string, names: string[], value: string, extra: Partial<Prop> = {}): Prop {
  return { label, names, value, muted: isMuted(value), ...extra };
}

function pair(label: string, names: string[], estimated: string, actual: string, extra: Partial<Prop> = {}): Prop {
  return { label, names, estimated, actual, muted: isMuted(estimated, actual), ...extra };
}

const yesNo = (b: boolean) => (b ? 'yes' : 'no');
const PER_THREAD = /^RunTimeCountersPerThread\[\d+\]\.(.*)$/;

/** The group of an attribute the server kept by name (plan.Attribute, group Other). */
function attributeGroup(name: string): GroupName {
  const t = PER_THREAD.exec(name);
  if (t) {
    if (/MemoryGrant$/.test(t[1])) return 'Memory';
    if (/Reads?$|ReadAheads$|Scans$/.test(t[1]) && t[1] !== 'ActualEndOfScans') return 'I/O';
    return 'Parallelism and per-thread counters';
  }
  if (name.startsWith('MemoryFractions.') || /Memory|Grant/.test(name)) return 'Memory';
  if (name.startsWith('Parallelism.')) return 'Parallelism and per-thread counters';
  if (name === 'EstimateIO' || name === 'EstimateCPU' || /Cost/.test(name)) return 'Estimated costs';
  return 'Other attributes';
}

const PREDICATE_LABELS: Record<string, string> = {
  seek: 'Seek predicate',
  residual: 'Residual predicate',
  probeResidual: 'Probe residual',
  hashKeysBuild: 'Hash keys (build)',
  hashKeysProbe: 'Hash keys (probe)',
  outerReferences: 'Outer references',
};
const PREDICATE_NAMES: Record<string, string> = {
  seek: 'SeekPredicates',
  residual: 'Predicate',
  probeResidual: 'ProbeResidual',
  hashKeysBuild: 'HashKeysBuild',
  hashKeysProbe: 'HashKeysProbe',
  outerReferences: 'OuterReferences',
};

const BASIS_WORDS: Record<CostBasis, string> = { cpu: 'CPU', io: 'I/O', combined: 'CPU and I/O' };

/**
 * The properties of node n in the order of spec 9.5. basis is the reader's
 * cost basis (spec 8.1.5): the share shown is the node's measured cost share
 * on that basis, the same number as the grids.
 */
export function groupProperties(n: Node, st: Statement, basis: CostBasis = DEFAULT_COST_BASIS): Group[] {
  const g = new Map<GroupName, Group>(GROUPS.map((name) => [name, { name, rows: [] }]));
  const add = (name: GroupName, p: Prop) => g.get(name)!.rows.push(p);
  const estimated = st.type === 'estimated';
  const attr = new Map(n.attributes.map((a) => [a.name, a.value]));

  // 1. Summary.
  add('Summary', one('Operator', ['PhysicalOp', 'LogicalOp'], n.logicalOp && n.logicalOp !== n.physicalOp ? `${n.physicalOp} (${n.logicalOp})` : n.physicalOp));
  if (n.object) add('Summary', one('Object', ['Object', 'Alias'], n.alias ? `${n.object} as ${n.alias}` : n.object));
  if (n.index) add('Summary', one('Index', ['Index'], n.index));
  if (n.implicitConversion) add('Summary', one('Implicit conversion', ['implicitConversion'], 'yes', { note: 'CONVERT_IMPLICIT in a predicate or a defined value' }));
  add('Summary', one('Execution mode', ['EstimatedExecutionMode', 'ActualExecutionMode'], [n.estimatedMode, n.actualMode].filter(Boolean).filter((v, i, a) => a.indexOf(v) === i).join(' / ') || NA));
  if (!estimated) {
    add('Summary', one('Self elapsed', ['selfElapsedMs'], ms(n.selfElapsedMs), { note: 'measured' }));
    add('Summary', one('Self CPU', ['selfCpuMs'], ms(n.selfCpuMs), { note: 'measured' }));
    add('Summary', one('Actual %', ['cpuShare', 'ioShare', 'combinedShare'], share(costShare(n, basis, false)), { note: `measured, on ${BASIS_WORDS[basis]}` }));
    add('Summary', pair('Executions', ['executions'], count(n.estExecutions), count(n.executions)));
    add('Summary', pair('Rows per execution', ['actualRowsPerExecution'], count(estRowsOf(n)), count(n.actualRowsPerExecution)));
    add('Summary', one('Error factor', ['errorFactor'], factor(n.errorFactor)));
    add('Summary', one('Logical reads', ['logicalReads'], count(n.logicalReads)));
    add('Summary', one('Physical reads', ['physicalReads'], count(n.physicalReads)));
  } else {
    add('Summary', one('Estimated rows per execution', ['estRows'], count(estRowsOf(n))));
    add('Summary', one('Estimated own cost', ['ownCost'], num(n.ownCost)));
    add('Summary', one('Estimated subtree cost', ['subtreeCost'], num(n.subtreeCost)));
  }

  // 2. Warnings and findings, before any other property.
  for (const w of n.warnings) add('Warnings and findings', { label: `Warning: ${w.kind}`, names: [w.kind], value: w.message, muted: false, severity: 'warning' });
  for (const f of st.findings.filter((f) => f.nodeId === n.id)) {
    add('Warnings and findings', { label: f.message, names: [f.ruleId], value: f.explanation, muted: false, severity: f.severity });
  }

  // 3. Groups.
  for (const p of n.predicates) {
    add('Predicates', { label: PREDICATE_LABELS[p.kind] ?? p.kind, names: [PREDICATE_NAMES[p.kind] ?? p.kind], value: p.formatted || p.raw, raw: p.raw, sql: true, muted: false });
  }

  const rowsRead = attr.get('EstimatedRowsRead');
  add('Rows and executions', pair('Executions', ['estExecutions', 'ActualExecutions'], count(n.estExecutions), estimated ? NA : count(n.executions)));
  add('Rows and executions', pair('Rows per execution', ['EstimateRows', 'actualRowsPerExecution'], count(estRowsOf(n)), estimated ? NA : count(n.actualRowsPerExecution)));
  add('Rows and executions', pair('Total rows', ['estTotalRows', 'ActualRows'], count(estTotalRowsOf(n)), estimated ? NA : count(n.actualTotalRows)));
  add('Rows and executions', pair('Rows read', ['EstimatedRowsRead', 'ActualRowsRead'], rowsRead === undefined ? NA : count(Number(rowsRead)), count(n.rowsRead)));
  add('Rows and executions', one('Error factor', ['errorFactor'], factor(n.errorFactor), { note: 'actual over estimated, per execution' }));
  add('Rows and executions', one('Estimated rows without row goal', ['EstimateRowsWithoutRowGoal'], count(n.estRowsWithoutRowGoal)));
  add('Rows and executions', one('Estimated rebinds', ['EstimateRebinds'], count(n.estRebinds)));
  add('Rows and executions', one('Estimated rewinds', ['EstimateRewinds'], count(n.estRewinds)));
  add('Rows and executions', one('Not executed', ['notExecuted'], yesNo(n.notExecuted)));
  add('Rows and executions', one('Table cardinality', ['TableCardinality'], count(n.tableCardinality)));
  add('Rows and executions', one('Average row size', ['AvgRowSize'], bytes(n.avgRowSize)));
  // Go computes the size from actual rows when the node has them, from
  // estimated rows otherwise; the row size is always the estimate.
  add('Rows and executions', one('Data size', ['dataBytes'], bytes(n.dataBytes), { note: n.actualTotalRows === null ? 'estimated' : 'actual rows × estimated row size' }));

  // Measured values only exist on an actual plan.
  if (!estimated) {
    add('Time and CPU', one('Self elapsed', ['selfElapsedMs'], ms(n.selfElapsedMs), { note: 'measured' }));
    add('Time and CPU', one('Self CPU', ['selfCpuMs'], ms(n.selfCpuMs), { note: 'measured' }));
    add('Time and CPU', one('Actual %', ['cpuShare', 'ioShare', 'combinedShare'], share(costShare(n, basis, false)), { note: `measured, on ${BASIS_WORDS[basis]}` }));
    add('Time and CPU', one('Subtree elapsed', ['segmentElapsedMs'], ms(n.segmentElapsedMs), { note: 'measured' }));
    add('Time and CPU', one('Subtree CPU', ['segmentCpuMs'], ms(n.segmentCpuMs), { note: 'measured' }));
  }
  if (!estimated && n.exchange) {
    add('Time and CPU', one('Exchange elapsed (raw counter)', ['ActualElapsedms'], ms(n.exchangeRawElapsedMs), { note: 'not a self time' }));
    add('Time and CPU', one('Unexplained exchange wait', ['unexplainedExchangeWaitMs'], ms(n.unexplainedExchangeWaitMs)));
  }

  add('I/O', one('Logical reads', ['ActualLogicalReads'], count(n.logicalReads)));
  add('I/O', one('Physical reads', ['ActualPhysicalReads'], count(n.physicalReads)));
  add('I/O', one('Read-ahead reads', ['ActualReadAheads'], count(n.readAheadReads)));
  add('I/O', one('LOB logical reads', ['ActualLobLogicalReads'], count(n.lobLogicalReads)));
  add('I/O', one('Segment reads', ['SegmentReads'], count(n.segmentReads)));
  add('I/O', one('Segment skips', ['SegmentSkips'], count(n.segmentSkips)));

  const exprs = st.tabs.expressions;
  n.outputList.forEach((col, i) => {
    const bare = col.replace(/^\[|\]$/g, '');
    const e = exprs.find((x) => x.name === bare);
    // The operator below that produces the column, decided by Go.
    const from = n.outputSources[i] ?? -1;
    add('Output list and defined values', {
      label: 'Output column',
      names: ['OutputList'],
      value: col,
      muted: false,
      ...(e ? { expr: e.name, exprText: e.text } : {}),
      ...(from >= 0 ? { nodeLink: from } : {}),
    });
  });
  for (const e of exprs.filter((x) => x.nodeId === n.id)) {
    add('Output list and defined values', { label: 'Defined value', names: ['DefinedValues', e.name], value: `${e.name} = ${e.text}`, expr: e.name, exprText: e.text, sql: true, muted: false });
  }

  add('Parallelism and per-thread counters', one('Parallel', ['Parallel'], yesNo(n.parallel)));
  add('Parallelism and per-thread counters', one('Exchange', ['exchange'], yesNo(n.exchange)));

  if (estimated || n.ownCost !== null) add('Estimated costs', one('Estimated own cost', ['ownCost'], num(n.ownCost)));
  add('Estimated costs', one('Estimated subtree cost', ['EstimatedTotalSubtreeCost'], num(n.subtreeCost)));

  add('Other attributes', one('Lookup', ['Lookup'], yesNo(n.lookup)));
  for (const a of n.attributes) {
    if (a.name === 'EstimatedRowsRead') continue; // on the Rows read line
    add(attributeGroup(a.name), one(a.name, [a.name], a.unit ? `${a.value} ${a.unit}` : a.value));
  }
  g.get('Other attributes')!.rows.sort((a, b) => a.label.localeCompare(b.label));

  const par = g.get('Parallelism and per-thread counters')!;
  par.threads = n.threads.map((t) => ({
    thread: t.thread,
    rows: threadRows(t),
    elapsedMs: t.elapsedMs,
    cpuMs: t.cpuMs,
    logicalReads: t.logicalReads,
    executions: t.executions,
    coordinator: t.thread === 0,
    busiest: n.busiestThread !== null && t.thread === n.busiestThread,
  }));
  if (par.threads.length) par.rows.push({ label: 'Per-thread counters', names: ['RunTimeCountersPerThread'], value: `${par.threads.length} threads`, muted: false });

  return GROUPS.map((name) => g.get(name)!);
}

/**
 * The rows of a node that deserve attention (spec 9.5), as labels. The rule
 * list is written once, here, and each rule reads a decision the server
 * made: the estimate error lists (factor 10 or more, each way, bound
 * included), the spill list, the findings of plan/analysis, and the node's
 * own flags. Nothing is recomputed.
 */
export const RULES: { why: string; labels: (n: Node) => string[]; when: (n: Node, d: Decisions, f: Finding[]) => boolean }[] = [
  {
    why: 'an error factor of 10 or more',
    labels: () => ['Error factor', 'Rows per execution'],
    when: (n, d) => d.underestimatedNodeIds.includes(n.id) || d.overestimatedNodeIds.includes(n.id),
  },
  {
    why: 'a residual predicate on a scan that discards most rows read',
    labels: () => ['Residual predicate', 'Rows read'],
    when: (n, _d, f) => f.some((x) => x.nodeId === n.id && x.ruleId === 'residual-scan'),
  },
  {
    why: 'rows read or received far above rows returned',
    labels: () => ['Total rows'],
    when: (n, _d, f) => f.some((x) => x.nodeId === n.id && x.ruleId === 'late-filter'),
  },
  { why: 'a lookup', labels: () => ['Lookup', 'Operator'], when: (n) => n.lookup },
  {
    why: 'a spill',
    labels: (n) => n.warnings.filter((w) => /Spill/.test(w.kind)).map((w) => `Warning: ${w.kind}`),
    when: (n, d) => d.spillNodeIds.includes(n.id),
  },
  { why: 'an implicit conversion', labels: () => ['Implicit conversion'], when: (n) => n.implicitConversion },
  {
    why: 'a thread with most of the work',
    labels: () => ['Per-thread counters'],
    when: (n, _d, f) => f.some((x) => x.nodeId === n.id && x.ruleId === 'parallel-skew'),
  },
];

export function highlight(n: Node, d: Decisions, findings: Finding[]): Set<string> {
  const out = new Set<string>();
  for (const r of RULES) if (r.when(n, d, findings)) for (const l of r.labels(n)) out.add(l);
  return out;
}

function matches(p: Prop, q: string): boolean {
  return [p.label, ...p.names, p.value, p.estimated, p.actual, p.raw].some((s) => s !== undefined && s.toLowerCase().includes(q));
}

/**
 * The groups with only the rows whose name or value contains q (any case);
 * empty groups dropped. The Summary is always kept whole (spec 9.5: always
 * visible).
 */
export function filterGroups(groups: Group[], q: string): Group[] {
  const t = q.trim().toLowerCase();
  if (!t) return groups;
  return groups
    .map((g) => g.name === 'Summary' ? g : ({ ...g, rows: g.rows.filter((p) => matches(p, t)), threads: g.threads && g.name.toLowerCase().includes(t) ? g.threads : undefined }))
    .filter((g) => g.rows.length > 0 || (g.threads && g.threads.length > 0));
}

/** One row as text. */
export function propText(p: Prop): string {
  if (p.value !== undefined) return `${p.label}: ${p.value}`;
  return `${p.label}: estimated ${p.estimated ?? NA}, actual ${p.actual ?? NA}`;
}

/** A group as text, the per-thread table included. */
export function groupText(g: Group): string {
  const lines = [g.name, ...g.rows.map((p) => '  ' + propText(p))];
  if (g.threads?.length) {
    lines.push('  Thread\tRows\tElapsed\tCPU\tLogical reads\tExecutions');
    for (const t of g.threads) {
      const mark = [t.coordinator ? 'coordinator' : '', t.busiest ? 'busiest' : ''].filter(Boolean).join(', ');
      lines.push(`  ${t.thread}${mark ? ` (${mark})` : ''}\t${count(t.rows)}\t${ms(t.elapsedMs)}\t${ms(t.cpuMs)}\t${count(t.logicalReads)}\t${count(t.executions)}`);
    }
  }
  return lines.join('\n');
}

/** The whole panel as text. */
export function panelText(n: Node, groups: Group[]): string {
  return [`Node ${n.id}: ${n.physicalOp}`, ...groups.filter((g) => g.rows.length || g.threads?.length).map(groupText)].join('\n\n');
}
