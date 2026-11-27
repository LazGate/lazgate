import { computed, ref, watch } from 'vue';
import { isLanguage, type Language } from './languages';

export type LanguagePreference = Language | 'system';
export type ThemePreference = 'light' | 'dark' | 'system';
export interface UserPreferences { language: LanguagePreference; theme: ThemePreference }
const storageKey = 'lazgate-browser-preferences';
const defaults: UserPreferences = { language: 'system', theme: 'system' };

export function systemLanguage(languages: readonly string[]): Language {
  const language = (languages[0] || '').toLowerCase().split('-')[0]!;
  return isLanguage(language) ? language : 'en';
}
function storedPreferences(): UserPreferences {
  try {
    const value = JSON.parse(localStorage.getItem(storageKey) || '{}');
    return {
      language: isLanguage(value.language) ? value.language : 'system',
      theme: ['light', 'dark', 'system'].includes(value.theme) ? value.theme : 'system',
    };
  } catch { return { ...defaults } }
}
export const browserPreferences = ref<UserPreferences>(storedPreferences());
const activePreferences = ref<UserPreferences>({ ...browserPreferences.value });
const language = ref(systemLanguage(typeof navigator === 'undefined' ? [] : navigator.languages));
const media = typeof window !== 'undefined' && typeof window.matchMedia === 'function'
  ? window.matchMedia('(prefers-color-scheme: dark)') : undefined;
const dark = ref(media?.matches ?? false);
export const resolvedLanguage = computed(() => activePreferences.value.language === 'system' ? language.value : activePreferences.value.language);
export const resolvedTheme = computed(() => activePreferences.value.theme === 'system' ? dark.value ? 'dark' : 'light' : activePreferences.value.theme);

export function applyPreferences(value: UserPreferences) {
  activePreferences.value = { ...value };
}
export function saveBrowserPreferences(value: UserPreferences) {
  browserPreferences.value = { ...value };
  try { localStorage.setItem(storageKey, JSON.stringify(value)) } catch { /* Private browsing may disable storage. */ }
  applyPreferences(value);
}
function languageChanged() { language.value = systemLanguage(navigator.languages) }
function themeChanged(event: MediaQueryListEvent) { dark.value = event.matches }
if (typeof window !== 'undefined') window.addEventListener('languagechange', languageChanged);
media?.addEventListener('change', themeChanged);
watch([resolvedTheme, resolvedLanguage], ([theme, locale]) => {
  if (typeof document === 'undefined') return;
  document.documentElement.classList.toggle('dark', theme === 'dark');
  document.documentElement.dataset.theme = theme;
  document.documentElement.lang = locale;
}, { immediate: true, flush: 'sync' });
if (import.meta.hot) import.meta.hot.dispose(() => {
  window.removeEventListener('languagechange', languageChanged);
  media?.removeEventListener('change', themeChanged);
});
