import { describe, expect, it } from 'vitest';
import { filterGroups, groupProperties, groupText, highlight, panelText, type Decisions } from './properties';
import par16 from './fixtures/row_par16.json';
import overshoot from './fixtures/serial_above_overshoot2.json';
import cspt from './fixtures/compute_scalar_pass_through.json';
import spill from './fixtures/spilltotempdb.json';
import keyset from './fixtures/keyset_cursor.json';
import forced from './fixtures/forced_qs.json';
import type { Node, Statement } from './types';

const plans = { par16, overshoot, cspt, spill, keyset, forced } as unknown as Record<string, { statements: Statement[] }>;
const rp = plans.par16.statements[0];
const node = (st: Statement, id: number) => st.nodes.find((n) => n.id === id)!;
const none: Decisions = { underestimatedNodeIds: [], overestimatedNodeIds: [], spillNodeIds: [] };

describe('groupProperties', () => {
  it('puts every attribute of every fixture node in exactly one group', () => {
    let checked = 0;
    for (const p of Object.values(plans)) {
      for (const st of p.statements) {
        for (const n of st.nodes) {
          const names = groupProperties(n, st).flatMap((g) => g.rows.flatMap((r) => r.names));
          for (const a of n.attributes) {
            expect(names.filter((x) => x === a.name), `${a.name} on node ${n.id}`).toHaveLength(1);
            checked++;
          }
        }
      }
    }
    expect(checked).toBeGreaterThan(1000);
  });

  it('keeps the order of spec 9.5', () => {
    expect(groupProperties(node(rp, 11), rp).map((g) => g.name)).toEqual([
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
    ]);
  });

  it('shows estimated and actual rows on one line', () => {
    const n = node(rp, 11);
    const rows = groupProperties(n, rp).find((g) => g.name === 'Rows and executions')!.rows;
    const line = rows.filter((r) => r.label === 'Rows per execution');
    expect(line).toHaveLength(1);
    expect(line[0].estimated).toBe('2,000,000');
    expect(line[0].actual).toBe('2,000,000');
    expect(rows.some((r) => r.label.startsWith('Actual rows'))).toBe(false);
  });

  it('sorts the other attributes alphabetically', () => {
    const labels = groupProperties(node(rp, 13), rp).find((g) => g.name === 'Other attributes')!.rows.map((r) => r.label);
    expect(labels).toEqual([...labels].sort((a, b) => a.localeCompare(b)));
  });

  it('marks the coordinator and the busiest thread from the API', () => {
    const t = groupProperties(node(rp, 11), rp).find((g) => g.name === 'Parallelism and per-thread counters')!.threads!;
    expect(t.filter((r) => r.coordinator).map((r) => r.thread)).toEqual([0]);
    expect(t.filter((r) => r.busiest).map((r) => r.thread)).toEqual([14]);
  });

  it('finds EstimateRebinds with the filter, and copies a group as text', () => {
    const groups = groupProperties(node(rp, 11), rp);
    const found = filterGroups(groups, 'estimaterebinds').filter((g) => g.name !== 'Summary');
    expect(found.flatMap((g) => g.rows.map((r) => r.label))).toEqual(['Estimated rebinds']);
    expect(groupText(found[0])).toContain('Estimated rebinds');
    expect(panelText(node(rp, 11), groups)).toContain('Per-thread counters');
  });
});

