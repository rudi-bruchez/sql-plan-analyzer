// The selection shared between the main page and the query text window
// (spec 9.8), over a BroadcastChannel: the page says which statement is
// selected, the window asks for it when it opens and asks the page to open
// a statement clicked in the text. A selection carries the main page's
// planVersion, which counts its reloads of changed plans: the window loads
// the text again when it changes.

export const CHANNEL = 'spa-selection';

export type SelectionMessage =
  | { type: 'selection'; plan: string | null; statement: number | null; version: number; initial?: boolean }
  | { type: 'open'; plan: string; statement: number }
  | { type: 'hello' };

/** Reads a message from the channel, or null when it is not one of ours. */
export function readMessage(data: unknown): SelectionMessage | null {
  if (typeof data !== 'object' || data === null) return null;
  const m = data as Record<string, unknown>;
  const planOk = (v: unknown) => typeof v === 'string';
  const indexOk = (v: unknown) => typeof v === 'number' && Number.isInteger(v) && v >= 0;
  switch (m.type) {
    case 'hello':
      return { type: 'hello' };
    case 'open':
      return planOk(m.plan) && indexOk(m.statement)
        ? { type: 'open', plan: m.plan as string, statement: m.statement as number }
        : null;
    case 'selection':
      return (m.plan === null || planOk(m.plan)) && (m.statement === null || indexOk(m.statement)) && indexOk(m.version)
        ? {
            type: 'selection',
            plan: m.plan as string | null,
            statement: m.statement as number | null,
            version: m.version as number,
            initial: m.initial === true,
          }
        : null;
    default:
      return null;
  }
}


/** What the text window shows: a plan, and the planVersion its text was loaded under (null before the first selection message). */
export interface Shown {
  plan: string | null;
  version: number | null;
}

/**
 * What the text window does with a message: ignore it, move the selection,
 * or load the text (another plan, or the same plan reloaded by the main
 * page). The answer to the window's hello names the main page's plan, which
 * the window does not follow: it keeps the plan it was opened for.
 */
export function windowAction(shown: Shown, m: SelectionMessage): 'ignore' | 'select' | 'load' {
  if (m.type !== 'selection' || m.plan === null) return 'ignore';
  if (m.plan !== shown.plan) return m.initial ? 'ignore' : 'load';
  if (shown.version !== null && m.version !== shown.version) return 'load';
  return 'select';
}
