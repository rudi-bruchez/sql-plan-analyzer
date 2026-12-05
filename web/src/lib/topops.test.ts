import { describe, expect, it } from 'vitest';
import { sortRows } from './grid';
import { operatorRows, segmentColumns, segmentRows } from './topops';
import par16 from './fixtures/row_par16.json';
import overshoot from './fixtures/serial_above_overshoot2.json';
import type { Node, Statement } from './types';

const first = (f: unknown) => (f as { statements: Statement[] }).statements.find((s) => s.nodes.length > 0)!;
const rp = first(par16);
const so = first(overshoot);

describe('operatorRows on row_par16', () => {
  const rows = sortRows(operatorRows(rp), 'selfElapsedMs', 'desc');
  const ops = rows.filter((r) => r.kind === 'operator');

  it('has one operator row per node', () => {
    expect(ops).toHaveLength(rp.nodes.length);
  });
  it('puts node 10 first among operator rows, and no exchange first', () => {
    expect(ops[0].nodeId).toBe(10);
    expect(ops[0].exchange).toBe(false);
  });
  it('has a row for the CPU not reported by any operator, 667 +- 2 ms', () => {
    const u = rows.filter((r) => r.kind === 'unattributed');
    expect(u).toHaveLength(1);
    expect(u[0].operator).toBe('CPU not reported by any operator');
    expect(Math.abs((u[0].selfCpuMs ?? 0) - 667)).toBeLessThanOrEqual(2);
  });
  it('has one exchange wait row, node 11 (503 ms), ranked above node 10', () => {
    const waits = rows.filter((r) => r.kind === 'exchangeWait');
    expect(waits.map((r) => r.nodeId)).toEqual([11]);
    expect(waits[0].operator).toBe('wait at exchange 11 not explained by its branch');
    expect(Math.abs((waits[0].selfElapsedMs ?? 0) - 503)).toBeLessThanOrEqual(1);
    const at = (pred: (r: (typeof rows)[number]) => boolean) => rows.findIndex(pred);
    expect(at((r) => r.kind === 'exchangeWait' && r.nodeId === 11)).toBeLessThan(at((r) => r.kind === 'operator' && r.nodeId === 10));
  });
});

describe('operatorRows on serial_above_overshoot2', () => {
  it('ranks the exchange wait row of node 6 above the Sort (node 12)', () => {
    const rows = sortRows(operatorRows(so), 'selfElapsedMs', 'desc');
    const wait6 = rows.findIndex((r) => r.kind === 'exchangeWait' && r.nodeId === 6);
    const sort12 = rows.findIndex((r) => r.kind === 'operator' && r.nodeId === 12);
    expect(wait6).toBeGreaterThanOrEqual(0);
    expect(rows[sort12].operator).toBe('Sort');
    expect(wait6).toBeLessThan(sort12);
  });
});

describe('segmentRows on row_par16', () => {
  it('does not fold a high-volume branch when sorted by rows, and folds by the sorted metric', () => {
    // Segment rows count actual rows only (Go): node 12, a Compute Scalar
    // without counters, adds no rows, so the scan below it (node 13) folds
    // into it by rows, and by CPU too (697 vs 697 ms). The 2,000,000-row
    // branch at node 12 stays its own row both ways (its parent, node 11,
    // has 4,000,000 rows and 1,079 ms). The fold depends on the metric:
    // node 11 (4,000,000 rows) folds into node 10 (4,000,301) by rows but
    // not by CPU (1,079 against 1,397 ms).
    const byCpu = segmentRows(rp, 'segmentCpuMs');
    expect(byCpu.map((r) => r.nodeId)).not.toContain(13);
    expect(byCpu.find((r) => r.nodeId === 12)?.folded).toContain(13);
    expect(byCpu.map((r) => r.nodeId)).toContain(11);
    const byRows = segmentRows(rp, 'segmentRows');
    expect(byRows.map((r) => r.nodeId)).toContain(12);
    expect(byRows.map((r) => r.nodeId)).not.toContain(11);
  });
  it('has no elapsed value on a parallel plan', () => {
    const rows = segmentRows(rp);
    expect(rows.length).toBeGreaterThan(0);
    expect(rows.every((r) => r.segmentElapsedMs === null)).toBe(true);
  });
});

describe('the unattributed CPU row', () => {
  it('follows the Go flag: a negative value within rounding has no row', () => {
    const neg = { ...rp, unattributedCpuMs: -2, unattributedCpuShare: null, unattributedCpuListed: false };
    expect(operatorRows(neg).filter((r) => r.kind === 'unattributed')).toHaveLength(0);
    const zero = { ...rp, unattributedCpuMs: 0, unattributedCpuShare: 0, unattributedCpuListed: true };
    expect(operatorRows(zero).filter((r) => r.kind === 'unattributed')).toHaveLength(1);
  });
});

describe('the Actual % column', () => {
  it('is the measured cost share on the chosen basis', () => {
    const n10 = rp.nodes.find((n) => n.id === 10)!;
    const pick = (b: 'cpu' | 'io' | 'combined') => operatorRows(rp, [], b);
    expect(pick('cpu').find((r) => r.nodeId === 10 && r.kind === 'operator')!.share).toBe(n10.cpuShare);
    expect(pick('io').find((r) => r.nodeId === 10 && r.kind === 'operator')!.share).toBe(n10.ioShare);
    expect(operatorRows(rp).find((r) => r.nodeId === 10 && r.kind === 'operator')!.share).toBe(n10.combinedShare);
    expect(pick('cpu').find((r) => r.kind === 'unattributed')!.share).toBe(rp.unattributedCpuShare);
    expect(pick('io').find((r) => r.kind === 'unattributed')!.share).toBeNull();
    const root = segmentRows(rp, 'segmentRows', [], 'cpu').find((r) => r.nodeId === 0)!;
    expect(root.share).toBe(rp.nodes.find((n) => n.id === 0)!.segmentCpuShare);
    expect(root.segmentRowsShare).toBeCloseTo(1, 9);
  });
});

describe('segment folding threshold', () => {
  // Two nodes: a parent whose segment CPU is a given multiple of its child's.
  const pair = (parentCpu: number): Statement => {
    const base = rp.nodes[0];
    const parent: Node = { ...base, id: 0, parentId: -1, children: [1], segmentCpuMs: parentCpu };
    const child: Node = { ...base, id: 1, parentId: 0, children: [], segmentCpuMs: 100 };
    return { ...rp, nodes: [parent, child] };
  };
  const ids = (st: Statement) => segmentRows(st, 'segmentCpuMs').map((r) => r.nodeId);
  it('folds a child whose parent is at most 1.1 times its value', () => {
    expect(ids(pair(109))).toEqual([0]);
    expect(ids(pair(100 * 1.1))).toEqual([0]);
  });
  it('keeps a child whose parent is more than 1.1 times its value', () => {
    expect(ids(pair(111))).toEqual([0, 1]);
  });
});

describe('segmentColumns', () => {
  it('says actual or estimated rows by plan type', () => {
    const label = (t: Statement['type']) => segmentColumns(t).find((c) => c.key === 'segmentRows')!.label;
    expect(label('actual')).toBe('Actual rows');
    expect(label('actualNoTimes')).toBe('Actual rows');
    expect(label('estimated')).toBe('Est. rows');
  });
});
