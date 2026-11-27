import { expect, it, vi } from 'vitest';
import { createApp, h, ref } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { createAppI18n } from '@shared/i18n';
import UsersPage from './UsersPage.vue';

it('loads pages and searches on the server without loading the full user list', async () => {
  const json = vi.fn(async () => ({ items: [{ id: 'one', name: 'First', access: 'active', connection_names: [], connection_count: 0, traffic_today_bytes: 0, traffic_all_time_bytes: 0 }], total: 101 }));
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/users', component: UsersPage }] });
  await router.push('/users'); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(UsersPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, revision: ref(0), can: () => true } as unknown as AdminSession);
  app.mount(host);
  try {
    await vi.waitFor(() => expect(host.querySelector('.btn-next')).not.toBeNull());
    expect(json).toHaveBeenLastCalledWith(expect.stringContaining('limit=50&offset=0'), expect.anything());
    (host.querySelector('.btn-next') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(json).toHaveBeenLastCalledWith(expect.stringContaining('offset=50'), expect.anything()));
    const input = host.querySelector('input')!;
    input.value = 'Other'; input.dispatchEvent(new Event('input', { bubbles: true }));
    await vi.waitFor(() => expect(json).toHaveBeenLastCalledWith(expect.stringContaining('offset=0&search=Other'), expect.anything()));
  } finally { app.unmount(); host.remove() }
});

it.each([
  ['/users', '/users/deleted', 'Добавить пользователя'],
  ['/user/test/connections', '/user/test/deleted-connections', 'Добавить подключение'],
])('switches current/deleted lists at %s', async (current, deleted, addLabel) => {
  const user = { id: 'test', username: 'test', display_name: 'Test', status: 'active' };
  const json = vi.fn(async (path: string) => path.endsWith('/summary') ? { user, connections: [] } : { user, items: [] });
  const router = createRouter({ history: createMemoryHistory(), routes: [
    { path: '/users', component: UsersPage }, { path: '/users/deleted', component: UsersPage },
    { path: '/user/:id/connections', component: UsersPage }, { path: '/user/:id/deleted-connections', component: UsersPage },
  ] });
  await router.push(current); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(UsersPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, revision: ref(0), can: () => true } as unknown as AdminSession);
  app.mount(host);
  const select = (label: string) => [...host.querySelectorAll<HTMLElement>('[role="tab"]')].find(el => el.textContent === label)!.click();
  try {
    await vi.waitFor(() => expect(host.textContent).toContain(addLabel));
    select('Удалённые');
    await vi.waitFor(() => expect(router.currentRoute.value.path).toBe(deleted));
    await vi.waitFor(() => expect(host.textContent).not.toContain(addLabel));
    expect(host.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('Удалённые');
    select('Текущие');
    await vi.waitFor(() => expect(router.currentRoute.value.path).toBe(current));
    await vi.waitFor(() => expect(host.textContent).toContain(addLabel));
    expect(json.mock.calls.some(([path]) => path === '/nodes')).toBe(false);
  } finally { app.unmount(); host.remove() }
});
