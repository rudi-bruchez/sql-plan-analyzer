import { afterEach, beforeEach, expect, it, vi } from 'vitest';

interface Call {
  method: string;
  body?: string;
}

// Replaces fetch: GET answers with get(), anything else with 204.
function mockFetch(get: () => Promise<Response>): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (_url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET';
      calls.push({ method, body: init?.body as string | undefined });
      return method === 'GET' ? get() : new Response(null, { status: 204 });
    }),
  );
  return calls;
}

beforeEach(() => {
  vi.resetModules();
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('saves nothing after a failed settings GET', async () => {
  const calls = mockFetch(async () => new Response('boom', { status: 500 }));
  const s = await import('./stores');
  await s.loadSettings();
  s.setSetting('arrangement', 'side');
  await vi.advanceTimersByTimeAsync(1000);
  expect(calls.filter((c) => c.method === 'PUT')).toHaveLength(0);
});

it('merges a change made before the settings GET answers, then saves once', async () => {
  let release: (r: Response) => void = () => {};
  const calls = mockFetch(() => new Promise<Response>((r) => (release = r)));
  const s = await import('./stores');
  const loading = s.loadSettings();
  s.setSetting('arrangement', 'side');
  release(new Response(JSON.stringify({ sizes: { planList: 300 } }), { status: 200 }));
  await loading;
  await vi.advanceTimersByTimeAsync(600);
  const puts = calls.filter((c) => c.method === 'PUT');
  expect(puts).toHaveLength(1);
  expect(JSON.parse(puts[0].body ?? '')).toEqual({ sizes: { planList: 300 }, arrangement: 'side' });
});


// Replaces fetch with routes: path (and method) to a response.
function routeFetch(routes: Record<string, () => Response>): Call[] {
  const calls: Call[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET';
      calls.push({ method, body: method + ' ' + url });
      const key = method + ' ' + url.replace(/\?.*$/, '');
      const r = routes[key];
      return r ? r() : new Response('not found', { status: 404 });
    }),
  );
  return calls;
}

const item = (over: Record<string, unknown>) =>
  ({
    id: '7', name: 'p.sqlplan', folder: '', path: '/d/p.sqlplan', size: 1, engine: 'sqlserver', err: '',
    changed: false, missing: false, notLoaded: false, planType: 'actual', statementCount: 1, elapsedMs: null,
    ...over,
  }) as import('./types').PlanItem;

const summaryJSON = () =>
  new Response(JSON.stringify({ id: '7', name: 'p.sqlplan', engine: 'sqlserver', textSource: 'plan', statements: [], elapsedMs: null, cpuMs: null, waits: [], waitTotalMs: null, waitRatio: null }), { status: 200 });

it('openPlan loads a plan listed not loaded before opening it', async () => {
  vi.useRealTimers();
  const calls = routeFetch({
    'POST /api/v1/plans/7/reload': () => new Response(JSON.stringify(item({})), { status: 200 }),
    'GET /api/v1/plans': () => new Response(JSON.stringify([item({})]), { status: 200 }),
    'GET /api/v1/plans/7': summaryJSON,
  });
  const s = await import('./stores');
  const { get } = await import('svelte/store');
  await s.openPlan(item({ notLoaded: true, planType: '' }));
  expect(calls.map((c) => c.body)).toContain('POST /api/v1/plans/7/reload');
  expect(get(s.currentPlanId)).toBe('7');
});

it('openPlan keeps showing the plan held when its file is missing', async () => {
  vi.useRealTimers();
  routeFetch({
    'POST /api/v1/plans/7/reload': () => new Response('p.sqlplan: the file is missing on disk; the plan held in memory is kept', { status: 409 }),
    'GET /api/v1/plans': () => new Response(JSON.stringify([item({ changed: true, missing: true })]), { status: 200 }),
    'GET /api/v1/plans/7': summaryJSON,
  });
  const s = await import('./stores');
  const { get } = await import('svelte/store');
  await s.openPlan(item({ changed: true, missing: true }));
  expect(get(s.currentPlanId)).toBe('7');
  expect(get(s.errorMessage)).toContain('missing');
});

it('the selection message carries the plan version, so the text window sees a reload', async () => {
  vi.useRealTimers();
  routeFetch({});
  const s = await import('./stores');
  const { shareSelection } = await import('./shareSelection');
  const { CHANNEL } = await import('./channel');
  const stop = shareSelection();
  const seen: unknown[] = [];
  const ch = new BroadcastChannel(CHANNEL);
  ch.onmessage = (e) => seen.push(e.data);
  s.planVersion.update((v) => v + 1);
  await new Promise((r) => setTimeout(r, 50));
  stop();
  ch.close();
  expect(seen).toContainEqual(expect.objectContaining({ type: 'selection', version: 1 }));
});
