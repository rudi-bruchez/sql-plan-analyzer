// The Overview tab (spec 9.6): the statement as a whole, grouped like the
// properties panel. Every value is a field the server sent (plan/model.go,
// internal/server): waits, their total and ratio, the forced plan flag, the
// grant used, the memory operators, the inconsistent counters and the
// unattributed CPU decisions, the batch totals. This file only formats,
// groups and orders them; the sorts are display choices.

import { bytes, count, ms, NA, num, share } from './format';
import type { Group, Prop } from './properties';
import { operatorName } from './topops';
import type { Finding, PlanSummary, Statement, StatementSummary, StatsUsage, Wait, Warning } from './types';
import { waitMeaning } from './waits';

export const OVERVIEW_GROUPS = [
  'Execution',
  'Waits',
  'Memory',
  'Warnings',
  'Statistics used',
  'Compilation',
  'Parameters',
  'Missing indexes',
] as const;

export const FORCED_PLAN = 'plan forced (USE PLAN hint or Query Store)';
export const INCONSISTENT = 'operator counters exceed the statement totals';

const MUTED = new Set(['', NA, '0', 'false', '0 ms', '0 bytes']);

function row(label: string, value: string, extra: Partial<Prop> = {}): Prop {
  return { label, names: [label], value, muted: MUTED.has(value), ...extra };
}

/** Total wait time over elapsed time (Go: Statement.waitRatio). */
export function waitRatio(st: Statement): number | null {
  return st.waitRatio;
}

/** A ratio of times, two decimals: waits add up over threads and can exceed 1. */
export function ratio(v: number | null): string {
  return v === null ? NA : v.toFixed(2);
}

const kb = (v: number | null) => (v === null ? NA : bytes(v * 1024));

const RATIO_NOTE = 'waits add up over threads, so the ratio can exceed 1; it is not a part of the elapsed time';

/** The wait rows: each wait with its bar against the longest, then the total and the ratio. */
function waitRows(waits: Wait[], total: number | null, r: number | null): Prop[] {
  if (waits.length === 0) return [row('Waits', 'none reported by the plan', { muted: true })];
  const longest = waits[0].timeMs;
  const rows = waits.map((w) =>
    row(w.type, `${ms(w.timeMs)} (${count(w.count)} waits)`, {
      names: [w.type, 'WaitStats'],
      note: ['measured', waitMeaning(w.type)].filter(Boolean).join(': '),
      bar: longest > 0 ? w.timeMs / longest : 0,
    }),
  );
  rows.push(row('Total wait time', ms(total), { names: ['waitTotalMs'], note: 'measured' }));
  rows.push(row('Wait time / elapsed time', ratio(r), { names: ['waitRatio'], note: RATIO_NOTE }));
  return rows;
}

const WARNING_KINDS: Record<string, string> = {
  SpillToTempDb: 'Spill to tempdb',
  SortSpillDetails: 'Sort spill',
  HashSpillDetails: 'Hash spill',
  ExchangeSpillDetails: 'Exchange spill',
  PlanAffectingConvert: 'Implicit conversion',
  ColumnsWithNoStatistics: 'Columns without statistics',
  MemoryGrantWarning: 'Memory grant',
  NoJoinPredicate: 'No join predicate',
  Wait: 'Wait',
  UnmatchedIndexes: 'Unmatched indexes',
};

function warningRow(w: Warning, prefix = ''): Prop {
  return row(`${prefix}${WARNING_KINDS[w.kind] ?? w.kind}`, w.message, {
    names: [w.kind],
    severity: 'warning',
    muted: false,
    ...(w.nodeId >= 0 ? { nodeLink: w.nodeId } : {}),
  });
}

/** Every warning of the statement, plan-level and operator-level, grouped by kind. */
function warningRows(st: Statement): Prop[] {
  const all = [...st.warnings, ...st.nodes.flatMap((n) => n.warnings)];
  const kinds = [...new Set(all.map((w) => w.kind))].sort((a, b) => a.localeCompare(b));
  return kinds.flatMap((k) => all.filter((w) => w.kind === k).map((w) => warningRow(w)));
}

function attrs(st: Statement): Map<string, string> {
  return new Map(st.attributes.map((a) => [a.name, a.value]));
}

/** StatementParameterizationType as measured in Task 0 (lab/capture/README.md). */
const PARAMETERIZATION: Record<string, string> = {
  '0': 'not parameterized (0)',
  '1': 'parameterized by the client, sp_executesql (1)',
  '2': 'auto-parameterized (2)',
};

