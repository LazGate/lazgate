import { expect, it, vi } from 'vitest';
import { createAdminSession } from './session';
import { applyPreferences, browserPreferences, resolvedLanguage, resolvedTheme } from '@shared/preferences';

it('loads the signed-in user language and saves changes through the authenticated API', async () => {
  localStorage.setItem('laz_admin_csrf:/admin', 'csrf');
  const requests: { path: string; method?: string; body?: unknown }[] = [];
  vi.stubGlobal('fetch', async (path: string, options: RequestInit) => {
    requests.push({path, method: options.method, body: options.body ? JSON.parse(String(options.body)) : undefined});
    const data = path.endsWith('/auth/me') ? {principal: {name: 'First', role: 'viewer', permissions: []}} : path.endsWith('/status') ? {online_nodes:0,total_nodes:0,online_connections:0,updated_at_ms:1} : {language:'en',theme:'dark'};
    return {ok:true,json:async()=>data} as Response;
  });
  vi.stubGlobal('EventSource', class { static CLOSED=2; close() {} addEventListener() {} });
  const session = createAdminSession('/admin');
  try {
    await session.start();
    expect(session.language.value).toBe('en');
    expect(session.theme.value).toBe('dark');
    expect(resolvedLanguage.value).toBe('en'); expect(resolvedTheme.value).toBe('dark');
    await session.saveLanguage('ru');
    expect(session.language.value).toBe('ru');
    expect(requests).toContainEqual({path:'/admin/api/v1/auth/preferences',method:'PUT',body:{language:'ru',theme:'dark'}});
    await session.savePreferences({ language: 'system', theme: 'light' });
    expect(session.preferences.value).toEqual({ language: 'system', theme: 'light' });
    expect(requests).toContainEqual({path:'/admin/api/v1/auth/preferences',method:'PUT',body:{language:'system',theme:'light'}});
    vi.stubGlobal('fetch', async () => new Response('{}', { status: 500 }));
    await expect(session.savePreferences({ language: 'en', theme: 'dark' })).rejects.toThrow();
    expect(session.preferences.value).toEqual({ language: 'system', theme: 'light' });
    expect(resolvedTheme.value).toBe('light');
    const next = createAdminSession('/admin');
    expect(next.preferences.value).toEqual({ language: 'system', theme: 'system' });
    next.stop();
  } finally { session.stop();localStorage.removeItem('laz_admin_csrf:/admin');vi.unstubAllGlobals();applyPreferences(browserPreferences.value) }
});
