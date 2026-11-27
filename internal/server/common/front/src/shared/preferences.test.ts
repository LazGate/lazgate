import { afterEach, expect, it, vi } from 'vitest';
import { nextTick } from 'vue';
import { applyPreferences, browserPreferences, resolvedLanguage, resolvedTheme, saveBrowserPreferences, systemLanguage } from './preferences';
const system = vi.hoisted(() => {
  const listeners: ((event: { matches: boolean }) => void)[] = [];
  Object.defineProperty(window, 'matchMedia', { configurable: true, value: () => ({
    matches: false, addEventListener: (_: string, callback: (event: { matches: boolean }) => void) => listeners.push(callback),
    removeEventListener: () => {},
  }) });
  return { listeners };
});

afterEach(() => { localStorage.clear(); applyPreferences({ language: 'system', theme: 'system' }) });
it('resolves the preferred browser language with an English fallback', () => {
  expect(systemLanguage(['ru-RU', 'en'])).toBe('ru');
  expect(systemLanguage(['en-US', 'ru'])).toBe('en');
  expect(systemLanguage(['de-DE'])).toBe('en');
  expect(systemLanguage([])).toBe('en');
});
it('applies explicit profile choices without replacing anonymous preferences', async () => {
  saveBrowserPreferences({ language: 'en', theme: 'light' });
  applyPreferences({ language: 'ru', theme: 'dark' });
  await nextTick();
  expect(resolvedLanguage.value).toBe('ru');
  expect(resolvedTheme.value).toBe('dark');
  expect(document.documentElement.classList.contains('dark')).toBe(true);
  expect(document.documentElement.dataset.theme).toBe('dark');
  expect(browserPreferences.value).toEqual({ language: 'en', theme: 'light' });
  expect(JSON.parse(localStorage.getItem('lazgate-browser-preferences')!)).toEqual({ language: 'en', theme: 'light' });
});
it('switches to light without leaving dark Element Plus variables active', () => {
  applyPreferences({ language: 'en', theme: 'dark' });
  applyPreferences({ language: 'en', theme: 'light' });
  expect(document.documentElement.classList.contains('dark')).toBe(false);
  expect(document.documentElement.dataset.theme).toBe('light');
});
it('follows system changes only when system is selected', () => {
  applyPreferences({ language: 'system', theme: 'system' });
  system.listeners.forEach(listener => listener({ matches: true }));
  expect(resolvedTheme.value).toBe('dark');
  system.listeners.forEach(listener => listener({ matches: false }));
  expect(resolvedTheme.value).toBe('light');
  applyPreferences({ language: 'ru', theme: 'dark' });
  system.listeners.forEach(listener => listener({ matches: false }));
  expect(resolvedTheme.value).toBe('dark');
});
