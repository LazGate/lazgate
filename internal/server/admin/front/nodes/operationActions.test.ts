import { createApp, h } from 'vue';
import { expect, it } from 'vitest';
import { createAppI18n } from '@shared/i18n';
import OperationProgress from './OperationProgress.vue';

it('renders individual SSH attempts with real exit codes and unknown results', () => {
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationProgress, { operation: {
    id: 'op', node_id: 'node', node_name: 'VPN', kind: 'masque.install', state: 'failed',
    current_step: 'install.bootstrap', started_at_ms: 1000,
    actions: [
      { id: 'first', step: 'install.bootstrap', executor: 'root', state: 'failed', started_at_ms: 1000, finished_at_ms: 2000, exit_code: 27 },
      { id: 'second', step: 'install.bootstrap', executor: 'management', state: 'running', started_at_ms: 3000 },
    ],
  } }));
  app.use(createAppI18n('ru')); app.mount(host);
  try {
    const actions = host.querySelectorAll('.execution-actions li');
    expect(actions).toHaveLength(2);
    expect(actions[0]!.textContent).toContain('27');
    expect(actions[0]!.textContent).toContain('root');
    expect(actions[1]!.textContent).toContain('management');
    expect(actions[1]!.textContent).not.toContain('27');
    expect(actions[0]!.querySelector('.action-status')?.textContent).toBe('Ошибка');
    expect(actions[1]!.querySelector('.action-status')?.textContent).toBe('Результат неизвестен');
    expect(host.querySelector<HTMLDetailsElement>('li.error details')?.open).toBe(true);
  } finally { app.unmount(); host.remove() }
});
