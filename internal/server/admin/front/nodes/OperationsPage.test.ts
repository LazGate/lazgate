import { expect, it, vi } from 'vitest';
import { createApp, h, ref } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { createAppI18n } from '@shared/i18n';
import OperationsPage from './OperationsPage.vue';

it('reloads on SSE invalidation without periodic requests', async () => {
  const revision = ref(0);
  const json = vi.fn(async () => []);
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/operations', component: OperationsPage }] });
  await router.push('/nodes/operations'); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationsPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, operationsRevision: revision, can: () => true } as unknown as AdminSession);
  vi.useFakeTimers();
  app.mount(host);
  try {
    await vi.advanceTimersByTimeAsync(0);
    expect(json).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(10000);
    expect(json).toHaveBeenCalledTimes(1);
    revision.value++;
    await vi.advanceTimersByTimeAsync(0);
    expect(json).toHaveBeenCalledTimes(2);
  } finally { app.unmount(); host.remove(); vi.useRealTimers() }
});

it('cleans an unregistered failed installation only after confirmation', async () => {
  const source = '10000000-0000-4000-8000-000000000001';
  const cleanup = '10000000-0000-4000-8000-000000000002';
  const op = { id: source, node_id: 'unregistered-node', node_name: 'Incomplete VPN', kind: 'amneziawg.install', state: 'failed', current_step: 'awg.install.prepare', steps: [], started_at_ms: 1 };
  const json = vi.fn(async (path: string, init?: RequestInit) => init?.method === 'POST' ? { operation_id: cleanup } : path.endsWith(cleanup) ? { ...op, id: cleanup, kind: 'vpn.cleanup', state: 'running' } : op);
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/operations/:operationId', component: OperationsPage }] });
  await router.push('/nodes/operations/' + source); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationsPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, operationsRevision: ref(0), can: () => true } as unknown as AdminSession);
  const settle = async () => { for (let i=0;i<5;i++) await new Promise(resolve => setTimeout(resolve, 0)); };
  app.mount(host);
  try {
    await settle();
    const button = [...host.querySelectorAll('button')].find(b => b.textContent?.trim() === 'Очистить VPS');
    expect(button).toBeDefined(); button!.click(); await settle();
    expect(json.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(false);
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain('сохранённый SSH-доступ');
    dialog.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();
    expect(json).toHaveBeenCalledWith('/nodes/operations/' + source + '/cleanup-vps', { method: 'POST' });
    expect(router.currentRoute.value.params.operationId).toBe(cleanup);
  } finally { app.unmount(); host.remove() }
});

it('keeps installation history but hides retry after cleanup was requested', async () => {
  const source = '10000000-0000-4000-8000-000000000001';
  const cleanup = '10000000-0000-4000-8000-000000000002';
  const json = vi.fn(async () => ({ id: source, node_id: 'unregistered-node', node_name: 'Incomplete VPN', kind: 'amneziawg.install', state: 'failed', current_step: 'awg.install.prepare', cleanup_operation_id: cleanup, steps: [], started_at_ms: 1 }));
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/operations/:operationId', component: OperationsPage }] });
  await router.push('/nodes/operations/' + source); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationsPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, operationsRevision: ref(0), can: () => true } as unknown as AdminSession);
  vi.useFakeTimers(); app.mount(host);
  try {
    await vi.advanceTimersByTimeAsync(0);
    expect(host.textContent).toContain('Incomplete VPN');
    expect(host.textContent).toContain('Продолжить её нельзя');
    expect(host.textContent).not.toContain('Повторить этап установки');
    const link = host.querySelector(`a[href="/nodes/operations/${cleanup}"]`);
    expect(link?.textContent).toContain('Открыть операцию очистки');
    expect([...host.querySelectorAll('button')].some(b => b.textContent?.trim() === 'Очистить VPS')).toBe(true);
  } finally { app.unmount(); host.remove(); vi.useRealTimers() }
});
