import { expect, it, vi } from 'vitest';
import { applyPreferences, browserPreferences, resolvedLanguage, resolvedTheme } from '@shared/preferences';
import { createClientSession } from './session';

it('loads authenticated preferences, saves both fields, and restores browser preferences on logout', async () => {
  const requests: { path: string; body?: unknown; csrf?: string }[] = [];
  let rejectSave = false;
  vi.stubGlobal('EventSource', class { close() {} addEventListener() {} });
  vi.stubGlobal('fetch', async (path: string, options: RequestInit) => {
    requests.push({ path, body: options.body ? JSON.parse(String(options.body)) : undefined, csrf: (options.headers as Record<string, string>)['X-CSRF-Token'] });
    if (rejectSave && options.method === 'PUT') return new Response('{}', { status: 500 });
    const data = path.endsWith('/session/configs') ? { user: { id: 'user' }, connections: [], csrf_token: 'csrf' }
      : path.endsWith('/session/preferences') ? { language: 'en', theme: 'dark' }
      : { challenge: { start: 0, length: 8, expires_at: 9999999999, signature: 's' } };
    return new Response(JSON.stringify(data));
  });
  const session = createClientSession('portal');
  try {
    expect(session.preferences.value).toEqual({ language: 'system', theme: 'system' });
    await session.loadSummary();
    expect(session.preferences.value).toEqual({ language: 'en', theme: 'dark' });
    expect(resolvedLanguage.value).toBe('en'); expect(resolvedTheme.value).toBe('dark');
    await session.saveLanguage('ru');
    expect(requests).toContainEqual({ path: '/client/v1/session/preferences', body: { language: 'ru', theme: 'dark' }, csrf: 'csrf' });
    await session.savePreferences({ language: 'system', theme: 'light' });
    expect(session.preferences.value).toEqual({ language: 'system', theme: 'light' });
    rejectSave = true;
    await expect(session.savePreferences({ language: 'en', theme: 'dark' })).rejects.toThrow();
    expect(session.preferences.value).toEqual({ language: 'system', theme: 'light' });
    expect(resolvedTheme.value).toBe('light');
    await session.logout();
    expect(session.strong.value).toBe(false);
    expect(session.preferences.value).toEqual(browserPreferences.value);
  } finally { session.stop(); vi.unstubAllGlobals(); applyPreferences(browserPreferences.value) }
});
