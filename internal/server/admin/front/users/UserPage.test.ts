import { expect, it, vi } from 'vitest';
import { createApp, h, ref } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { createAppI18n } from '@shared/i18n';
import UserPage from './UserPage.vue';

vi.mock('../dashboard/TrafficChart.vue', () => ({ __esModule: true, default: { template: '<div data-testid="traffic-chart" />' } }));

it('loads the overview and active tab only and presents connections without actions', async () => {
  const user = { id: 'user', username: 'test', display_name: 'Test User', status: 'active', created_at: '2026-11-12T01:00:00Z', updated_at: '2026-11-12T01:00:00Z' };
  const json = vi.fn(async (path: string) => {
    if (path.endsWith('/policies')) return { items: [{id:'policy',name:'Personal access'}] };
    if (path === '/access-policies/policy') return {name:'Personal access',connection_limit:3,nodes:[{id:'n',name:'Server'}]};
    if (path.includes('/overview')) return { user, online: false, last_seen_ms: 0, active_connections: 0, totals: { tx_bytes: 10, rx_bytes: 20, total_bytes: 30 } };
    if (path.includes('/traffic')) return { traffic_over_time: [] };
    if (path.endsWith('/connections')) return { connections: [{ id: 'c', name: 'Phone', access: 'active', pending: false, protocol: 'hysteria2', node_id: 'n', node_name: 'Server', sessions: 2 }] };
    throw new Error(path);
  });
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/user/:id', component: UserPage }] });
  await router.push('/user/user');
  await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(UserPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, revision: ref(0), can: () => true } as unknown as AdminSession);
  app.mount(host);
  try {
    await vi.waitFor(() => expect(host.textContent).toContain('Нет данных об активности'));
    const policyButton=[...host.querySelectorAll<HTMLButtonElement>('button')].find(el=>el.textContent==='Personal access')!;
    expect(policyButton).toBeTruthy();policyButton.click();
    await vi.waitFor(()=>expect(document.body.textContent).toContain('Лимит подключений'));
    expect(json.mock.calls.some(([path])=>path==='/access-policies/policy')).toBe(true);
    (document.body.querySelector('.el-dialog__headerbtn') as HTMLButtonElement).click();
    expect(json.mock.calls.some(([path]) => path.endsWith('/connections'))).toBe(false);
    const tab = [...host.querySelectorAll<HTMLElement>('[role="tab"]')].find(el => el.textContent === 'Подключения')!;
    tab.click();
    await vi.waitFor(() => expect(host.textContent).toContain('Phone'));
    expect(host.querySelector('.el-table')?.textContent).toContain('Онлайн');
    expect(host.querySelectorAll('.el-table button')).toHaveLength(0);
    expect(host.textContent).not.toContain('Добавить подключение');
    expect(json.mock.calls.filter(([path]) => path.includes('/overview'))).toHaveLength(1);
  } finally { app.unmount(); host.remove() }
});
