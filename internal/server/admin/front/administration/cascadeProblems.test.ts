import { afterEach, expect, it } from 'vitest';
import { uiLanguage } from '@shared/uiText';
import { problemAdvice, problemTitle } from './problems';

afterEach(() => { uiLanguage.value = 'ru' });
it.each(['ru', 'en'] as const)('explains cascade database retries (%s)', language => {
  uiLanguage.value = language;
  expect(problemTitle('cascade_geoip')).toBe(language === 'ru'
    ? 'Не удалось обновить IP-подсети стран для каскадов'
    : 'Could not update country IP networks for cascades');
  expect(problemAdvice('cascade_geoip')).toContain('GitHub');
  expect(problemAdvice('cascade_geoip')).toContain(language === 'ru' ? 'автоматически' : 'automatically');
});
