import { describe, expect, it } from 'vitest';
import { bytes, count, estRowsOf, estTotalRowsOf, ms, share, threadRows } from './format';

describe('format', () => {
  it('writes milliseconds with grouping and a readable duration', () => {
    expect(ms(1234567)).toBe('1,234,567 ms (20 min 34 s)');
  });

  it('writes n/a for a time that is not available', () => {
    expect(ms(null)).toBe('n/a');
  });

  it('writes bytes in KB', () => {
    expect(bytes(2048)).toBe('2 KB');
  });

  it('carries to the next unit instead of rounding up to its limit', () => {
    expect(ms(59999)).toBe('59,999 ms (59.9 s)');
    expect(bytes(1048575)).toBe('1 MB');
  });

  it('writes n/a for a share that is not available, never 0 %', () => {
    expect(share(null)).toBe('n/a');
  });

  it('writes n/a for rows the plan gave unreadable, never 0', () => {
    expect(count(estRowsOf({ estRows: 0, estRowsUnknown: true }))).toBe('n/a');
    expect(count(estTotalRowsOf({ estTotalRows: 0, estRowsUnknown: true }))).toBe('n/a');
    expect(count(threadRows({ rows: 0, rowsUnknown: true }))).toBe('n/a');
    expect(count(estRowsOf({ estRows: 0 }))).toBe('0');
  });
});
