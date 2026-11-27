import { createI18n } from 'vue-i18n';
import { watch } from 'vue';
import { sourceText, translations, uiLanguage } from './uiText';
import { resolvedLanguage } from './preferences';

export { useI18n } from 'vue-i18n';

export function createAppI18n(locale?: string) {
  const i18n = createI18n({
    legacy: false,
    locale: locale ?? resolvedLanguage.value,
    fallbackLocale: 'en',
    messages: translations,
    missingWarn: false,
    fallbackWarn: false,
    // Source messages are literal text, not paths or Vue message-format syntax.
    messageResolver: (catalog, key) => (catalog as Record<string, string>)[key] ?? sourceText(key),
    messageCompiler: source => {
      const text = typeof source === 'string' ? source : '';
      return (context: { named: (key: string) => unknown }) => text.replace(/\{(\w+)\}/g, (placeholder, key) => {
        const value = context.named(key);
        return value === undefined ? placeholder : String(value);
      });
    },
  });
  if (locale === undefined) watch(resolvedLanguage, value => { i18n.global.locale.value = value });
  watch(i18n.global.locale, value => { uiLanguage.value = value }, { immediate: true });
  return i18n;
}
