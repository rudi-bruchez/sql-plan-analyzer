// Grid helpers shared by every tab grid (spec 9.7): sorting, per-column
// filters, tab-separated copy. They order and pick rows; they compute no
// value of their own.

export type Dir = 'asc' | 'desc';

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

const comparison = /^\s*(>=|<=|>|<|=)\s*(-?[\d.,]+)\s*$/;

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
  const active = Object.entries(filters).filter(([, f]) => f.trim() !== '');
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
