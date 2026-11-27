import { afterEach, expect, it, vi } from 'vitest';
import { createApp, h } from 'vue';
import { createAppI18n } from '@shared/i18n';
import { adminContext } from '../context';
import { createAdminSession } from '../session';
import TasksPanel from './TasksPanel.vue';

const cleanups: (() => void)[] = [];
afterEach(() => { cleanups.splice(0).forEach(f => f()); vi.restoreAllMocks(); vi.useRealTimers() });

it.each(['ru', 'en'] as const)('shows independent state/result and schedules, with no polling (%s)', async language => {
  const session = createAdminSession('/admin');
  const json = vi.spyOn(session, 'json').mockResolvedValue({ items: [
    { id: 'telemetry_aggregation', state: 'waiting', next_at: '2026-11-20T13:00:00Z', last: { status: 'error', error: 'disk full', duration_ms: 123, started_at: '2026-11-20T12:00:00Z' } },
    { id: 'queue_worker', state: 'running', on_work: true },
    { id: 'event_cleanup', state: 'waiting' },
  ] });
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(TasksPanel)); app.provide(adminContext, session); app.use(createAppI18n(language)); app.mount(host);
  cleanups.push(() => { app.unmount(); host.remove() });
  await vi.waitFor(() => expect(host.textContent).toContain('disk full'));
  for (const text of language === 'ru' ? ['Ожидает', 'Ошибка', 'При появлении работы', 'Ещё не выполнялась'] : ['Waiting', 'Error', 'When work arrives', 'Not run yet']) expect(host.textContent).toContain(text);
  expect(host.querySelector('button')).toBeNull();
  vi.useFakeTimers(); await vi.advanceTimersByTimeAsync(300000);
  expect(json).toHaveBeenCalledTimes(1);
});
