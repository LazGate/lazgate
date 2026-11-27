import { afterEach, expect, it } from 'vitest';
import { nextTick } from 'vue';
import { createAppI18n } from './i18n';
import { uiLanguage, uiText } from './uiText';
import { numberTokenRules } from './tokenRules';

afterEach(() => { uiLanguage.value = 'ru' });
it('updates shared controls when the application locale changes', async () => {
  const i18n = createAppI18n('ru');
  expect(uiText("This field is required")).toBe('Заполните поле');
  i18n.global.locale.value = 'en';
  await nextTick();
  expect(uiText("This field is required")).toBe('This field is required');
  expect(numberTokenRules(1,65535,true).invalid).toBe('Enter a whole number from 1 to 65535');
  expect(uiText('unknown diagnostic text')).toBe('unknown diagnostic text');
});
