// The selection shared between the main page and the query text window
// (spec 9.8), over a BroadcastChannel: the page says which statement is
// selected, the window asks for it when it opens and asks the page to open
// a statement clicked in the text.

export const CHANNEL = 'spa-selection';

export type SelectionMessage =
  | { type: 'selection'; plan: string | null; statement: number | null; initial?: boolean }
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
      return (m.plan === null || planOk(m.plan)) && (m.statement === null || indexOk(m.statement))
        ? {
            type: 'selection',
            plan: m.plan as string | null,
            statement: m.statement as number | null,
            initial: m.initial === true,
          }
        : null;
    default:
      return null;
  }
}
