// The page's shared state. The server holds the plans and computes
// everything; these stores only say what is loaded and selected, and hold the
// interface settings, which the server saves (spec 9.2).

import { get, writable } from 'svelte/store';
import { api } from './api';
import type { PlanItem, PlanSummary, StatementResponse } from './types';

/** The plan list, as GET /api/v1/plans answers it. */
export const plans = writable<PlanItem[]>([]);
/** The plan whose statements are shown, or null. */
export const currentPlanId = writable<string | null>(null);
/**
 * Counts the reloads of changed plan files: with the plan id, it tells the
 * Text and XML tabs when the text they hold is stale, so that reopening the
 * same plan does not fetch it again (nor reset the XML folds).
 */
export const planVersion = writable<number>(0);
/** The statements of the current plan (GET /api/v1/plans/{id}). */
export const summary = writable<PlanSummary | null>(null);
/** The selected statement's index, or null. */
export const currentStatementIndex = writable<number | null>(null);
/**
 * The root of the statements tree is selected (spec 9.6): the Overview
 * covers the whole batch. Opening a statement clears it.
 */
export const batchSelected = writable<boolean>(false);
/** The selected statement, loaded in full. */
export const statement = writable<StatementResponse | null>(null);
/** The selected operator, or null. */
export const selectedNodeId = writable<number | null>(null);
/**
 * A segment selected in Top Operations (spec 9.7): its root's id, and the
 * diagram highlights the whole subtree. Selecting another node clears it.
 */
export const selectedSubtreeId = writable<number | null>(null);
selectedNodeId.subscribe((id) => {
  if (get(selectedSubtreeId) !== null && get(selectedSubtreeId) !== id) selectedSubtreeId.set(null);
});
/** Operators pinned for comparison in the properties panel. */
export const pinnedNodeIds = writable<number[]>([]);
/** The active tab of the tab area (spec 9.1); other panels open a tab by setting it. */
export const activeTab = writable<string>('Overview');
/** The expression an Expr link asked the Expressions tab to show, or null. */
export const selectedExpression = writable<string | null>(null);

export type Arrangement = 'stacked' | 'side';

/** The interface settings: an open object, the server stores it as is. */
export interface Settings {
  arrangement?: Arrangement;
  /** Diagram orientation (spec 9.4): root on the left, or top-down. */
  orientation?: 'rtl' | 'ttb';
  /** Panel sizes in pixels, by panel name. */
  sizes?: Record<string, number>;
  /** Collapsed panels, by panel name. */
  collapsed?: Record<string, boolean>;
  /** Visible columns of each grid, by grid name. */
  columns?: Record<string, string[]>;
  metric?: string;
  [key: string]: unknown;
}

export const settings = writable<Settings>({});

/** The diagram metric (spec 9.4), kept in the settings. */
export const metric = writable<string>('');

/** The last error to show, with the server's own message. */
export const errorMessage = writable<string>('');

export const SAVE_DELAY_MS = 500;

// No PUT before a GET has succeeded: PUT replaces the whole file, so saving
// after a failed GET would write {} plus one key over the user's settings.
// A change made before the GET answers is kept in pending and merged into
// what the GET returns, then saved.
let loaded = false;
let pending: Settings = {};
let timer: ReturnType<typeof setTimeout> | undefined;

function save(s: Settings): void {
  clearTimeout(timer);
  timer = setTimeout(() => {
    api('/api/v1/settings', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(s),
    }).catch((e) => errorMessage.set(message(e)));
  }, SAVE_DELAY_MS);
}

/** Loads the settings, then saves them 500 ms after the last change. */
export async function loadSettings(): Promise<void> {
  let s: Settings;
  try {
    s = (await api<Settings>('/api/v1/settings')) ?? {};
  } catch (e) {
    errorMessage.set(message(e));
    return;
  }
  const changed = Object.keys(pending).length > 0;
  const merged = { ...s, ...pending };
  pending = {};
  loaded = true;
  settings.set(merged);
  if (!changed) clearTimeout(timer);
  if (typeof merged.metric === 'string') metric.set(merged.metric);
}

settings.subscribe((s) => {
  if (loaded) save(s);
});

let metricSeen = false;
metric.subscribe((m) => {
  // The first call is the store's initial value, not a change.
  if (!metricSeen) {
    metricSeen = true;
    return;
  }
  if (get(settings).metric !== m) setSetting('metric', m);
});

/** Changes one setting. */
export function setSetting<K extends keyof Settings>(key: K, value: Settings[K]): void {
  if (!loaded) pending = { ...pending, [key]: value };
  settings.update((s) => ({ ...s, [key]: value }));
}

