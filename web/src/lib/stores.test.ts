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
