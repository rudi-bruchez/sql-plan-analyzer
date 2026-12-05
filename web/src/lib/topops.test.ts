import { describe, expect, it } from 'vitest';
import { sortRows } from './grid';
import { operatorRows, segmentRows } from './topops';
import par16 from './fixtures/row_par16.json';
import overshoot from './fixtures/serial_above_overshoot2.json';
import type { Statement } from './types';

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
  it('does not fold a high-volume branch with little CPU when sorted by rows', () => {
    // Node 13 (the scan, 2,000,000 rows) adds no CPU to its parent segment,
    // node 12 (a Compute Scalar without counters, 4,000,000 rows): folded by
    // CPU, kept by rows.
    const byCpu = segmentRows(rp, 'segmentCpuMs');
    expect(byCpu.map((r) => r.nodeId)).not.toContain(13);
    expect(byCpu.find((r) => r.nodeId === 12)?.folded).toContain(13);
    const byRows = segmentRows(rp, 'segmentRows');
    expect(byRows.map((r) => r.nodeId)).toContain(13);
    expect(byRows.map((r) => r.nodeId)).toContain(12);
  });
  it('has no elapsed value on a parallel plan', () => {
    const rows = segmentRows(rp);
    expect(rows.length).toBeGreaterThan(0);
    expect(rows.every((r) => r.segmentElapsedMs === null)).toBe(true);
  });
});
