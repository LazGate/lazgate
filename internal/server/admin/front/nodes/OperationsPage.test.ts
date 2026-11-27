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
