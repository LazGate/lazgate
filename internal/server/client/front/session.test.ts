// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest';
import { webcrypto } from 'node:crypto';
import { createClientSession } from './session';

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
