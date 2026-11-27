import { afterEach, expect, it, vi } from 'vitest';
import { createApp, h } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createAppI18n } from '@shared/i18n';
import { adminContext } from '../context';
import { createAdminSession } from '../session';
import ExecutionQueuePanel from './ExecutionQueuePanel.vue';

const cleanups: (() => void)[] = [];
afterEach(() => { cleanups.splice(0).forEach(f => f()); vi.restoreAllMocks(); vi.useRealTimers() });

it.each(['ru', 'en'] as const)('shows read-only queue, reasons and links without polling (%s)', async language => {
  const session = createAdminSession('/admin');
  const json = vi.spyOn(session, 'json').mockResolvedValue({ items: [
    { id: 'one', type: 'node.restart', node_id: 'node', node_name: 'test-server', operation_id: 'operation', state: 'retry', wait_reason: 'retry', created_at_ms: 1795120000000, next_attempt_ms: 1795120100000, attempts: 3, last_error: 'connection refused' },
    { id: 'two', type: 'node.auth.refresh', node_id: null, node_name: '', operation_id: null, state: 'waiting', wait_reason: 'sync', created_at_ms: 1795120000000, attempts: 1 },
  ], has_more: false });
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: ExecutionQueuePanel }] });
  await router.push('/administration');
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(ExecutionQueuePanel)); app.provide(adminContext, session); app.use(router).use(createAppI18n(language)); app.mount(host);
  cleanups.push(() => { app.unmount(); host.remove() });
  await vi.waitFor(() => expect(host.textContent).toContain('connection refused'));
  expect(host.textContent).toContain(language === 'ru' ? 'Ожидает повтора' : 'Waiting to retry');
  expect(host.textContent).toContain(language === 'ru' ? 'Ожидает подтверждения синхронизации подключений' : 'Waiting for connection synchronization confirmation');
  expect(host.querySelector('a[href="/nodes/operations/operation"]')).not.toBeNull();
  expect(host.querySelector('a[href="/nodes/node"]')).not.toBeNull();
  expect(host.querySelector('button')).toBeNull();
  vi.useFakeTimers(); await vi.advanceTimersByTimeAsync(300000);
  expect(json).toHaveBeenCalledTimes(1);
});
