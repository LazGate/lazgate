import { afterEach, expect, it } from 'vitest';
import { nextTick } from 'vue';
import { createAppI18n } from './i18n';
import { message, sourceText, translations, translate, uiLanguage, uiText } from './uiText';
import { componentLanguage, languages } from './languages';
import { systemLanguage } from './preferences';

afterEach(() => { uiLanguage.value = 'en' });

it('uses literal English as the fallback, including contextual messages', () => {
  expect(uiLanguage.value).toBe('en');
  expect(uiText('A new message')).toBe('A new message');
  expect(translate('fr', message('Name', 'resource'))).toBe('Name');
  expect(createAppI18n('en').global.t('Unknown: @user.example | {count}', { count: 3 })).toBe('Unknown: @user.example | 3');
});

it('distinguishes grammatical and semantic contexts without exposing keys', async () => {
  const i18n = createAppI18n('ru');
  expect(i18n.global.t(message('Name', 'user'))).toBe('Имя');
  expect(i18n.global.t(message('Name', 'resource'))).toBe('Название');
  expect(uiText('Active', {}, 'problem')).toBe('Активна');
  expect(uiText('Active', {}, 'vpn')).toBe('Активен');
  expect(uiText('Edit')).toBe('Редактировать');
  expect(uiText('Duration')).toBe('Продолжительность');
  i18n.global.locale.value = 'en'; await nextTick();
  expect(uiText('Active', {}, 'problem')).toBe('Active');
});

it('preserves interpolation values and catalog placeholders', () => {
  const value = 'Сервер @host {count}';
  expect(translate('ru', 'Invalid network: {value}', { value })).toBe(`Некорректная сеть: ${value}`);
  for (const [key, text] of Object.entries(translations.ru!)) {
    const placeholders = (value: string) => (value.match(/\{\w+\}/g) || []).sort();
    expect(placeholders(text), key).toEqual(placeholders(sourceText(key)));
    expect(sourceText(key), key).not.toMatch(/[А-Яа-яЁё]/);
  }
});

it('keeps language selection and component locales aligned with the registry', () => {
  for (const code of Object.keys(languages)) {
    expect(translations[code]).toBeDefined();
    expect(componentLanguage(code).name).toBe(code);
    expect(systemLanguage([`${code}-XX`])).toBe(code);
  }
  expect(systemLanguage(['fr-FR'])).toBe('en');
  expect(componentLanguage('fr').name).toBe('en');
});
