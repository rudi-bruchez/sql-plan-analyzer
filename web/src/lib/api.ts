// Access to the JSON API (spec 11.3). The token comes from the t parameter
// of the address the browser was sent to; it is kept in memory only and
// removed from the address bar, so it reaches neither the history nor a
// copied link. No cookie, ever.

const HEADER = 'X-Spa-Token';

let cached: string | null = null;

/** The token, read once from the t parameter, then kept in memory. */
export function token(): string {
  if (cached !== null) return cached;
  const url = new URL(location.href);
  cached = url.searchParams.get('t') ?? '';
  if (url.searchParams.has('t')) {
    url.searchParams.delete('t');
    history.replaceState(null, '', url.pathname + url.search + url.hash);
  }
  return cached;
}

function withToken(init?: RequestInit): RequestInit {
  const headers = new Headers(init?.headers);
  headers.set(HEADER, token());
  return { ...init, headers };
}

async function check(res: Response): Promise<Response> {
  if (!res.ok) {
    const body = (await res.text()).trim();
    throw new Error(body || `${res.status} ${res.statusText}`);
  }
  return res;
}

/** Calls the API and returns the JSON body (undefined for a 204). */
export async function api<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await check(await fetch(path, withToken(init)));
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

/** Calls the API and returns the body as text. */
export async function apiText(path: string): Promise<string> {
  const res = await check(await fetch(path, withToken()));
  return await res.text();
}

/**
 * Opens the query text window of a plan (spec 9.8) in a new browser tab.
 * The token travels in the URL, as for the events stream: the window's own
 * token() reads it and removes it from its address bar.
 */
export function openTextWindow(id: string): void {
  window.open('/text?t=' + token() + '&plan=' + id, '_blank', 'noopener');
}

/** Fetches path with the token and offers the body as a file download. */
export async function download(path: string, filename: string): Promise<void> {
  const res = await check(await fetch(path, withToken()));
  const blob = await res.blob();
  const href = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = href;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  URL.revokeObjectURL(href);
}

/** Calls onChange after every change of the plan list; returns the stop function. */
export function events(onChange: () => void): () => void {
  const es = new EventSource(`/api/v1/events?t=${encodeURIComponent(token())}`);
  es.addEventListener('plans', () => onChange());
  return () => es.close();
}