export function message(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

/** Fetches the plan list again; drops the current plan if it is gone. */
export async function refreshPlans(): Promise<void> {
  try {
    const list = await api<PlanItem[]>('/api/v1/plans');
    plans.set(list);
    const id = get(currentPlanId);
    if (id !== null && !list.some((p) => p.id === id)) clearPlan();
  } catch (e) {
    errorMessage.set(message(e));
  }
}

function clearPlan(): void {
  batchSelected.set(false);
  currentPlanId.set(null);
  summary.set(null);
  clearStatement();
}

function clearStatement(): void {
  currentStatementIndex.set(null);
  statement.set(null);
  selectedNodeId.set(null);
  pinnedNodeIds.set([]);
}

let planRequest = 0;

/**
 * Opens a plan: reloads it first when its file changed (spec 9.2) or when
 * it is listed not loaded (the server checks the cap again). A missing file
 * is not reloaded: the server refuses and keeps the plan it holds, which is
 * then shown with the server's message. Only the last click counts: an
 * earlier request that answers late is dropped.
 */
export async function openPlan(item: PlanItem): Promise<void> {
  const req = ++planRequest;
  errorMessage.set('');
  let note = '';
  try {
    if (item.changed || item.notLoaded) {
      try {
        await api<PlanItem>(`/api/v1/plans/${encodeURIComponent(item.id)}/reload`, { method: 'POST' });
        planVersion.update((v) => v + 1);
      } catch (e) {
        if (!item.missing || item.notLoaded) throw e;
        note = message(e);
      }
      if (req !== planRequest) return;
      await refreshPlans();
    }
    const s = await api<PlanSummary>(`/api/v1/plans/${encodeURIComponent(item.id)}`);
    if (req !== planRequest) return;
    currentPlanId.set(item.id);
    summary.set(s);
    clearStatement();
    if (note) errorMessage.set(note);
    const first = s.statements.find((st) => st.operationCount > 0) ?? s.statements[0];
    if (first) await openStatement(first.index);
  } catch (e) {
    if (req !== planRequest) return;
    clearPlan();
    errorMessage.set(message(e));
  }
}

let statementRequest = 0;

/**
 * Loads statement n of the current plan in every panel (spec 9.3). keep
 * keeps the selection, when the same statement is laid out again.
 */
export async function openStatement(n: number, keep = false): Promise<void> {
  const id = get(currentPlanId);
  if (id === null) return;
  const req = ++statementRequest;
  batchSelected.set(false);
  currentStatementIndex.set(n);
  if (!keep) {
    selectedNodeId.set(null);
    pinnedNodeIds.set([]);
  }
  try {
    const orient = get(settings).orientation === 'ttb' ? 'ttb' : 'rtl';
    const r = await api<StatementResponse>(
      `/api/v1/plans/${encodeURIComponent(id)}/statements/${n}?orient=${orient}`,
    );
    if (req === statementRequest) statement.set(r);
  } catch (e) {
    if (req === statementRequest) {
      statement.set(null);
      errorMessage.set(message(e));
    }
  }
}

/** Turns the diagram (spec 9.4): saves the orientation, lays the statement out again. */
export async function setOrientation(o: 'rtl' | 'ttb'): Promise<void> {
  setSetting('orientation', o);
  const n = get(currentStatementIndex);
  if (n !== null) await openStatement(n, true);
}

/** Removes a plan from the server's memory, not from the disk. */
export async function removePlan(id: string): Promise<void> {
  try {
    await api(`/api/v1/plans/${encodeURIComponent(id)}`, { method: 'DELETE' });
    if (get(currentPlanId) === id) clearPlan();
    await refreshPlans();
  } catch (e) {
    errorMessage.set(message(e));
  }
}

/** The base name of a file, without its last extension, lower case. */
export function baseName(name: string): string {
  const i = name.lastIndexOf('.');
  return (i > 0 ? name.slice(0, i) : name).toLowerCase();
}

/**
 * Builds the upload form (spec 11.3): one part "file" per plan, and a .sql
 * file only when a plan of the same base name is in the same drop, as its
 * companion. Returns the form and the .sql files left out.
 */
export function uploadForm(files: File[]): { form: FormData; plans: number; skipped: string[] } {
  const isSql = (f: File) => f.name.toLowerCase().endsWith('.sql');
  const planBases = new Set(files.filter((f) => !isSql(f)).map((f) => baseName(f.name)));
  const form = new FormData();
  const skipped: string[] = [];
  let count = 0;
  for (const f of files) {
    if (isSql(f) && !planBases.has(baseName(f.name))) {
      skipped.push(f.name);
      continue;
    }
    if (!isSql(f)) count++;
    form.append('file', f, f.name);
  }
  return { form, plans: count, skipped };
}

/**
 * Uploads dropped or opened files. The server answers 413 past the cap
 * (its message names the plans to close), 409 or 400 otherwise: its message
 * is shown as is.
 */
export async function uploadFiles(files: File[]): Promise<void> {
  errorMessage.set('');
  const { form, plans: n, skipped } = uploadForm(files);
  const notes = skipped.length ? `${skipped.join(', ')}: no plan of the same name, not sent.` : '';
  if (n === 0) {
    errorMessage.set(notes || 'No plan file to open.');
    return;
  }
  try {
    const added = await api<PlanItem[]>('/api/v1/plans', { method: 'POST', body: form });
    await refreshPlans();
    const first = added?.[0];
    if (first && !first.err && !first.notLoaded) await openPlan(first);
    if (notes) errorMessage.set(notes);
  } catch (e) {
    errorMessage.set([message(e), notes].filter(Boolean).join(' '));
  }
}
