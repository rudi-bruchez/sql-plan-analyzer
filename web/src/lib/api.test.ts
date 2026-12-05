import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

// token() keeps its value in the module, so every test loads a fresh copy.
async function load() {
  vi.resetModules();
  return await import('./api');
}

describe('api', () => {
  beforeEach(() => {
    sessionStorage.clear();
    history.replaceState(null, '', '/?t=abc');
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('token reads the t parameter and removes it from the address bar', async () => {
    const { token } = await load();
    expect(token()).toBe('abc');
    expect(location.search).toBe('');
    expect(token()).toBe('abc');
  });

  it('token survives a reload of the page, whose address no longer holds it', async () => {
    const first = await load();
    expect(first.token()).toBe('abc');
    expect(location.search).toBe('');
    // F5: a fresh module, an address without t.
    const again = await load();
    expect(again.token()).toBe('abc');
  });

  it('token prefers the t parameter to the one kept from before', async () => {
    (await load()).token();
    history.replaceState(null, '', '/?t=new');
    expect((await load()).token()).toBe('new');
    history.replaceState(null, '', '/');
    expect((await load()).token()).toBe('new');
  });

  it('api sends the token in X-Spa-Token', async () => {
    const fetchMock = vi.fn(async () => new Response('[]', { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
    const { api } = await load();
    const got = await api<unknown[]>('/api/v1/plans');
    expect(got).toEqual([]);
    const [path, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
    expect(path).toBe('/api/v1/plans');
    expect(new Headers(init.headers).get('X-Spa-Token')).toBe('abc');
  });

  it('api keeps the caller headers and throws the server message', async () => {
    const fetchMock = vi.fn(async () => new Response('no such plan', { status: 404 }));
    vi.stubGlobal('fetch', fetchMock);
    const { api } = await load();
    await expect(api('/api/v1/plans/x', { headers: { 'Content-Type': 'application/json' } })).rejects.toThrow('no such plan');
    const init = (fetchMock.mock.calls[0] as unknown as [string, RequestInit])[1];
    expect(new Headers(init.headers).get('Content-Type')).toBe('application/json');
  });
});
