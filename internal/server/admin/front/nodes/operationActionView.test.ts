import { createApp, h, nextTick, ref } from 'vue';
import { beforeEach, expect, it } from 'vitest';
import { uiLanguage } from '@shared/uiText';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import OperationAction from './OperationAction.vue';
import type { OperationAction as Action } from './operationProgress';

beforeEach(() => { uiLanguage.value = 'ru' });
const base: Action = { id: 'action', step: 'install', kind: 'ssh.sh', executor: 'root', host: '192.0.2.1:2222', state: 'running', command: 'apt-get update', started_at_ms: 1000 };
function mount(action: Action, current = true, operationKind?: string) {
  const value = ref(action), active = ref(current);
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationAction, { action: value.value, current: active.value, operationKind, operationId:'op' }));
  app.provide(adminContext,{prefix:'/admin'} as AdminSession);
  app.mount(host);
  return { host, value, active, close: () => { app.unmount(); host.remove() } };
}
it('renders the compact SSH heading and updates the actual action result in place', async () => {
  const view = mount({ ...base });
  try {
    expect(view.host.querySelector('.executor > span')?.textContent).toBe('192.0.2.1:2222');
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
    expect(view.host.querySelector('.action-heading')?.textContent).toContain('Панель → API dynv6.comPOST /records');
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

it('shows how a legacy local release check ran without a separate link for empty output', () => {
  const view = mount({...base, host:'localhost', kind:'ssh', step:'release.observe', name:'Check systemctl', full_output:true}, true, 'release.lazgate');
  try {
    expect(view.host.querySelector('.executor')?.textContent).toBe('127.0.0.1rootПрямой запуск');
    expect(view.host.querySelector('a')).toBeNull();
  } finally { view.close() }
});

it.each([
  ['Check systemctl', 'systemctl show -p DropInPaths --value lazgate.service', 'Проверяем дополнительные файлы конфигурации lazgate.service'],
  ['Check systemctl', 'systemctl show -p FragmentPath --value lazgate.service', 'Проверяем путь к файлу службы lazgate.service'],
  ['Check /opt/lazgate/bin/laz', '/opt/lazgate/bin/laz --version', 'Проверяем версию программы /opt/lazgate/bin/laz'],
  ['Compare with release version - 1.2.3', '/opt/lazgate/bin/laz --version', 'Сверяем версию /opt/lazgate/bin/laz с ожидаемой версией 1.2.3'],
  ['Check bash', 'bash -c \'source "$1"; lazgate_migration_catalogue\' catalogue script.sh', 'Сверяем список миграций с описанием релиза'],
  ['stop', 'systemctl stop lazgate.service', 'Останавливаем службу lazgate.service'],
  ['VPS cleanup command', 'systemctl disable agent.service', 'Отключаем автозапуск agent.service'],
])('describes the recorded purpose of %s', (name, command, expected) => {
  const view = mount({...base, step:'release.observe', name, command});
  try { expect(view.host.querySelector('.action-heading')?.textContent).toContain(expected) }
  finally { view.close() }
});

it('shows which host and file a local replacement affected', () => {
  const view = mount({...base, step:'release.observe', kind:'filesystem', host:'192.0.2.8', name:'Replace binary', command:'atomic replace /tmp/laz -> /opt/lazgate/bin/laz'}, true, 'release.lazgate');
  try {
    expect(view.host.querySelector('.executor')?.textContent).toBe('192.0.2.8rootФайловая система');
    expect(view.host.querySelector('.action-heading')?.textContent).toContain('Заменяем исполняемый файл /opt/lazgate/bin/laz');
  } finally { view.close() }
});

it('shows unobserved traffic as a warning for installations and updates',()=>{
 const check={...base,kind:'check',state:'unobserved',output:'No bidirectional traffic observed during verification: IPv4 UDP/443'};
 const install=mount(check,true,'amneziawg.install');
 const update=mount(check,true,'release.vps');
 try {
   expect(install.host.querySelector('.action-status')?.textContent).toBe('Трафик ещё не подтверждён');
   expect(update.host.querySelector('.action-status')?.textContent).toBe('Трафик ещё не подтверждён');
 } finally {install.close();update.close()}
});

it('shows the route and hides only protocol frames in UFW output',()=>{
 const view=mount({...base,state:'done',name:'SSH command',step:'awg.install.ufw_rules',
   command:"/bin/sh procedure ufw-open 'abc-def' 4 1 <redacted> 'route/awg0/ens3/10.8.3.0/24' 'active'",
   output:'LAZGATE_ACTION_BEGIN ufw\nRule added\nLAZGATE_ACTION_EXIT 0 1'});
 try {
   expect(view.host.querySelector('.action-heading')?.textContent).toContain('10.8.3.0/24 · awg0 → ens3');
   expect(view.host.querySelector('details:last-of-type .action-output')?.textContent).toBe('Rule added');
 } finally {view.close()}
});

it('keeps unnamed SSH actions distinct from their stage without exposing script contents',()=>{
  const view=mount({...base,step:'hysteria.install.write_config',name:'SSH command',command:'private script'});
  try {
    const title=view.host.querySelector('.action-heading')!.textContent;
    expect(title).toContain('Команда SSH');
    expect(title).not.toContain('private script');
    expect(title).not.toContain('Hysteria2');
  } finally { view.close() }
});

it('renders a collapsed history with individual check results and second precision',()=>{
  const view=mount({...base,state:'done',name:'Check the operation marker',history:[{...base,id:'old',state:'done',output:'previous response'}]});
  try {
    expect(view.host.textContent).toContain('Проверок: 2');
    const history=Array.from(view.host.querySelectorAll('details')).find(el=>el.querySelector('summary')?.textContent==='История проверок');
    expect(history?.open).toBe(false);
    expect(history?.textContent).toContain('previous response');
    expect(view.host.querySelector('time')?.textContent).toMatch(/:\d\d:\d\d/);
  } finally { view.close() }
});
