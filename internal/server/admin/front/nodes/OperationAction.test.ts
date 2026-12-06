import { createApp, h, nextTick, reactive } from 'vue';
import { expect, it } from 'vitest';
import OperationAction from './OperationAction.vue';
import { adminContext } from '../context';
import type { AdminSession } from '../session';

it('offers a direct full-output download only when the journal has that output', async () => {
  const host = document.createElement('div');
  const action = reactive({ id: '22222222-2222-4222-8222-222222222222', full_output: true, step: 'release.observe', executor: 'root', state: 'running', started_at_ms: 1 });
  const operationId = '11111111-1111-4111-8111-111111111111';
  const app = createApp({ render: () => h(OperationAction, { action, operationId, current: true }) });
  app.provide(adminContext, { prefix: '/administration' } as AdminSession);
  app.mount(host);
  try {
    const link = host.querySelector('a')!;
    expect(link.getAttribute('href')).toBe(`/administration/api/v1/nodes/operations/${operationId}/actions/${action.id}/output`);
    expect(link.hasAttribute('download')).toBe(true);
    action.full_output = false;
    await nextTick();
    expect(host.querySelector('a')).toBeNull();
  } finally { app.unmount(); }
});
