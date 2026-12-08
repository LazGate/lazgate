// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest';
import { webcrypto } from 'node:crypto';
import { createClientSession } from './session';
import type { ClientSummary } from './model';

let session: ReturnType<typeof createClientSession> | undefined;
afterEach(() => { session?.stop(); session = undefined; localStorage.clear(); vi.unstubAllGlobals() });
const challenge = { start: 0, length: 8, expires_at: Math.floor(Date.now() / 1000) + 600, signature: 'signature' };
async function marker(token: string, user: string) {
  const hash = await webcrypto.subtle.digest('SHA-256', new TextEncoder().encode(token));
  localStorage.setItem(`laz_client_user:${Buffer.from(hash).toString('hex')}`, user);
}
function setup() {
  vi.stubGlobal('crypto', webcrypto);
  vi.stubGlobal('EventSource', class { close() {} addEventListener() {} });
}
it.each([
  ['/representation', false, 401, 'invalid lite cookie'],
  ['/representation/qr', false, 403, 'csrf token required'],
  ['/session/representation', true, 403, 'strong session and csrf required'],
  ['/session/representation/qr', true, 401, 'strong session required'],
])('returns to authorization after %s rejects the session', async (path, strong, status, detail) => {
  setup();
  const fetch = vi.fn(async (url: string) => url.endsWith('/configs')
    ? new Response(JSON.stringify({ challenge, pow_difficulty: 18 }))
    : new Response(JSON.stringify({ error: detail }), { status }));
  vi.stubGlobal('fetch', fetch);
  session = createClientSession('portal');
  session.summary.value = { user: { id: 'user' } } as ClientSummary;
  session.strong.value = strong;
  await expect(session.response(path, { method: 'POST' })).rejects.toMatchObject({ status });
  expect(session.summary.value).toBeUndefined();
  expect(session.strong.value).toBe(false);
  expect(session.challenge.value).toEqual(challenge);
  expect(fetch.mock.calls.filter(([url]) => url.endsWith('/configs'))).toHaveLength(1);
});
it.each([403, 500])('does not sign out on an ordinary %s error', async status => {
  setup();
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: 'forbidden' }), { status })));
  session = createClientSession('portal');
  session.summary.value = { user: { id: 'user' } } as ClientSummary;
  session.strong.value = true;
  await expect(session.response('/session/connections')).rejects.toMatchObject({ status });
  expect(session.summary.value?.user.id).toBe('user');
  expect(session.strong.value).toBe(true);
});
it('fetches one challenge for simultaneous expired requests', async () => {
  setup();
  const fetch = vi.fn(async (url: string) => url.endsWith('/configs')
    ? new Response(JSON.stringify({ challenge, pow_difficulty: 18 }))
    : new Response('{}', { status: 401 }));
  vi.stubGlobal('fetch', fetch);
  session = createClientSession('portal');
  session.summary.value = { user: { id: 'user' } } as ClientSummary;
  await Promise.allSettled([session.response('/representation'), session.response('/representation/qr')]);
  expect(fetch.mock.calls.filter(([url]) => url.endsWith('/configs'))).toHaveLength(1);
});
it('restores a cookie session and gets fresh CSRF without storing credentials', async () => {
  setup(); await marker('portal', 'user');
  const fetch = vi.fn().mockImplementation(async (url: string) => new Response(JSON.stringify(url.endsWith('/session/configs') ? { user: { id: 'user' }, connections: [], csrf_token: 'fresh-csrf' } : url.endsWith('/configs') ? { challenge, pow_difficulty: 18 } : {})));
  vi.stubGlobal('fetch', fetch); session = createClientSession('portal');
  await session.start(); expect(session.strong.value).toBe(true);
  await session.logout(); expect(session.strong.value).toBe(false); expect(session.summary.value).toBeUndefined();
  expect(fetch).toHaveBeenCalledWith('/client/v1/logout', expect.objectContaining({ headers: expect.objectContaining({ 'X-CSRF-Token': 'fresh-csrf' }), credentials: 'same-origin' }));
  expect(localStorage.length).toBe(0);
});
it('does not expose another user when a different cookie is active', async () => {
  setup(); await marker('portal', 'expected-user');
  vi.stubGlobal('fetch', vi.fn().mockImplementation(async (url: string) => new Response(JSON.stringify(url.endsWith('/session/configs') ? { user: { id: 'other-user' }, csrf_token: 'other-csrf' } : { challenge, pow_difficulty: 18 }))));
  session = createClientSession('portal'); await session.start();
  expect(session.summary.value).toBeUndefined(); expect(session.strong.value).toBe(false); expect(session.challenge.value?.start).toBe(0);
  expect(localStorage.length).toBe(0);
});
it('does not fetch a new challenge when an expired answer is submitted', async () => {
  setup();
  const fetch = vi.fn(async () => new Response(JSON.stringify({ challenge: { ...challenge, expires_at: 1 }, pow_difficulty: 18 })));
  vi.stubGlobal('fetch', fetch); session = createClientSession('portal');
  await session.start();
  await expect(session.unlock('abcd')).rejects.toThrow('This challenge has expired');
  expect(fetch).toHaveBeenCalledTimes(1);
  await session.resetChallenge();
  expect(fetch).toHaveBeenCalledTimes(2);
});
it('returns to authorization after a 401 with a null response body', async () => {
  setup();
  vi.stubGlobal('fetch', vi.fn(async (url: string) => url.endsWith('/configs')
    ? new Response(JSON.stringify({ challenge, pow_difficulty: 18 }))
    : new Response('null', { status: 401 })));
  session = createClientSession('portal');
  session.strong.value = true;

  await expect(session.response('/session/connections')).rejects.toMatchObject({ status: 401 });
  expect(session.strong.value).toBe(false);
  expect(session.challenge.value).toEqual(challenge);
});

it.each(['request', 'session'])('cancels a request when its %s is stopped', async origin => {
  setup();
  const controller = new AbortController();
  const fetch = vi.fn(async (_url: string, { signal }: RequestInit) => new Promise<Response>((_, reject) => {
    signal?.addEventListener('abort', () => reject(signal.reason), { once: true });
  }));
  vi.stubGlobal('fetch', fetch);
  const current = session = createClientSession('portal');
  const pending = current.response('/representation/qr', { signal: controller.signal });

  if (origin === 'request') controller.abort();
  else current.stop();

  await expect(pending).rejects.toMatchObject({ name: 'AbortError' });
});
