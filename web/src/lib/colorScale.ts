// The color scale of the diagram (spec 9.4): from pale yellow to red, as
// Plan Explorer, and a neutral color for a value that is not available. A
// missing value is never drawn as a cold one.

export const NEUTRAL = '#d5d8dd';
export const PALE = '#fff5c0';
export const MID = '#fc9a4f';
export const HOT = '#d7301f';

function rgb(hex: string): [number, number, number] {
  const v = parseInt(hex.slice(1), 16);
  return [(v >> 16) & 255, (v >> 8) & 255, v & 255];
}

function hex(c: number[]): string {
  return '#' + c.map((x) => Math.round(x).toString(16).padStart(2, '0')).join('');
}

function mix(a: string, b: string, t: number): string {
  const p = rgb(a);
  const q = rgb(b);
  return hex(p.map((x, i) => x + (q[i] - x) * t));
}

/** Where value falls between 0 and max, from 0 to 1; null when absent. */
export function ratio(value: number | null | undefined, max: number): number | null {
  if (value === null || value === undefined || !Number.isFinite(value) || !Number.isFinite(max)) return null;
  if (!(max > 0)) return 0;
  return Math.min(1, Math.max(0, value / max));
}

/** The color of value on a scale from 0 (pale yellow) to max (red). */
export function colorScale(value: number | null, max: number): string {
  const t = ratio(value, max);
  if (t === null) return NEUTRAL;
  if (t <= 0) return PALE;
  if (t >= 1) return HOT;
  return t < 0.5 ? mix(PALE, MID, t * 2) : mix(MID, HOT, (t - 0.5) * 2);
}
