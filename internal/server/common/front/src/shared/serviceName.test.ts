import { messages } from '@shared/messages';
import { afterEach, expect, it } from 'vitest';
import { computed } from 'vue';
import { serviceName, serviceText, setServiceName } from './serviceName';
import { createAppI18n } from './i18n';

const original = serviceName.value;
afterEach(() => setServiceName(original));

it('updates reactive text and preserves the service name literally', () => {
  const help = computed(() => serviceText('Связь с {serviceName}. {serviceName}'));
  setServiceName('Chamomile');
  expect(help.value).toBe('Связь с Chamomile. Chamomile');
  setServiceName('<b>$&</b>');
  expect(help.value).toBe('Связь с <b>$&</b>. <b>$&</b>');
  expect(document.body.dataset.appName).toBe('<b>$&</b>');
  expect(serviceText('https://example.com/docs')).toBe('https://example.com/docs');
});

it('uses a fallback for an empty name', () => {
  setServiceName('  ');
  expect(serviceName.value).toBe('LazGate');
});

it('interpolates the name in connection messages in both locales', () => {
  for (const locale of ['ru', 'en'] as const) {
    const i18n = createAppI18n(locale);
    for (const key of ['serverConnected', 'serverConnecting', 'serverDisconnected']) {
      expect(i18n.global.t(messages[key] ?? (key), { serviceName: 'Chamomile' })).toContain('Chamomile');
    }
  }
});