/** The highlights Go decided on a statistics row, as a severity and a note. */
function statsMarks(s: StatsUsage): Partial<Prop> {
  const why = [
    s.old ? 'old: last update more than 30 days before the plan was loaded' : '',
    s.highModifications ? 'many modifications since the update' : '',
    s.lowSampling ? 'sampled under 10 %' : '',
  ].filter(Boolean);
  return why.length ? { severity: 'warning', note: why.join('; ') } : {};
}

function finding(st: Statement, ruleId: string): Finding[] {
  return st.findings.filter((f) => f.ruleId === ruleId);
}

/** The Overview of one statement, groups in the order of spec 9.6. */
export function overviewGroups(st: Statement): Group[] {
  const g = new Map<string, Group>(OVERVIEW_GROUPS.map((name) => [name, { name, rows: [] }]));
  const add = (name: (typeof OVERVIEW_GROUPS)[number], p: Prop) => g.get(name)!.rows.push(p);
  const a = attrs(st);
  const estimated = st.type === 'estimated';
  const nodeName = (id: number) => {
    const n = st.nodes.find((x) => x.id === id);
    return n ? `node ${id}, ${operatorName(n)}` : `node ${id}`;
  };

  // Execution.
  if (estimated) {
    add('Execution', row('Plan type', 'estimated: nothing was measured', { names: ['type'] }));
  } else {
    add('Execution', row('Elapsed', ms(st.elapsedMs), { names: ['ElapsedTime'], note: 'measured' }));
    add('Execution', row('CPU', ms(st.cpuMs), { names: ['CpuTime'], note: 'measured' }));
    if (st.udfElapsedMs !== null || st.udfCpuMs !== null) {
      add('Execution', row('Scalar UDF elapsed', ms(st.udfElapsedMs), { names: ['UdfElapsedTime'], note: 'measured' }));
      add('Execution', row('Scalar UDF CPU', ms(st.udfCpuMs), { names: ['UdfCpuTime'], note: 'measured' }));
    }
  }
  add('Execution', row('Degree of parallelism', String(st.dop), { names: ['DegreeOfParallelism'] }));
  if (a.has('ThreadStat.Branches')) add('Execution', row('Branches', a.get('ThreadStat.Branches')!, { names: ['ThreadStat.Branches'] }));
  if (a.has('ThreadStat.UsedThreads')) add('Execution', row('Threads used', a.get('ThreadStat.UsedThreads')!, { names: ['ThreadStat.UsedThreads'] }));
  for (const [k, v] of a) {
    const m = /^ThreadStat\.ThreadReservation\[(.*)\]\.ReservedThreads$/.exec(k);
    if (m) add('Execution', row(`Threads reserved, NUMA node ${m[1]}`, v, { names: [k] }));
  }
  if (!estimated && st.nodes.length) add('Execution', row('Rows returned', count(st.rowsReturned), { names: ['rowsReturned', 'ActualRows'], note: 'measured' }));
  if (st.countersInconsistent) {
    add('Execution', row('Counters', INCONSISTENT, { names: ['countersInconsistent'], severity: 'warning', muted: false, note: 'unattributed CPU is not shown; the CPU percentages are taken over the sum of self CPU' }));
  } else if (st.unattributedCpuListed && st.unattributedCpuMs !== null) {
    add('Execution', row('CPU not reported by any operator', ms(st.unattributedCpuMs), { names: ['unattributedCpuMs'], note: 'measured: CpuTime minus the self CPU of the operators' }));
  }
  if (st.arithmeticWarning) {
    add('Execution', row('Arithmetic', "the sum of self CPU exceeds the statement CPU: this tool's arithmetic is at fault", { names: ['arithmeticWarning'], severity: 'warning', muted: false }));
  }

  // Waits.
  for (const p of waitRows(st.waits, st.waitTotalMs, st.waitRatio)) add('Waits', p);

  // Memory.
  const m = st.memory;
  if (!m) {
    add('Memory', row('Memory grant', 'none', { names: ['MemoryGrantInfo'], muted: true }));
  } else {
    add('Memory', row('Granted', kb(m.grantedMemory), { names: ['GrantedMemory'] }));
    add('Memory', row('Max used', kb(m.maxUsedMemory), { names: ['MaxUsedMemory'], note: 'measured' }));
    add('Memory', row('Used of the grant', share(m.usedFraction), { names: ['usedFraction'], note: 'measured', bar: m.usedFraction ?? undefined }));
    for (const f of finding(st, 'memory-grant')) add('Memory', row('Verdict', f.message, { names: [f.ruleId], severity: f.severity, muted: false, note: f.explanation }));
    add('Memory', row('Serial required', kb(m.serialRequiredMemory), { names: ['SerialRequiredMemory'] }));
    add('Memory', row('Serial desired', kb(m.serialDesiredMemory), { names: ['SerialDesiredMemory'] }));
    add('Memory', row('Required', kb(m.requiredMemory), { names: ['RequiredMemory'] }));
    add('Memory', row('Desired', kb(m.desiredMemory), { names: ['DesiredMemory'] }));
    add('Memory', row('Requested', kb(m.requestedMemory), { names: ['RequestedMemory'] }));
    add('Memory', row('Max query memory', kb(m.maxQueryMemory), { names: ['MaxQueryMemory'] }));
    add('Memory', row('Grant wait time', ms(m.grantWaitTimeMs), { names: ['GrantWaitTime'] }));
    if (m.lastRequestedMemory !== null) add('Memory', row('Last requested', kb(m.lastRequestedMemory), { names: ['LastRequestedMemory'] }));
    if (m.feedbackAdjusted) add('Memory', row('Feedback adjustment', m.feedbackAdjusted, { names: ['IsMemoryGrantFeedbackAdjusted'] }));
  }
  for (const o of st.memoryOperators) {
    const parts = [`memory fraction input ${num(o.fractionInput)}, output ${num(o.fractionOutput)}`];
    if (o.usedKb !== null) parts.push(`used ${kb(o.usedKb)}, ${share(o.usedOfGrant)} of the grant`);
    add('Memory', row(nodeName(o.nodeId), parts.join('; '), { names: ['MemoryFractions', 'UsedMemoryGrant'], nodeLink: o.nodeId, muted: false }));
  }
  for (const n of st.nodes) {
    for (const w of n.warnings.filter((x) => /Spill/.test(x.kind))) add('Memory', warningRow(w, `Node ${n.id}: `));
  }

  // Warnings.
  const ws = warningRows(st);
  if (ws.length === 0) add('Warnings', row('Warnings', 'none', { muted: true }));
  for (const p of ws) add('Warnings', p);

  // Statistics used.
  for (const s of st.statsUsage) {
    add(
      'Statistics used',
      row(`${s.table} ${s.name}`, `last update ${s.lastUpdate || NA}, ${count(s.modificationCount)} modifications, sampled ${s.samplingPercent === null ? NA : num(s.samplingPercent) + ' %'}`, {
        names: ['StatisticsInfo', s.name],
        muted: false,
        ...statsMarks(s),
      }),
    );
  }
  for (const w of [...st.warnings, ...st.nodes.flatMap((n) => n.warnings)].filter((x) => x.kind === 'ColumnsWithNoStatistics')) {
    add('Statistics used', warningRow(w));
  }
  if (g.get('Statistics used')!.rows.length === 0) add('Statistics used', row('Statistics', 'none listed by the plan', { muted: true }));

  // Compilation.
  const comp = (label: string, name: string, unit = '') => {
    const v = a.get(name);
    if (v !== undefined) add('Compilation', row(label, unit ? `${num(Number(v))} ${unit}` : v, { names: [name] }));
  };
  comp('Compile time', 'QueryPlan.CompileTime', 'ms');
  comp('Compile CPU', 'QueryPlan.CompileCPU', 'ms');
  comp('Compile memory', 'QueryPlan.CompileMemory', 'KB');
  comp('Optimization level', 'Statement.StatementOptmLevel');
  comp('Early abort reason', 'Statement.StatementOptmEarlyAbortReason');
  comp('Cardinality estimation model', 'Statement.CardinalityEstimationModelVersion');
  comp('Cached plan size', 'QueryPlan.CachedPlanSize', 'KB');
  if (st.parameterizationType || st.autoParameterized) {
    // The codes measured in Task 0 (lab/capture/README.md).
    const words = st.autoParameterized ? 'auto-parameterized' : (PARAMETERIZATION[st.parameterizationType] ?? st.parameterizationType);
    add('Compilation', row('Parameterization', words, { names: ['StatementParameterizationType'], muted: st.parameterizationType === '0' && !st.autoParameterized }));
  }
  comp('Retrieved from cache', 'Statement.RetrievedFromCache');
  comp('Non-parallel plan reason', 'QueryPlan.NonParallelPlanReason');
  if (st.queryHash) add('Compilation', row('Query hash', st.queryHash, { names: ['QueryHash'] }));
  if (st.queryPlanHash) add('Compilation', row('Query plan hash', st.queryPlanHash, { names: ['QueryPlanHash'] }));
  if (st.planForced) add('Compilation', row('Forced plan', FORCED_PLAN, { names: ['QueryPlan.UsePlan'], severity: 'info', muted: false }));
  comp('Plan guide', 'Statement.PlanGuideName');
  comp('Plan guide database', 'Statement.PlanGuideDB');
  comp('Query Store hint', 'Statement.QueryStoreStatementHintText');
  comp('Query Store hint id', 'Statement.QueryStoreStatementHintId');
  comp('Query Store hint source', 'Statement.QueryStoreStatementHintSource');
  comp('Query variant id', 'QueryPlan.QueryVariantID');
  for (const [k, v] of a) {
    const d = /^Dispatcher\.ParameterSensitivePredicate\[(\d+)\]\.(.*)$/.exec(k);
    if (d) add('Compilation', row(`Parameter sensitive plan dispatcher ${Number(d[1]) + 1}: ${d[2]}`, v, { names: [k], sql: d[2] === 'Predicate' }));
  }
  for (const [k, v] of a) {
    const o = /^SetOptions\.(.*)$/.exec(k);
    if (!o) continue;
    const off = st.nonDefaultSetOptions.includes(o[1]);
    add('Compilation', row(`SET ${o[1]}`, v, { names: [k], muted: false, ...(off ? { severity: 'warning' as const, note: 'not the default' } : {}) }));
  }
  comp('Trace flags at compile time', 'TraceFlags.Compile');
  comp('Trace flags at run time', 'TraceFlags.Runtime');
  comp('SQL Server build', 'ShowPlanXML.Build');

  // Parameters.
  for (const p of st.parameters) {
    add('Parameters', {
      label: `${p.name} ${p.type}`,
      names: [p.name],
      estimated: p.compiled || NA,
      actual: estimated ? NA : p.runtime || NA,
      muted: false,
      ...(p.differs ? { severity: 'warning' as const, note: 'compiled and runtime values differ' } : {}),
    });
  }
  if (st.parameters.length === 0) add('Parameters', row('Parameters', 'none', { muted: true }));

  // Missing indexes.
  add('Missing indexes', row('Missing indexes', String(st.missingIndexes.length), { names: ['MissingIndexes'], tab: st.missingIndexes.length ? 'Missing indexes' : undefined, muted: st.missingIndexes.length === 0 }));
  for (const mi of st.missingIndexes) {
    add('Missing indexes', row(mi.table, `impact ${num(mi.impact)} %`, { names: ['MissingIndex'], tab: 'Missing indexes', note: 'optimizer estimate', muted: false }));
  }

  return OVERVIEW_GROUPS.map((name) => g.get(name)!);
}

