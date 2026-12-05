import { describe, expect, it } from 'vitest';
import { barPercent, filterProblem, filterRows, sortRows, toTSV } from './grid';

describe('sortRows', () => {
  const rows = [{ v: 3 }, { v: null }, { v: 1 }, { v: 2 }];
  it('puts nulls last in ascending order', () => {
    expect(sortRows(rows, 'v', 'asc').map((r) => r.v)).toEqual([1, 2, 3, null]);
  });
  it('puts nulls last in descending order', () => {
    expect(sortRows(rows, 'v', 'desc').map((r) => r.v)).toEqual([3, 2, 1, null]);
  });
  it('does not change the rows it is given', () => {
    sortRows(rows, 'v', 'asc');
    expect(rows.map((r) => r.v)).toEqual([3, null, 1, 2]);
  });
});

describe('filterRows', () => {
  it('keeps the rows whose operator contains the text, case-insensitively', () => {
    const rows = [{ operator: 'Hash Match' }, { operator: 'Sort' }, { operator: 'HASH Aggregate' }, { operator: 'Nested Loops' }];
    expect(filterRows(rows, { operator: 'hash' }).map((r) => r.operator)).toEqual(['Hash Match', 'HASH Aggregate']);
  });
  it('ignores empty filters', () => {
    expect(filterRows([{ a: 'x' }, { a: 'y' }], { a: '' })).toHaveLength(2);
  });
});

describe('toTSV', () => {
  it('replaces tabs and newlines inside cells by spaces', () => {
    const rows = [{ a: 'one\ttwo', b: 'three\nfour\r\nfive', c: null }];
    expect(toTSV(rows, ['a', 'b', 'c'])).toBe('one two\tthree four five\t');
  });
  it('writes one line per row', () => {
    expect(toTSV([{ a: 1 }, { a: 2 }], ['a'])).toBe('1\n2');
  });
});

describe('filterProblem', () => {
  it('flags a comparison without a number and the grid does not apply it', () => {
    expect(filterProblem('>1.2.3')).not.toBeNull();
    expect(filterProblem('> abc')).not.toBeNull();
    expect(filterProblem('>,')).not.toBeNull();
    expect(filterProblem('=,')).not.toBeNull();
    expect(filterRows([{ v: 0 }, { v: 5 }], { v: '=,' })).toHaveLength(2);
    expect(filterProblem('>100')).toBeNull();
    expect(filterProblem('<= 1,000')).toBeNull();
    expect(filterProblem('hash')).toBeNull();
    const rows = [{ v: 1 }, { v: 200 }];
    expect(filterRows(rows, { v: '>1.2.3' })).toHaveLength(2);
    expect(filterRows(rows, { v: '>100' }).map((r) => r.v)).toEqual([200]);
  });
});

describe('barPercent', () => {
  it('draws a share from the share itself, not from the column maximum', () => {
    expect(barPercent(true, 0.3, 0.3)).toBe(30);
    expect(barPercent(true, 1.2, 0)).toBe(100);
    expect(barPercent(true, null, 1)).toBe(0);
  });
  it('draws another value over the column maximum', () => {
    expect(barPercent(false, 50, 200)).toBe(25);
    expect(barPercent(false, 5, 0)).toBe(0);
  });
});
