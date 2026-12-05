import { describe, expect, it } from 'vitest';
import { colorScale, HOT, MID, NEUTRAL, PALE } from './colorScale';

describe('colorScale', () => {
  it('gives the neutral color to a missing value', () => {
    expect(colorScale(null, 100)).toBe(NEUTRAL);
  });
  it('gives pale yellow to 0', () => {
    expect(colorScale(0, 100)).toBe(PALE);
  });
  it('gives red to the maximum', () => {
    expect(colorScale(100, 100)).toBe(HOT);
  });
  it('gives the middle stop to half the maximum', () => {
    expect(colorScale(50, 100)).toBe(MID);
  });
  it('gives the neutral color to a value or maximum that is not finite', () => {
    expect(colorScale(Infinity, Infinity)).toBe(NEUTRAL);
    expect(colorScale(Infinity, 100)).toBe(NEUTRAL);
    expect(colorScale(5, Infinity)).toBe(NEUTRAL);
  });
});
