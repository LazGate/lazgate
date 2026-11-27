import { ref } from 'vue';
import ru from './locales/ru.json';
import serverMessages from './locales/serverMessages.json';

export const translations: Record<string, Record<string, string>> = { en: {}, ru };
export const uiLanguage = ref('en');

// Context distinguishes identical English messages with different meanings or grammar.
export function message(source: string, context: string): string {
  return `${context}\u0004${source}`;
}

export function sourceText(source: string): string {
  return source.slice(source.indexOf('\u0004') + 1);
}

// API diagnostics still include server-owned Russian messages. Normalize only exact matches.
export function serverMessage(source: string): string {
  return (serverMessages as Record<string, string>)[source] ?? source;
}

export function translate(locale: string, source: string, values: Record<string, string | number> = {}): string {
  source = serverMessage(source);
  const text = translations[locale]?.[source] ?? sourceText(source);
  return text.replace(/\{(\w+)\}/g, (placeholder, key) => values[key] === undefined ? placeholder : String(values[key]));
}

export function uiText(source: string, values: Record<string, string | number> = {}, context?: string): string {
  return translate(uiLanguage.value, context ? message(source, context) : source, values);
}
