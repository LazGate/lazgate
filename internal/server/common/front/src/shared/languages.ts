import en from 'element-plus/es/locale/lang/en';
import ru from 'element-plus/es/locale/lang/ru';

// UI registry. New locales also need a uiText catalog, an installer catalog,
// and a model.Language entry so the server accepts saved preferences.
export const languages = {
  en: { name: 'English', components: en },
  ru: { name: 'Русский', components: ru },
} as const;
export type Language = keyof typeof languages;
export function isLanguage(value: string): value is Language {
  return Object.hasOwn(languages, value);
}
export function componentLanguage(locale: string) {
  return languages[isLanguage(locale) ? locale : 'en'].components;
}
