import { describe, expect, it } from 'vitest';
import { iconFor, matches, METRICS, metricFor, shownWeight } from './diagram';
import fixture from './fixtures/row_par16.json';
import type { Node } from './types';

const nodes = (fixture as unknown as { statements: { nodes: Node[] }[] }).statements[0].nodes;
const node = (id: number) => nodes.find((n) => n.id === id)!;

describe('iconFor', () => {
  it('draws an exchange by what it does and a lookup as a lookup', () => {
    expect(iconFor(node(0))).toBe('/icons/GatherStreams.png');
    expect(iconFor({ physicalOp: 'Clustered Index Seek', logicalOp: 'Clustered Index Seek', lookup: true })).toBe('/icons/KeyLookup.png');
  });
  it('never puts plan text in the path', () => {
    const odd = { physicalOp: '"><script>x</script>', logicalOp: '../../etc', lookup: false };
    expect(iconFor(odd)).toBe('/icons/IteratorCatchall.png');
  });
});

describe('metricFor', () => {
  it('defaults by plan type and falls back when the chosen metric has no values', () => {
    expect(metricFor('', 'actual').key).toBe('selfElapsed');
    expect(metricFor('', 'estimated').key).toBe('ownCost');
    expect(metricFor('selfCpu', 'actualNoTimes').key).toBe('ownCost');
    expect(metricFor('logicalReads', 'actual').key).toBe('logicalReads');
  });
});

describe('matches', () => {
  it('finds by node id and by operator text', () => {
    expect(nodes.filter((n) => matches(n, '10')).map((n) => n.id)).toEqual([10]);
    expect(nodes.filter((n) => matches(n, 'hash')).map((n) => n.id)).toEqual([7, 10]);
  });
  it('matches digits in predicate text as well as the node id', () => {
    const scan = { ...node(9), predicates: [{ kind: 'residual', raw: '[Year]=2024', formatted: '[Year] = 2024' }] };
    expect(matches(scan, '2024')).toBe(true);
    expect(matches(scan, '9')).toBe(true);
    expect(matches(scan, '2025')).toBe(false);
  });
});

describe('shownWeight', () => {
  it('uses the subtree total on a collapsed node', () => {
    const cpu = METRICS.find((m) => m.key === 'selfCpu')!;
    expect(shownWeight(cpu, node(11), false)).toBe(node(11).selfCpuMs);
    expect(shownWeight(cpu, node(11), true)).toBe(node(11).segmentCpuMs);
  });
});
