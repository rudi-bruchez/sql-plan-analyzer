import { describe, expect, it } from 'vitest';
import { batchOverview, overviewGroups, waitRatio } from './overview';
import { waitMeaning } from './waits';
import cspt from './fixtures/compute_scalar_pass_through.json';
import spill from './fixtures/spilltotempdb.json';
import forced from './fixtures/forced_qs.json';
import type { PlanSummary, Statement, StatementSummary } from './types';
import type { Group } from './properties';

const first = (p: unknown) => (p as { statements: Statement[] }).statements[0];
const texts = (gs: Group[]) => gs.flatMap((g) => g.rows.flatMap((r) => [r.label, r.value ?? '', r.note ?? '']));
const labels = (gs: Group[]) => gs.flatMap((g) => [g.name, ...g.rows.flatMap((r) => [r.label, r.note ?? ''])]);

describe('overviewGroups', () => {
  it('gives compute_scalar_pass_through a wait ratio of 25/20 and no label with "share"', () => {
    const st = first(cspt);
    expect(waitRatio(st)).toBe(25 / 20);
    const gs = overviewGroups(st);
    expect(labels(gs).filter((l) => /share/i.test(l))).toEqual([]);
    const waits = gs.find((g) => g.name === 'Waits')!;
    expect(waits.rows.map((r) => r.label)).toContain('CXSYNC_PORT');
    expect(waits.rows.find((r) => r.label === 'Wait time / elapsed time')?.value).toBe('1.25');
  });

  it('marks spilltotempdb as inconsistent and shows no unattributed CPU', () => {
    const gs = overviewGroups(first(spill));
    expect(texts(gs).some((t) => t.includes('operator counters exceed the statement totals'))).toBe(true);
    expect(texts(gs).some((t) => t.includes('CPU not reported by any operator'))).toBe(false);
  });

  it('shows the unattributed CPU when Go lists it', () => {
    const exec = overviewGroups(first(cspt)).find((g) => g.name === 'Execution')!;
    expect(exec.rows.find((r) => r.label === 'CPU not reported by any operator')?.value).toBe('2 ms');
  });

  it('shows a forced plan in the Compilation group', () => {
    const comp = overviewGroups(first(forced)).find((g) => g.name === 'Compilation')!;
    expect(comp.rows.some((r) => r.value === 'plan forced (USE PLAN hint or Query Store)')).toBe(true);
    const plain = overviewGroups(first(cspt)).find((g) => g.name === 'Compilation')!;
    expect(plain.rows.some((r) => r.value === 'plan forced (USE PLAN hint or Query Store)')).toBe(false);
  });
});

describe('Go decisions read by the Overview', () => {
  it('highlights the statistics rows Go flagged, and only those', () => {
    const st = first(cspt);
    const rows = overviewGroups(st).find((g) => g.name === 'Statistics used')!.rows;
    // compute_scalar_pass_through: [nix_activite_inscription] sampled at 2.88 %.
    expect(st.statsUsage[0].lowSampling).toBe(true);
    expect(rows[0].severity).toBe('warning');
    expect(rows[0].note).toContain('sampled under 10 %');
    const clean = { ...st, statsUsage: st.statsUsage.map((s) => ({ ...s, old: false, highModifications: false, lowSampling: false })) };
    expect(overviewGroups(clean).find((g) => g.name === 'Statistics used')!.rows.some((r) => r.severity)).toBe(false);
  });

  it('marks the SET options and the parameters Go flagged', () => {
    const st = first(forced);
    const comp = (s: Statement) => overviewGroups(s).find((g) => g.name === 'Compilation')!.rows;
    expect(comp(st).some((r) => r.label.startsWith('SET ') && r.severity)).toBe(false);
    const off = comp({ ...st, nonDefaultSetOptions: ['ANSI_NULLS'] }).find((r) => r.label === 'SET ANSI_NULLS')!;
    expect(off.severity).toBe('warning');
    const params = (s: Statement) => overviewGroups(s).find((g) => g.name === 'Parameters')!.rows[0];
    expect(params(st).severity).toBeUndefined();
    expect(params({ ...st, parameters: st.parameters.map((p) => ({ ...p, differs: true })) }).severity).toBe('warning');
  });

  it('shows the rows returned Go found below a root without counters', () => {
    const exec = overviewGroups(first(cspt)).find((g) => g.name === 'Execution')!;
    expect(exec.rows.find((r) => r.label === 'Rows returned')?.value).toBe('1');
  });
});

