import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expect, it } from 'vitest';

it('renders confirmed progress, errors and persisted elapsed time without replacing unchanged steps', () => {
  const root = resolve(process.cwd(), '../../../installer/web');
  const original = document.body.innerHTML;
  document.body.innerHTML = new DOMParser().parseFromString(readFileSync(resolve(root, 'index.html'), 'utf8'), 'text/html').body.innerHTML;
  localStorage.setItem('lazgate-installer-language', 'ru');
  try {
    new Function(readFileSync(resolve(root, 'i18n.js'), 'utf8'))();
    const render = new Function(readFileSync(resolve(root, 'app.js'), 'utf8') + '\nreturn progress;')();
    const state = { config: { name: 'Example', domain: 'example.com' }, status: 'running', started_at_ms: 1000, finished_at_ms: 155000, steps: [
      { name: 'reserve', status: 'done' }, { name: 'packages', status: 'running' }, { name: 'download', status: 'pending' },
    ] };
    render(state);
    expect(document.querySelector('#progress-count')?.textContent).toBe('Завершено 1 из 3 этапов');
    expect(document.querySelector('#elapsed')?.textContent).toBe('Прошло 2 мин 34 сек');
    const current = document.querySelector('[aria-current="step"]');
    render(state);
    expect(document.querySelector('[aria-current="step"]')).toBe(current);
    render({ ...state, status: 'error', steps: [{ name: 'packages', status: 'error', error: '<b>Package failed</b>' }] });
    expect(document.querySelector('.step-error')?.textContent).toBe('<b>Package failed</b>');
    expect(document.querySelector('.step-error b')).toBeNull();
    expect(document.querySelector('#elapsed')?.textContent).toBe('Продолжительность 2 мин 34 сек');
  } finally { localStorage.removeItem('lazgate-installer-language'); document.body.innerHTML = original; }
});
