import { afterEach, expect, it, vi } from 'vitest';
import { createApp, h, nextTick } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createAppI18n } from '@shared/i18n';
import { adminContext } from '../context';
import { createAdminSession } from '../session';
import SystemPage from './SystemPage.vue';

const cleanups: (() => void)[] = [];
afterEach(() => { cleanups.splice(0).forEach(f => f()); vi.restoreAllMocks() });

async function mount(language: 'en' | 'ru', owner = true) {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: SystemPage }] });
  await router.push('/administration');
  const session = createAdminSession('/admin');
  session.principal.value = { identity_id: 'test', name: 'Test', role: owner ? 'owner' : 'viewer', permissions: owner ? ['settings:write', 'users:write', 'audit:read'] : ['admin:read'] };
  const json = vi.spyOn(session, 'json').mockImplementation(async path => (path === '/system/availability' ? { enabled: false, countries: [], target_valid: false } : path.startsWith('/system/problems') || path.startsWith('/system/queue') || path === '/system/tasks' ? { items: [], has_more: false } : { name: 'Chamomile', version: 'dev', started_at: '2026-11-19T12:00:00Z', uptime_seconds: 3661, timezone: 'UTC', backend: 'sqlite', public_url: 'http://localhost:18088', databases: [{ role: 'main', size_bytes: 4096, wal_bytes: 0, free_bytes: 10000 }, { role: 'auth', size_bytes: null }] }) as never);
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(SystemPage));
  app.provide(adminContext, session); app.use(router).use(createAppI18n(language)); app.mount(host);
  cleanups.push(() => { app.unmount(); host.remove() });
  await vi.waitFor(() => expect(host.textContent).toContain('Chamomile'));
  return { host, json, router };
}

it.each(['ru', 'en'] as const)('shows real summary, honest placeholders and refreshes only on demand (%s)', async language => {
  const { host, json, router } = await mount(language);
  expect(host.textContent).toContain(language === 'ru' ? 'Нет данных' : 'No data');
  expect(host.textContent).toContain(language === 'ru' ? 'Недоступно' : 'Unavailable');
  expect(host.textContent).toContain(language === 'ru' ? 'Мониторинг выключен' : 'Monitoring disabled');
  (host.querySelectorAll('[role="tab"]')[1] as HTMLElement).click();
  await vi.waitFor(() => expect(router.currentRoute.value.query.tab).toBe('tasks'));
  await vi.waitFor(() => expect(json).toHaveBeenCalledTimes(4));
  expect(json).toHaveBeenLastCalledWith('/system/tasks', expect.anything());
  host.querySelector<HTMLButtonElement>(`button[aria-label="${language === 'ru' ? 'Обновить' : 'Refresh'}"]`)!.click();
  await vi.waitFor(() => expect(json).toHaveBeenCalledTimes(7));
  await router.replace('/administration?tab=queue'); await nextTick();
  expect(host.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toContain(language === 'ru' ? 'Очередь выполнения' : 'Execution queue');
  await vi.waitFor(() => expect(json).toHaveBeenCalledTimes(8));
  host.querySelector<HTMLButtonElement>(`button[aria-label="${language === 'ru' ? 'Обновить' : 'Refresh'}"]`)!.click();
  await vi.waitFor(() => expect(json).toHaveBeenCalledTimes(11));
});

it('shows only the updates summary in the viewer menu', async () => {
  const { host } = await mount('en', false);
  host.querySelector<HTMLButtonElement>('[aria-label="Actions"]')!.click();
  await vi.waitFor(() => expect(Array.from(document.querySelectorAll('[role="menuitem"]'), item => item.textContent?.trim())).toEqual(['Updates']));
});

it('returns from administration to the dashboard', async () => {
  const { host, router } = await mount('ru');
  host.querySelector<HTMLElement>('.el-page-header__back')!.click();
  await vi.waitFor(() => expect(router.currentRoute.value.path).toBe('/'));
});