describe('fix round 1', () => {
  const ks = plans.keyset.statements.find((s) => s.nodes.length > 0)!;
  const rowOf = (n: Node, st: Statement, group: string, label: string) =>
    groupProperties(n, st).find((g) => g.name === group)!.rows.find((r) => r.label === label);

  it('labels the data size estimated without actual rows, and says what it is with them', () => {
    expect(ks.type).toBe('estimated');
    expect(rowOf(node(ks, 0), ks, 'Rows and executions', 'Data size')!.note).toBe('estimated');
    expect(rowOf(node(rp, 13), rp, 'Rows and executions', 'Data size')!.note).toBe('actual rows × estimated row size');
  });

  it('shows no measured time row on an estimated plan', () => {
    expect(groupProperties(node(ks, 0), ks).find((g) => g.name === 'Time and CPU')!.rows).toEqual([]);
    expect(rowOf(node(rp, 13), rp, 'Time and CPU', 'Self elapsed')).toBeDefined();
  });

  it('links each output column to the operator Go names', () => {
    const out = groupProperties(node(rp, 0), rp).find((g) => g.name === 'Output list and defined values')!.rows.filter((r) => r.label === 'Output column');
    expect(out.map((r) => r.nodeLink)).toEqual([9, 3, 4]);
    const moved = { ...node(rp, 0), outputSources: [12, -1, 7] };
    const out2 = groupProperties(moved, rp).find((g) => g.name === 'Output list and defined values')!.rows.filter((r) => r.label === 'Output column');
    expect(out2.map((r) => r.nodeLink)).toEqual([12, undefined, 7]);
  });

  it('highlights an implicit conversion from the Go flag, not from the text', () => {
    expect(highlight(node(rp, 3), none, []).has('Implicit conversion')).toBe(true);
    expect(highlight(node(rp, 12), none, []).has('Implicit conversion')).toBe(false);
    const textOnly = { ...node(rp, 13), implicitConversion: false, predicates: [{ kind: 'residual', raw: 'a=CONVERT_IMPLICIT(int,[b],0)', formatted: '' }] };
    expect(highlight(textOnly, none, []).has('Implicit conversion')).toBe(false);
  });

  it('marks the busiest thread the API names, even when another has more rows', () => {
    const n = { ...node(rp, 11), busiestThread: 3 };
    const t = groupProperties(n, rp).find((g) => g.name === 'Parallelism and per-thread counters')!.threads!;
    expect(t.filter((r) => r.busiest).map((r) => r.thread)).toEqual([3]);
  });

  it('keeps the whole Summary under any filter', () => {
    const groups = groupProperties(node(rp, 11), rp);
    const found = filterGroups(groups, 'zzz');
    expect(found.map((g) => g.name)).toEqual(['Summary']);
    expect(found[0].rows).toEqual(groups[0].rows);
  });
});

describe('highlight', () => {
  const n = (id: number, f: number | null): Node => ({ ...node(rp, 11), id, errorFactor: f, lookup: false });

  it('marks an error factor of 10, and not 9.9, by following the server lists', () => {
    // The server lists node 1 (factor 10) and not node 2 (factor 9.9): Go
    // decides the bound (TestEstimateErrorsBounds), the page follows.
    const d: Decisions = { underestimatedNodeIds: [1], overestimatedNodeIds: [], spillNodeIds: [] };
    expect(highlight(n(1, 10), d, []).has('Error factor')).toBe(true);
    expect(highlight(n(2, 9.9), d, []).has('Error factor')).toBe(false);
    // The lists decide, not the factor carried by the node.
    expect(highlight(n(2, 9.9), { ...d, underestimatedNodeIds: [2] }, []).has('Error factor')).toBe(true);
    expect(highlight(n(1, 10), none, []).has('Error factor')).toBe(false);
    expect(highlight(n(3, 0.1), { ...none, overestimatedNodeIds: [3] }, []).has('Rows per execution')).toBe(true);
  });

  it('marks a spill from spillNodeIds, and skew from the parallel-skew finding', () => {
    const sp = plans.spill.statements.find((s) => s.nodes.length > 0)!;
    expect(highlight(node(sp, 2), { ...none, spillNodeIds: [2] }, sp.findings).has('Warning: SpillToTempDb')).toBe(true);
    expect(highlight(node(sp, 2), none, sp.findings).has('Warning: SpillToTempDb')).toBe(false);
    expect(highlight(node(rp, 11), none, rp.findings).has('Per-thread counters')).toBe(true);
    expect(highlight(node(rp, 13), none, rp.findings).has('Per-thread counters')).toBe(false);
  });
});
