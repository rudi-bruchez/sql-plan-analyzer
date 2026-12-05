// Grid helpers shared by every tab grid (spec 9.7): sorting, per-column
// filters, tab-separated copy. They order and pick rows; they compute no
// value of their own.

export type Dir = 'asc' | 'desc';

/** How a grid cell is written; the numeric formats are right-aligned with a bar. */
export type Format = 'text' | 'id' | 'ms' | 'count' | 'bytes' | 'share' | 'factor' | 'cost' | 'number' | 'flag';

/**
 * What the grid needs of a row: a key, and the node it selects (null for
 * none). The other fields are Top Operations' and Plan Tree's.
 */
export interface GridRow {
  key: string;
  nodeId: number | null;
  /** Top Operations: only operator and segment rows follow the selected node. */
  kind?: string;
  folded?: number[];
  depth?: number;
  hasChildren?: boolean;
}

export interface GridColumn<R> {
  key: keyof R & string;
  label: string;
  format: Format;
  /** An estimate (the header says so) rather than a measurement. */
  estimate?: boolean;
  title?: string;
  /** The cell is emphasized when it has a value (an index used, a lookup). */
  emphasis?: boolean;
}

type Cell = unknown;

function absent(v: Cell): boolean {
  return v === null || v === undefined || (typeof v === 'number' && Number.isNaN(v));
}

function compare(a: Cell, b: Cell): number {
  if (typeof a === 'number' && typeof b === 'number') return a - b;
  if (typeof a === 'boolean' && typeof b === 'boolean') return Number(a) - Number(b);
  return String(a).localeCompare(String(b), 'en', { numeric: true, sensitivity: 'base' });
}

/** A sorted copy; null values go last in both directions; ties keep their order. */
export function sortRows<T>(rows: T[], key: keyof T, dir: Dir): T[] {
  const sign = dir === 'asc' ? 1 : -1;
  return rows
    .map((r, i) => ({ r, i }))
    .sort((x, y) => {
      const a = x.r[key];
      const b = y.r[key];
      const na = absent(a);
      const nb = absent(b);
      if (na || nb) return na === nb ? x.i - y.i : na ? 1 : -1;
      return sign * compare(a, b) || x.i - y.i;
    })
    .map((x) => x.r);
}

// The number must hold a digit: ">," is not ">0".
const comparison = /^\s*(>=|<=|>|<|=)\s*(-?[\d.,]*\d[\d.,]*)\s*$/;
const startsWithComparison = /^\s*(>=|<=|>|<|=)/;

/**
 * Why a filter cannot be applied, or null: a filter that starts with a
 * comparison but has no number after it (">1.2.3", ">abc") is not applied,
 * and the grid shows this hint rather than an empty result.
 */
export function filterProblem(f: string): string | null {
  if (!startsWithComparison.test(f)) return null;
  const m = comparison.exec(f);
  if (m && Number.isFinite(Number(m[2].replace(/,/g, '')))) return null;
  return `"${f.trim()}" is not a comparison with a number (for example >100, <=5, =0); not applied`;
}

/** Whether a cell matches a filter: text contained, case-insensitively; ">100" and the like compare a number. */
function matchesFilter(v: Cell, f: string): boolean {
  const m = comparison.exec(f);
  if (m && (typeof v === 'number' || absent(v))) {
    if (absent(v)) return false;
    const x = v as number;
    const n = Number(m[2].replace(/,/g, ''));
    switch (m[1]) {
      case '>':
        return x > n;
      case '<':
        return x < n;
      case '>=':
        return x >= n;
      case '<=':
        return x <= n;
      default:
        return x === n;
    }
  }
  return !absent(v) && String(v).toLowerCase().includes(f.toLowerCase());
}

/** The rows that match every non-empty filter, by column key. */
export function filterRows<T>(rows: T[], filters: Record<string, string>): T[] {
  const active = Object.entries(filters).filter(([, f]) => f.trim() !== '' && filterProblem(f) === null);
  if (active.length === 0) return rows;
  return rows.filter((r) => active.every(([k, f]) => matchesFilter((r as Record<string, Cell>)[k], f.trim())));
}

/** One cell as text for a tab-separated copy: tabs and line breaks become spaces, null is empty. */
export function cellText(v: Cell): string {
  if (absent(v)) return '';
  return String(v).replace(/\r\n|[\t\r\n]/g, ' ');
}

/** The rows as tab-separated text, one line per row, the given columns in order. */
export function toTSV<T>(rows: T[], columns: (keyof T)[]): string {
  return rows.map((r) => columns.map((c) => cellText(r[c])).join('\t')).join('\n');
}

/**
 * The width of a numeric cell's bar, in percent. A share column draws the
 * share itself (0.3 is 30 %); another numeric column draws its value over
 * the largest of the column, given as max.
 */
export function barPercent(isShare: boolean, value: number | null, max: number): number {
  if (value === null || !Number.isFinite(value)) return 0;
  if (isShare) return Math.min(100, Math.max(0, value * 100));
  if (!(max > 0)) return 0;
  return Math.min(100, (Math.abs(value) / max) * 100);
}

/** Writes text to the clipboard; false when the browser refuses. */
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}
