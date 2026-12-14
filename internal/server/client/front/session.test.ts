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
  expect(fetch).toHaveBeenCalledWith('/api/v1/logout', expect.objectContaining({ headers: expect.objectContaining({ 'X-CSRF-Token': 'fresh-csrf' }), credentials: 'same-origin' }));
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

it('discards a summary that arrives after logout', async () => {
  setup();
  let deliver!: (value: Response) => void;
  const late = new Promise<Response>(resolve => { deliver = resolve });
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/session/configs')) return late;
    return Response.json(url.endsWith('/configs') ? { challenge, pow_difficulty: 18 } : {});
  }));
  session = createClientSession('portal');
  session.strong.value = true;
  const summary = session.loadSummary();
  await session.logout();
  deliver(Response.json({ user: { id: 'previous-user' } }));
  await expect(summary).rejects.toMatchObject({ name: 'AbortError' });
  expect(session.summary.value).toBeUndefined();
  expect(session.strong.value).toBe(false);
});

it.each([['setup', '/session/configs'], ['recover', '/session/preferences']] as const)('delivers the %s code before %s and retries only the read', async (mode, failedPath) => {
  const mutation = mode === 'setup' ? '/password/setup' : '/recover';
  setup();
  vi.useFakeTimers();
  try {
    let fail!: (response: Response) => void;
    const pending = new Promise<Response>(resolve => { fail = resolve });
    let reads = 0;
    const fetch = vi.fn(async (url: string) => {
      if (url.endsWith(mutation)) return Response.json({ recovery_code: 'new-code', csrf_token: 'csrf' });
      if (url.endsWith(failedPath) && ++reads === 1) return pending;
      return Response.json(url.endsWith('/session/configs') ? { user: { id: 'user' } } : {});
    });
    vi.stubGlobal('fetch', fetch);
    session = createClientSession('portal');
    expect(await session.authorize(mode, 'pass', 'old-code')).toBe('new-code');
    await vi.advanceTimersByTimeAsync(0);
    expect(reads).toBe(1);
    fail(new Response('{}', { status: 503 }));
    await vi.advanceTimersByTimeAsync(3001);
    expect(reads).toBe(2);
    expect(fetch.mock.calls.filter(([url]) => url.endsWith(mutation))).toHaveLength(1);
    expect(session.summary.value?.user.id).toBe('user');
  } finally { session?.stop(); vi.useRealTimers() }
});

it('delivers the rotation result after a background 401 clears the session', async () => {
  setup();
  let deliver!: (response: Response) => void;
  let rotationSignal!: AbortSignal;
  const fetch = vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith('/session/recovery-code')) {
      rotationSignal = options.signal!;
      return new Promise<Response>(resolve => { deliver = resolve });
    }
    if (url.endsWith('/session/configs')) return new Response('{}', { status: 401 });
    return Response.json({ challenge, pow_difficulty: 18 });
  });
  vi.stubGlobal('fetch', fetch);
  session = createClientSession('portal');
  session.strong.value = true;
  const rotation = session.rotateRecovery();
  await expect(session.loadSummary()).rejects.toMatchObject({ status: 401 });
  expect(rotationSignal.aborted).toBe(false);
  deliver(Response.json({ recovery_code: 'rotated-code' }));
  expect(await rotation).toBe('rotated-code');
  expect(session.strong.value).toBe(false);
  expect(session.summary.value).toBeUndefined();
  expect(fetch.mock.calls.map(([url]) => url)).toEqual([
    '/api/v1/session/recovery-code', '/api/v1/session/configs', '/api/v1/configs',
  ]);
});

it('discards a late recovery code when the cabinet is closed', async () => {
  setup();
  let deliver!: (response: Response) => void;
  vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(resolve => { deliver = resolve })));
  session = createClientSession('portal');
  const rotation = session.rotateRecovery();
  session.stop();
  deliver(Response.json({ recovery_code: 'rotated-code' }));
  await expect(rotation).rejects.toMatchObject({ name: 'AbortError' });
});

it('opens the client root without sending an empty personal token', async () => {
  setup();
  const fetch = vi.fn(async () => new Response('{}', { status: 401 }));
  vi.stubGlobal('fetch', fetch);
  session = createClientSession('');
  await session.start();
  expect(fetch).toHaveBeenCalledTimes(1);
  expect(fetch).toHaveBeenCalledWith('/api/v1/session/configs', expect.anything());
  expect(session.challenge.value).toBeUndefined();
});
