import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, expect, it } from 'vitest';
import { computed } from 'vue';
import { uiLanguage } from '@shared/uiText';
import { operationReason } from './operationProgress';

const source = (file: string) => readFileSync(resolve(import.meta.dirname, '../../../agent/operations', file), 'utf8');
const phrases = (text: string) => [...text.matchAll(/"([^"\n]*[А-Яа-яЁё][^"\n]*)"/g)].map(match => match[1]!);
const settings = source('settings_response.go');
afterEach(() => { uiLanguage.value = 'ru' });

it('covers exact settings fallback and bootstrap phrases from the backend', () => {
  const reasons = phrases(settings + source('bootstrap.go')).filter(text => !text.includes('%d'));
  expect(reasons.length).toBeGreaterThan(35);
  uiLanguage.value = 'en';
  for (const reason of reasons) {
    expect(operationReason(reason), reason).not.toMatch(/[А-Яа-яЁё]/);
    expect(operationReason(`${reason}: native detail`)).toBe(`${reason}: native detail`);
  }
  uiLanguage.value = 'ru';
  for (const reason of reasons) expect(operationReason(reason)).toBe(reason);
});

it('translates all known backend phase and cause combinations reactively', () => {
  const phases = phrases(settings.split('phase := map')[1]!.split('port :=')[0]!);
  const reasons = phrases(settings.split('switch failure.GetCause()')[1]!.split('return phase +')[0]!);
  expect(phases).toHaveLength(13);
  expect(reasons).toHaveLength(8);
  const messages = phases.flatMap(phase => reasons.map(reason => `${phase}: ${reason.replace('%d', '443')}`));
  const translated = computed(() => messages.map(operationReason));
  expect(translated.value).toEqual(messages);
  uiLanguage.value = 'en';
  for (const message of translated.value) expect(message).not.toMatch(/[А-Яа-яЁё]/);
  expect(operationReason('Проверка работы VPN: Не подтверждено прослушивание UDP-порта 443')).toBe('Checking VPN operation: Could not confirm that UDP port 443 is listening');
  expect(operationReason('Применение настроек VPN: агент не передал распознаваемую причину ошибки')).toBe('Applying VPN settings: the agent did not provide a recognized error reason');
  uiLanguage.value = 'ru';
  expect(translated.value).toEqual(messages);
});

it('accepts only canonical valid UDP ports and preserves unknown text verbatim', () => {
  uiLanguage.value = 'en';
  for (const port of [1, 443, 51820, 65535]) {
    expect(operationReason(`Проверка параметров: UDP-порт ${port} уже занят. Выберите другой порт`)).toBe(`Parameter validation: UDP port ${port} is already in use. Choose another port`);
    expect(operationReason(`Проверка работы VPN: Не подтверждено прослушивание UDP-порта ${port}`)).toBe(`Checking VPN operation: Could not confirm that UDP port ${port} is listening`);
  }
  const unknown = [
    'Пользовательский сервер: UDP-порт 443 уже занят. Выберите другой порт',
    'native: Проверка параметров: UDP-порт 443 уже занят. Выберите другой порт',
    'Проверка параметров: custom stderr: permission denied\n/etc/конфигурация',
    'Проверка параметров: Сервер',
    'Проверка параметров: UDP-порт 443 уже занят. Выберите другой порт: native detail',
    'Проверка параметров: UDP-порт 443 уже занят. Выберите другой порт\n',
    'Проверка параметров: Не удалось завершить этап\n',
    'Проверка параметров:  Не удалось завершить этап',
    'Проверка параметров: {port} $& $1 пользовательский текст',
    ...['0', '65536', '999999', '-1', '1.5', '0443', 'abc'].flatMap(port => [
      `Проверка параметров: UDP-порт ${port} уже занят. Выберите другой порт`,
      `Проверка работы VPN: Не подтверждено прослушивание UDP-порта ${port}`,
    ]),
  ];
  for (const message of unknown) expect(operationReason(message)).toBe(message);
});
