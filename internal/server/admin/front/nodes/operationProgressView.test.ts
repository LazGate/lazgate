import { beforeEach as selectTestLocale } from 'vitest';
import { uiLanguage as testLanguage } from '@shared/uiText';
selectTestLocale(() => { testLanguage.value = 'ru' });
import { expect, it, vi } from 'vitest';
import { createApp, h, nextTick, ref } from 'vue';
import OperationProgress from './OperationProgress.vue';
import type { Operation } from './operationProgress';

it('updates progress in place and stops the elapsed timer after completion', async () => {
  vi.useFakeTimers();
  vi.setSystemTime(155000);
  const operation = ref<Operation>({ id: 'op', node_id: 'node', node_name: 'VPN', kind: 'hysteria2.restart', state: 'waiting', current_step: 'node.restart', started_at_ms: 1000 });
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp(() => h(OperationProgress, { operation: operation.value }));
  app.mount(host);
  try {
    expect(host.querySelector('[aria-current="step"]')?.textContent).toContain('Ожидает подтверждения');
    expect(host.textContent).toContain('2 мин 34 сек');
    await vi.advanceTimersByTimeAsync(1000);
    expect(host.textContent).toContain('2 мин 35 сек');
    operation.value = { ...operation.value, state: 'done', finished_at_ms: 156000, steps: [{ type: 'node.restart', state: 'applied', completed_at_ms: 156000 }] };
    await nextTick();
    expect(host.querySelector('[aria-current="step"]')).toBeNull();
    expect(host.querySelector('li.success')?.textContent).toContain('Готово');
    expect(host.textContent).toContain('Завершено 1 из 1 этапов');
    await vi.advanceTimersByTimeAsync(10000);
    expect(host.textContent).toContain('Продолжительность 2 мин 35 сек');
  } finally { app.unmount(); host.remove(); vi.useRealTimers() }
});
