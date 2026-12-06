// Formatting of the values the page shows. null means "not available" in
// the API (types.ts) and is written "n/a", never 0: a missing time, count or
// share is not a zero one.

export const NA = 'n/a';

const grouped0 = new Intl.NumberFormat('en-US', { maximumFractionDigits: 0 });
const grouped1 = new Intl.NumberFormat('en-US', { maximumFractionDigits: 1 });
const grouped3 = new Intl.NumberFormat('en-US', { maximumFractionDigits: 3 });

function absent(v: number | null | undefined): v is null | undefined {
  return v === null || v === undefined || Number.isNaN(v);
}

/** A number with thousands separators, up to three decimals below 10. */
export function num(v: number | null): string {
  if (absent(v)) return NA;
  const a = Math.abs(v);
  if (a >= 1000) return grouped0.format(v);
  if (a >= 10) return grouped1.format(v);
  return grouped3.format(v);
}

/** A duration in seconds, minutes and hours, whole seconds. */
function human(msValue: number): string {
  let s = Math.floor(msValue / 1000);
  const h = Math.floor(s / 3600);
  s -= h * 3600;
  const m = Math.floor(s / 60);
  s -= m * 60;
  if (h > 0) return `${h} h ${m} min ${s} s`;
  if (m > 0) return `${m} min ${s} s`;
  // Tenths are truncated like the whole seconds above, so 59,999 ms reads
  // 59.9 s and never 60.0 s.
  return `${(Math.floor(msValue / 100) / 10).toFixed(1)} s`;
}

/** Milliseconds, with a readable duration from one second up. */
export function ms(v: number | null): string {
  if (absent(v)) return NA;
  const base = `${num(v)} ms`;
  return Math.abs(v) >= 1000 ? `${base} (${human(Math.abs(v))})` : base;
}

/** An operator's estimated rows per execution; null when its EstimateRows could not be read. */
export function estRowsOf(n: { estRows: number; estRowsUnknown?: boolean }): number | null {
  return n.estRowsUnknown ? null : n.estRows;
}

/** An operator's estimated rows over all executions; null as for estRowsOf. */
export function estTotalRowsOf(n: { estTotalRows: number; estRowsUnknown?: boolean }): number | null {
  return n.estRowsUnknown ? null : n.estTotalRows;
}

/** A thread's actual rows; null when its ActualRows could not be read. */
export function threadRows(t: { rows: number; rowsUnknown?: boolean }): number | null {
  return t.rowsUnknown ? null : t.rows;
}

/** A count of rows, executions, reads: grouped, no unit. */
export function count(v: number | null): string {
  if (absent(v)) return NA;
  return num(v);
}

const units = ['bytes', 'KB', 'MB', 'GB', 'TB'];

/** A size in bytes, in the largest unit of 1,024 that keeps it at 1 or more. */
export function bytes(v: number | null): string {
  if (absent(v)) return NA;
  let x = v;
  let u = 0;
  // Divide while the value, rounded as it will be written, reaches 1,024:
  // 1,048,575 bytes is 1,023.999 KB, written 1,024 KB, so it becomes 1 MB.
  const shown = (n: number, unit: number) => Math.round(Math.abs(n) * (unit === 0 ? 1 : 10)) / (unit === 0 ? 1 : 10);
  while (shown(x, u) >= 1024 && u < units.length - 1) {
    x /= 1024;
    u++;
  }
  return `${u === 0 ? grouped0.format(x) : grouped1.format(x)} ${units[u]}`;
}

/** The plan type in words (spec 8.1.6). */
export function planTypeWords(t: string): string {
  switch (t) {
    case 'estimated':
      return 'estimated';
    case 'actual':
      return 'actual, with operator times';
    case 'actualNoTimes':
      return 'actual, without operator times';
    case 'mixed':
      return 'mixed plan types';
    default:
      return '';
  }
}

/** A share given as a fraction (0.25 is 25 %). */
export function share(v: number | null): string {
  if (absent(v)) return NA;
  const p = v * 100;
  if (p > 0 && p < 0.1) return '< 0.1 %';
  return `${grouped1.format(p)} %`;
}
