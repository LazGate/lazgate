import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

const root = resolve(process.cwd(), '../../../installer/web');
const source = (name: string) => readFileSync(resolve(root, name), 'utf8');
let original: string;
let dark = false;
let mediaChange: () => void;
let languageChange: () => void;
let originalTheme: string | undefined;
let originalLanguage: string;

beforeEach(() => {
  original = document.body.innerHTML;
  originalTheme = document.documentElement.dataset.theme;
  originalLanguage = document.documentElement.lang;
  document.body.innerHTML = new DOMParser().parseFromString(source('index.html'), 'text/html').body.innerHTML;
  localStorage.clear(); sessionStorage.clear();
  dark = false;
  vi.spyOn(navigator, 'language', 'get').mockReturnValue('en-US');
  vi.stubGlobal('matchMedia', vi.fn(query => {
    expect(query).toBe('(prefers-color-scheme: dark)');
    return { get matches() { return dark; }, addEventListener: (_: string, listener: () => void) => { mediaChange = listener; } };
  }));
  vi.spyOn(window, 'addEventListener').mockImplementation((type, listener) => {
    if (type === 'languagechange') languageChange = listener as () => void;
  });
});
afterEach(() => {
  document.body.innerHTML = original;
  if (originalTheme === undefined) delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = originalTheme;
  document.documentElement.lang = originalLanguage;
  localStorage.clear(); sessionStorage.clear();
  vi.restoreAllMocks(); vi.unstubAllGlobals();
});
function boot() {
  new Function(source('i18n.js'))();
  new Function(source('app.js'))();
}
function select(id: string, value: string) {
  const element = document.querySelector<HTMLSelectElement>('#' + id)!;
  element.value = value; element.dispatchEvent(new Event('change'));
}

it.each([['ru-RU', 'ru'], ['ru', 'ru'], ['RU-ru', 'ru'], ['en-US', 'en'], ['de-DE', 'en']])('defaults to system language for %s', (browser, expected) => {
  vi.spyOn(navigator, 'language', 'get').mockReturnValue(browser);
  boot();
  expect(document.documentElement.lang).toBe(expected);
  expect(document.querySelector<HTMLSelectElement>('#language')?.value).toBe('system');
  expect(document.querySelector<HTMLSelectElement>('#theme')?.value).toBe('system');
  expect(localStorage.length).toBe(0);
});

it('follows live system theme changes only when System is selected', () => {
  dark = true; boot();
  expect(document.documentElement.dataset.theme).toBe('dark');
  dark = false; mediaChange();
  expect(document.documentElement.dataset.theme).toBe('light');
  select('theme', 'dark');
  expect(localStorage.getItem('lazgate-installer-theme')).toBe('dark');
  mediaChange(); expect(document.documentElement.dataset.theme).toBe('dark');
  select('theme', 'light'); dark = true; mediaChange();
  expect(document.documentElement.dataset.theme).toBe('light');
  select('theme', 'system');
  expect(document.documentElement.dataset.theme).toBe('dark');
  expect(localStorage.getItem('lazgate-installer-theme')).toBe('system');
});

it('updates system language live, but keeps explicit language and form values', () => {
  boot();
  const field = document.querySelector<HTMLInputElement>('[name="name"]')!;
  field.value = 'Мой сервис';
  const html = document.querySelector<HTMLTextAreaElement>('[name="blank_page_html"]')!;
  html.value = '<h1>Мой HTML</h1>';
  vi.spyOn(navigator, 'language', 'get').mockReturnValue('ru-RU');
  languageChange(); expect(document.documentElement.lang).toBe('ru');
  select('language', 'en'); languageChange();
  expect(document.documentElement.lang).toBe('en');
  expect(localStorage.getItem('lazgate-installer-language')).toBe('en');
  select('theme', 'light'); select('language', 'system');
  expect(document.documentElement.lang).toBe('ru');
  expect(localStorage.getItem('lazgate-installer-language')).toBe('system');
  expect(field.value).toBe('Мой сервис');
  expect(html.value).toBe('<h1>Мой HTML</h1>');
  expect(document.querySelector('[name="name"]')).toBe(field);
});

it('restores explicit preferences independently of system settings', () => {
  localStorage.setItem('lazgate-installer-language', 'ru');
  localStorage.setItem('lazgate-installer-theme', 'dark');
  boot();
  expect(document.documentElement.lang).toBe('ru');
  expect(document.documentElement.dataset.theme).toBe('dark');
  expect(document.querySelector<HTMLSelectElement>('#language')?.value).toBe('ru');
  expect(document.querySelector<HTMLSelectElement>('#theme')?.value).toBe('dark');
});

it('treats invalid persisted preferences as System', () => {
  localStorage.setItem('lazgate-installer-language', 'invalid');
  localStorage.setItem('lazgate-installer-theme', 'invalid');
  boot();
  expect(document.documentElement.lang).toBe('en');
  expect(document.documentElement.dataset.theme).toBe('light');
  expect(document.querySelector<HTMLSelectElement>('#language')?.value).toBe('system');
  expect(document.querySelector<HTMLSelectElement>('#theme')?.value).toBe('system');
});

it('remains usable when local storage is blocked', () => {
  const storage = vi.spyOn(window, 'localStorage', 'get').mockImplementation(() => { throw new Error('blocked'); });
  try {
    boot(); select('language', 'ru'); select('theme', 'dark');
    expect(document.documentElement.lang).toBe('ru');
    expect(document.documentElement.dataset.theme).toBe('dark');
  } finally { storage.mockRestore(); }
});

it('provides labeled controls outside the submitted form and initializes theme before styling', () => {
  boot();
  for (const id of ['language', 'theme']) {
    const control = document.querySelector<HTMLSelectElement>('#' + id)!;
    expect(control.closest('form')).toBeNull();
    expect(control.labels?.[0]?.textContent).toContain(id === 'language' ? 'Language' : 'Theme');
    expect(control.options.length).toBe(3);
  }
  const html = source('index.html');
  expect(html.indexOf('src="/i18n.js"')).toBeLessThan(html.indexOf('href="/style.css"'));
  const css = source('style.css');
  expect(css).toContain('radial-gradient(ellipse at top left,#101e2b 0,transparent 65%)');
  expect(css).toContain(':root[data-theme="light"]');
  expect(css).toMatch(/:root\[data-theme="light"\][^{]*\{[^}]*--page-gradient:linear-gradient\(/);
});
