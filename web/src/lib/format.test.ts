import { describe, expect, it } from 'vitest';
import { bytes, ms, share } from './format';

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

  it('writes n/a for a share that is not available, never 0 %', () => {
    expect(share(null)).toBe('n/a');
  });
});
