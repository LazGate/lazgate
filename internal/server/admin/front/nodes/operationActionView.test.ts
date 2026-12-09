import { createApp, h, nextTick, ref } from 'vue';
import { beforeEach, expect, it } from 'vitest';
import { uiLanguage } from '@shared/uiText';
import OperationAction from './OperationAction.vue';
import type { OperationAction as Action } from './operationProgress';

beforeEach(() => { uiLanguage.value = 'ru' });
const base: Action = { id: 'action', step: 'install', kind: 'ssh.sh', executor: 'root', host: '192.0.2.1:2222', state: 'running', command: 'apt-get update', started_at_ms: 1000 };
function mount(action: Action, current = true) {
  const value = ref(action), active = ref(current);
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationAction, { action: value.value, current: active.value })); app.mount(host);
  return { host, value, active, close: () => { app.unmount(); host.remove() } };
}
it('renders the compact SSH heading and updates the actual action result in place', async () => {
  const view = mount({ ...base });
  try {
    expect(view.host.querySelector('.action-heading')?.textContent).toContain('VPS 192.0.2.1:2222root/bin/shapt-get update');
    expect(view.host.querySelector('[role=status]')?.textContent).toBe('Выполняется');
    expect(view.host.textContent).not.toContain('Код:');
    view.value.value = { ...base, state: 'done', finished_at_ms: 2000, exit_code: 0, output: 'Fetched packages\nDone' };
    await nextTick();
    expect(view.host.querySelector('[role=status]')?.textContent).toBe('Успешно');
    expect(view.host.querySelector('.action-result')?.textContent).toContain('Код: 0');
    expect(view.host.querySelector('details:last-of-type .action-output')?.textContent).toBe('Fetched packages\nDone');
    expect(view.host.querySelectorAll('time')).toHaveLength(2);
    expect(view.host.textContent).toContain('Окончание:');
  } finally { view.close() }
});
it.each([
  ['failed', 'Ошибка', true], ['interrupted', 'Прервано', true], ['running', 'Результат неизвестен', false], ['unrecognized', 'Результат неизвестен', true],
])('shows %s without inventing an exit code', (state, expected, current) => {
  const view = mount({ ...base, state }, current as boolean);
  try {
    expect(view.host.querySelector('[role=status]')?.textContent).toBe(expected);
    expect(view.host.textContent).not.toContain('Код:');
  } finally { view.close() }
});
it('keeps command failures and their safe multiline output visible without treating HTML as markup', () => {
  const view = mount({ ...base, state: 'failed', exit_code: 100, finished_at_ms: 2000, command: 'set -eu\napt-get update', output: '<script>bad()</script>\nDNS failure' });
  try {
    expect(view.host.querySelector('.action-result')?.textContent).toContain('Код: 100');
    expect(view.host.querySelector('.action-status')?.textContent).toBe('Ошибка');
    expect(view.host.querySelector('script')).toBeNull();
    expect(view.host.querySelector('details:last-of-type .action-output')?.textContent).toContain('\nDNS failure');
    expect(view.host.querySelector<HTMLDetailsElement>('.action-command')?.open).toBe(false);
    expect(view.host.querySelector('.action-command pre')?.textContent).toBe('set -eu\napt-get update');
  } finally { view.close() }
});
it('labels HTTP status separately from a shell exit code', () => {
  const view = mount({ ...base, kind: 'http', executor: 'LazGate', host: 'dynv6.com', command: 'POST /records', state: 'done', http_status: 201, finished_at_ms: 2000 });
  try {
    expect(view.host.querySelector('.action-heading')?.textContent).toContain('LazGate → API dynv6.comPOST /records');
    expect(view.host.querySelector('.action-result')?.textContent).toContain('HTTP 201');
    expect(view.host.textContent).not.toContain('Bash');
    expect(view.host.textContent).not.toContain('Код:');
  } finally { view.close() }
});

it('preserves independent disclosures across a journal refresh and shows startup errors in the summary', async () => {
  const view = mount({...base, host:'[2001:db8::1]:22', name:'Check whether awg0 remains after tunnel removal'});
  try {
    const [command, result] = view.host.querySelectorAll<HTMLDetailsElement>('details');
    result!.open = true;
    view.value.value = {...view.value.value, state:'failed', output:'cannot start /bin/sh',finished_at_ms:1250};
    await nextTick();
    expect(view.host.querySelector('.executor')?.textContent).toContain('[2001:db8::1]');
    expect(view.host.querySelector('.executor')?.textContent).not.toContain(':22');
    expect(view.host.querySelector('.action-heading')?.textContent).toContain('Проверяем, остался ли интерфейс awg0');
    expect(command!.open).toBe(false);
    expect(result!.open).toBe(true);
    expect(view.host.querySelector('.failure')?.textContent).toBe('cannot start /bin/sh');
    expect(view.host.querySelector('.action-timing')?.textContent).toContain('< 1 с');
  } finally {view.close()}
});