function statementLabel(s: StatementSummary): string {
  return `Statement ${s.index + 1}: ${s.firstLine || s.kind}`;
}

/**
 * The Overview of the whole batch, for the root of the statements tree
 * (spec 9.6): the server's totals, the waits it added up, every warning,
 * and the statements ranked by elapsed time, or by estimated cost when no
 * statement was measured.
 */
export function batchOverview(ps: PlanSummary): Group[] {
  const sts = ps.statements;
  const measured = sts.some((s) => s.elapsedMs !== null);
  const totals: Group = {
    name: 'Batch',
    rows: [
      row('Statements', String(sts.length), { names: ['statements'] }),
      row('Elapsed', ms(ps.elapsedMs), { names: ['elapsedMs'], note: 'measured, statements that have a time' }),
      row('CPU', ms(ps.cpuMs), { names: ['cpuMs'], note: 'measured, statements that have a time' }),
    ],
  };
  const waits: Group = { name: 'Waits', rows: waitRows(ps.waits, ps.waitTotalMs, ps.waitRatio) };
  const warns = sts.flatMap((s) => s.warnings.map((w) => warningRow(w, `Statement ${s.index + 1}: `)).map((p) => ({ ...p, statement: s.index })));
  const warnings: Group = { name: 'Warnings', rows: warns.length ? warns : [row('Warnings', 'none', { muted: true })] };

  const byElapsed = (x: StatementSummary, y: StatementSummary) => {
    if (x.elapsedMs === null || y.elapsedMs === null) return x.elapsedMs === y.elapsedMs ? x.index - y.index : x.elapsedMs === null ? 1 : -1;
    return y.elapsedMs - x.elapsedMs || x.index - y.index;
  };
  const byCost = (x: StatementSummary, y: StatementSummary) => y.estimatedCost - x.estimatedCost || x.index - y.index;
  const ranked = [...sts].sort(measured ? byElapsed : byCost);
  const statements: Group = {
    name: 'Statements',
    rows: ranked.map((s) =>
      measured
        ? row(statementLabel(s), `${ms(s.elapsedMs)}, ${share(s.elapsedShare)} of the batch elapsed`, {
            names: ['elapsedMs'],
            statement: s.index,
            bar: s.elapsedShare ?? 0,
            note: 'measured',
            muted: false,
          })
        : row(statementLabel(s), `cost ${num(s.estimatedCost)}, ${share(s.estimatedCostShare)} of the batch estimated cost`, {
            names: ['estimatedCost'],
            statement: s.index,
            bar: s.estimatedCostShare ?? 0,
            note: 'estimate, not a measurement',
            muted: false,
          }),
    ),
  };
  return [totals, statements, waits, warnings];
}