describe('waitMeaning', () => {
  it('explains the common wait types and their prefixes', () => {
    expect(waitMeaning('PAGEIOLATCH_SH')).not.toBeNull();
    expect(waitMeaning('LCK_M_X')).not.toBeNull();
    expect(waitMeaning('HTBUILD')).not.toBeNull();
    expect(waitMeaning('CXSYNC_PORT')).not.toBeNull();
    expect(waitMeaning('SESSION_WAIT_STATS_CHILDREN')).toBeNull();
    expect(waitMeaning('HTTP_START')).toBeNull();
    expect(waitMeaning('toString')).toBeNull();
    expect(waitMeaning('constructor')).toBeNull();
  });
});

describe('batchOverview', () => {
  const s = (index: number, elapsedMs: number | null, waits: StatementSummary['waits']): StatementSummary => ({
    index,
    parentIndex: -1,
    kind: 'StmtSimple',
    firstLine: `SELECT ${index}`,
    type: 'actual',
    elapsedMs,
    cpuMs: elapsedMs,
    estimatedCost: 1,
    estRows: 1,
    actualRows: 1,
    operationCount: 1,
    warningCount: 0,
    spillCount: 0,
    estimatedCostShare: 1 / 3,
    elapsedShare: elapsedMs === null ? null : elapsedMs / 60,
    waits,
    warnings: [],
    textStart: -1,
    textEnd: -1,
    planText: '',
    textTruncated: false,
    textSource: 'plan',
    queryHash: '',
    statementSqlHandle: '',
    parentObjectId: '',
    databaseContextSettingsId: '',
  });
  // The totals are the server's (internal/server batchTotals, TestBatchTotals):
  // the page shows them as sent.
  const ps: PlanSummary = {
    id: '1',
    name: 'batch',
    engine: 'sqlserver',
    textSource: 'plan',
    statements: [
      s(0, 10, [{ type: 'CXPACKET', timeMs: 4, count: 2 }]),
      s(1, 30, [{ type: 'PAGEIOLATCH_SH', timeMs: 5, count: 1 }]),
      s(2, 20, [{ type: 'CXPACKET', timeMs: 3, count: 1 }]),
    ],
    elapsedMs: 60,
    cpuMs: 60,
    waits: [
      { type: 'CXPACKET', timeMs: 7, count: 3 },
      { type: 'PAGEIOLATCH_SH', timeMs: 5, count: 1 },
    ],
    waitTotalMs: 12,
    waitRatio: 0.2,
  };

  it('ranks the statements by elapsed time and adds up their waits', () => {
    const gs = batchOverview(ps);
    const ranked = gs.find((g) => g.name === 'Statements')!.rows;
    expect(ranked.map((r) => r.statement)).toEqual([1, 2, 0]);
    const waits = gs.find((g) => g.name === 'Waits')!.rows;
    expect(waits.find((r) => r.label === 'CXPACKET')?.value).toBe('7 ms (3 waits)');
    expect(waits.find((r) => r.label === 'Total wait time')?.value).toBe('12 ms');
    expect(labels(gs).filter((l) => /share/i.test(l))).toEqual([]);
  });

  it('ranks by estimated cost when no statement was measured', () => {
    const est: PlanSummary = {
      ...ps,
      statements: [
        { ...s(0, null, []), estimatedCost: 1 },
        { ...s(1, null, []), estimatedCost: 5 },
      ],
      elapsedMs: null,
      waits: [],
      waitTotalMs: null,
      waitRatio: null,
    };
    expect(batchOverview(est).find((g) => g.name === 'Statements')!.rows.map((r) => r.statement)).toEqual([1, 0]);
  });
});
