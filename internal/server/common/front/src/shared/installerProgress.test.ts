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

it('retries session exchange and state polling across temporary server errors', async () => {
  const root = resolve(process.cwd(), '../../../installer/web');
  const original = document.body.innerHTML;
  document.body.innerHTML = new DOMParser().parseFromString(readFileSync(resolve(root, 'index.html'), 'utf8'), 'text/html').body.innerHTML;
  const calls: {path:string, body?:string}[]=[];
  const responses=[503,200,500,401];
  let retry: (()=>Promise<void>)|undefined;
  const fetch=async (path:string, options:{body?:string})=>{
    calls.push({path,body:options.body});
    const status=responses.shift()!;
    return {ok:status===200,status,text:async()=>status===200?'{"session":"session-token"}':'unavailable'};
  };
  const page={hash:'#one-time-secret',pathname:'/',search:''};
  try {
    new Function(readFileSync(resolve(root, 'i18n.js'), 'utf8'))();
    const source=readFileSync(resolve(root,'app.js'),'utf8').trimEnd().replace(/authenticate\(\);$/, 'return authenticate;');
    const auth=new Function('fetch','setTimeout','setInterval','location','history',source)(
      fetch,(callback:()=>Promise<void>)=>{retry=callback;},()=>{},page,{replaceState:()=>{page.hash='';}});
    await auth();
    expect(page.hash).toBe('');
    await retry!();
    expect(calls.map(c=>c.path)).toEqual(['/api/session','/api/session','/api/state']);
    expect(calls[0].body).toBe(calls[1].body);
    const poll=retry!;
    retry=undefined;
    await poll();
    expect(calls[3].path).toBe('/api/state');
    expect(retry).toBeUndefined();
  } finally {sessionStorage.removeItem('lazgate-installer-session');document.body.innerHTML=original;}
});
