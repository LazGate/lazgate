import { createApp, h, nextTick, reactive } from 'vue';
import { expect, it, vi } from 'vitest';
import OperationAction from './OperationAction.vue';
import { adminContext } from '../context';
import type { AdminSession } from '../session';

it('expands abbreviated output inline and leaves short output in place', async () => {
  const host = document.createElement('div');
  const action = reactive({ id: '22222222-2222-4222-8222-222222222222', full_output: true, truncated: false, output:'short', step: 'release.observe', executor: 'root', state: 'running', started_at_ms: 1 });
  const operationId = '11111111-1111-4111-8111-111111111111';
  const app = createApp({ render: () => h(OperationAction, { action, operationId, current: true }) });
  const text = vi.fn(async () => 'complete <script>log</script>');
  app.provide(adminContext, { prefix: '/administration', text } as unknown as AdminSession);
  app.mount(host);
  try {
    expect(host.querySelector('a')).toBeNull();
    expect(host.querySelector('pre')?.textContent).toBe('short');
    action.truncated = true;
    await nextTick();
    expect(text).not.toHaveBeenCalled();
    const link = host.querySelector('a')!;
    expect(link.getAttribute('href')).toBe(`/administration/api/v1/nodes/operations/${operationId}/actions/${action.id}/output?view=1`);
    expect(link.target).toBe('_blank');
    expect(link.hasAttribute('download')).toBe(false);
    link.click();
    await vi.waitFor(() => expect(host.querySelector('pre')?.textContent).toBe('complete <script>log</script>'));
    expect(host.querySelector('script')).toBeNull();
    action.full_output = false;
    await nextTick();
    expect(host.querySelector('a')).toBeNull();
  } finally { app.unmount(); }
});
