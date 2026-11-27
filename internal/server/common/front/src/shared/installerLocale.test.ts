import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expect, it } from 'vitest';

it('translates all static installer text and preserves values when switching language', () => {
  const root = resolve(process.cwd(), '../../../installer/web');
  const original = document.body.innerHTML;
  document.body.innerHTML = new DOMParser().parseFromString(readFileSync(resolve(root, 'index.html'), 'utf8'), 'text/html').body.innerHTML;
  try {
    new Function(readFileSync(resolve(root, 'i18n.js'), 'utf8'))();
    new Function(readFileSync(resolve(root, 'app.js'), 'utf8'))();
    const input = document.querySelector<HTMLInputElement>('[name="name"]')!;
    input.value = 'Мой сервис';
    const select = document.querySelector<HTMLSelectElement>('#language')!;
    select.value = 'en'; select.dispatchEvent(new Event('change'));
    for(const node of document.querySelectorAll<HTMLElement>('[data-i18n]')) {
      expect(node.dataset.i18n).not.toMatch(/[А-Яа-яЁё]/);
      expect(node.textContent, node.dataset.i18n).not.toMatch(/[А-Яа-яЁё]/);
    }
    expect(input.value).toBe('Мой сервис');
    expect(document.documentElement.lang).toBe('en');
    expect(localStorage.getItem('lazgate-installer-language')).toBe('en');
    const interval = document.querySelector<HTMLInputElement>('[name="heartbeat_interval_seconds"]')!;
    interval.value = '1'; interval.dispatchEvent(new Event('input', {bubbles:true}));
    expect(interval.validationMessage).toBe('Enter a number from 5 to 3600');
    select.value = 'ru'; select.dispatchEvent(new Event('change'));
    expect(interval.validationMessage).toBe('Введите число от 5 до 3600');
    expect(document.querySelector('h1')?.textContent).toBe('Первичная установка');
    expect(document.querySelector('#language option[value="system"]')?.textContent).toBe('Системный');
    expect(document.querySelector('#theme option[value="system"]')?.textContent).toBe('Системная');
    expect(input.value).toBe('Мой сервис');
  } finally { document.body.innerHTML = original; localStorage.removeItem('lazgate-installer-language'); }
});
