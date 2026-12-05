// The main page's side of the selection channel (spec 9.8), apart from
// lib/channel.ts so that the text window does not load the page's stores.

import { get } from 'svelte/store';
import { CHANNEL, readMessage, type SelectionMessage } from './channel';
import { currentPlanId, currentStatementIndex, openPlan, openStatement, plans, planVersion } from './stores';

/** The main page's side: posts every selection, opens what the window asks for. Returns the stop function. */
export function shareSelection(): () => void {
  if (typeof BroadcastChannel === 'undefined') return () => {};
  const ch = new BroadcastChannel(CHANNEL);
  // initial: the answer to a window that just opened, which keeps its own
  // plan; a later selection of another plan takes the window along.
  const post = (initial = false) => {
    const m: SelectionMessage = {
      type: 'selection',
      plan: get(currentPlanId),
      statement: get(currentStatementIndex),
      version: get(planVersion),
      initial,
    };
    ch.postMessage(m);
  };
  const stops = [
    currentPlanId.subscribe(() => post()),
    currentStatementIndex.subscribe(() => post()),
    planVersion.subscribe(() => post()),
  ];
  ch.onmessage = async (e: MessageEvent) => {
    const m = readMessage(e.data);
    if (m?.type === 'hello') post(true);
    if (m?.type !== 'open') return;
    if (get(currentPlanId) !== m.plan) {
      const item = get(plans).find((p) => p.id === m.plan);
      if (!item) return;
      await openPlan(item);
    }
    if (get(currentPlanId) === m.plan) await openStatement(m.statement);
  };
  return () => {
    stops.forEach((s) => s());
    ch.close();
  };
}
