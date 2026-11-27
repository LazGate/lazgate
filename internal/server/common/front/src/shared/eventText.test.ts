import { beforeEach as selectTestLocale } from 'vitest';
import { uiLanguage as testLanguage } from '@shared/uiText';
selectTestLocale(() => { testLanguage.value = 'ru' });
import { afterEach, describe, expect, it } from 'vitest';
import { eventText } from './eventText';
import { uiLanguage } from './uiText';

afterEach(() => { uiLanguage.value = 'ru' });

describe('eventText', () => {
  it('preserves the original Russian message and responds to language changes', () => {
    const event = { type: 'hysteria.install.done', message: 'Сервер Hysteria2 VPS готов.' };
    expect(uiLanguage.value).toBe('ru');
    expect(eventText(event)).toBe(event.message);
    uiLanguage.value = 'en';
    expect(eventText(event)).toBe('Hysteria2 server ready.');
    uiLanguage.value = 'ru';
    expect(eventText(event)).toBe(event.message);
  });

  it.each(['active', 'held', 'deleted', 'updated'])('uses connection action %s and preserves every name verbatim', action => {
    uiLanguage.value = 'en';
    const verbs: Record<string, string> = { active: 'activated', held: 'blocked', deleted: 'deleted', updated: 'updated' };
    const connection = '  Подключение удалено: "done"  ', user = 'Ошибка операции', node = 'Сервер для Alice на Москва';
    const payload = { action, connection_name: connection, user_name: user, node_name: node };
    expect(eventText({ type: 'connection.applied', message: 'ignored', payload })).toBe(`Connection ${connection} for ${user} ${verbs[action]} on ${node}.`);
    expect(payload.connection_name).toBe(connection);
  });

  it('supports client connection payloads and scheduled connections', () => {
    uiLanguage.value = 'en';
    expect(eventText({ type: 'connection.applied', message: '', payload: { connection_name: 'Телефон', applied_status: 'held' } })).toBe('Connection Телефон blocked.');
    expect(eventText({ type: 'connection.created', message: '', payload: { connection_name: 'Телефон', node_name: 'Москва' } })).toBe('Connection Телефон scheduled on Москва.');
  });

  it.each([
    ['running', 'in progress'], ['waiting', 'waiting for server confirmation'], ['done', 'completed'], ['failed', 'failed'], ['expired', 'timed out'],
    ['restoring', 'restoring previous settings'], ['restored', 'failed; previous settings restored'],
    ['restore_failed', 'failed to restore previous settings'],
  ])('describes operation state %s', (state, expected) => {
    uiLanguage.value = 'en';
    expect(eventText({ type: 'operations.changed', message: 'Операция', payload: { kind: 'hysteria2.update', state, node_name: 'Ошибка: restored' } })).toBe(`Hysteria2 settings update ${expected}: Ошибка: restored`);
  });

  it('keeps silent operation invalidations silent', () => {
    uiLanguage.value = 'en';
    expect(eventText({ type: 'operations.changed', message: '', payload: { state: 'done', notify: false } })).toBe('');
  });

  it.each([
    ['settings.operation.changed', 'settings.rollback', 'applied', 'Restore previous settings: completed'],
    ['node.restart.changed', 'node.restart', 'failed', 'Restart VPN service: failed'],
    ['hysteria.install.step.applied', 'hysteria.install.wait_agent', 'running', 'Wait for agent: in progress'],
    ['hysteria.install.step.applied', 'hysteria.install.verify', 'ok', 'Verify service: completed'],
    ['hysteria.install.step.failed', 'hysteria.install.verify', 'failed', 'Verify service: failed'],
    ['awg.install.applied', 'awg.install.prepare', 'applied', 'Prepare server: completed'],
    ['awg.install.failed', 'awg.install.agent', 'failed', 'Install agent: failed'],
  ])('localizes %s from step and state codes', (type, step_type, status, expected) => {
    uiLanguage.value = 'en';
    const payload = { step_type, status, message: 'raw diagnostic: Ошибка', status_text: 'ошибка' };
    expect(eventText({ type, message: 'original', payload })).toBe(expected);
    expect(payload.message).toBe('raw diagnostic: Ошибка');
  });

  it('preserves nested names and reports partial enrollment', () => {
    uiLanguage.value = 'en';
    expect(eventText({ type: 'user.enrolled', message: '', payload: { user: { display_name: 'Пользователь создан', username: 'other' }, partial: true } })).toBe('User Пользователь создан created, but connections were only partially created.');
    expect(eventText({ type: 'awg.install.done', message: '', payload: { node: { name: 'Сервер готов' } } })).toBe('AmneziaWG server ready: Сервер готов.');
  });

  it('translates only exact application-owned bootstrap messages', () => {
    uiLanguage.value = 'en';
    expect(eventText({ type: 'node.install.bootstrap', message: 'Не удалось подготовить сервер по SSH' })).toBe('Could not prepare the server over SSH');
    const message = 'Не удалось подготовить сервер по SSH: custom diagnostic';
    expect(eventText({ type: 'node.install.bootstrap', message })).toBe(message);
  });

  it.each([undefined, null, [], 'invalid', { state: 'future' }, { state: 'toString' }])('handles unknown or malformed metadata without rewriting text', payload => {
    uiLanguage.value = 'en';
    const message = 'Ошибка операции: Пользователь создан';
    expect(eventText({ type: 'operations.changed', message, payload })).toBe(message);
    expect(eventText({ type: 'diagnostic.log', message, payload })).toBe(message);
    expect(eventText({ message, payload })).toBe(message);
  });
});
