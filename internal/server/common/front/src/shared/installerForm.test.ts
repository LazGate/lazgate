import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expect, it, vi } from 'vitest';

it('sends every installer setting with numeric types and safely previews HTML', async () => {
  const root = resolve(process.cwd(), '../../../installer/web');
  const original = document.body.innerHTML;
  const defaults = JSON.parse(readFileSync(resolve(root, '../defaults.json'), 'utf8'));
  vi.useFakeTimers();
  sessionStorage.setItem('lazgate-installer-session', 'test-session');
  const parsed = new DOMParser().parseFromString(readFileSync(resolve(root, 'index.html'), 'utf8'), 'text/html');
  document.body.innerHTML = parsed.body.innerHTML;
  const w = window;
  const requests: {path: string; body: Record<string, unknown>}[] = [];
  vi.stubGlobal('fetch', async (path: string, options: RequestInit) => {
    if(path === '/api/state')return {ok:true,text:async()=>JSON.stringify({status:'draft',release:'v1.2.3',config:defaults,steps:[]})} as Response;
    const body = JSON.parse(String(options.body));
    requests.push({path, body});
    return { ok: true, text: async () => JSON.stringify({checks:[],fields:{},config:{...body,domain:'203-0-113-1.sslip.io'}}) } as Response;
  });
  localStorage.setItem('lazgate-installer-language', 'ru');
  try {
    new Function(readFileSync(resolve(root, 'i18n.js'), 'utf8'))();
    new Function(readFileSync(resolve(root, 'app.js'), 'utf8'))();
    await vi.advanceTimersByTimeAsync(0);
    const form = w.document.querySelector('form')!;
    const set = (name: string, value: string) => { (form.elements.namedItem(name) as HTMLInputElement).value = value; };
    set('name', 'Мой VPN'); set('blank_page_html', '<h1>Private</h1>');
    set('telemetry_retention_days', '7'); set('availability_retention_days', '45');
    set('traffic_retention_days', '60'); set('telemetry_interval_seconds', '120'); set('heartbeat_interval_seconds', '40');
    form.dispatchEvent(new w.Event('input', {bubbles:true}));
    expect(w.document.querySelector('#threshold')!.textContent).toContain('120 сек.');
    form.dispatchEvent(new w.Event('submit', {bubbles:true,cancelable:true}));
    await vi.advanceTimersByTimeAsync(0);
    expect(requests[0]).toEqual({path:'/api/check',body:{domain:'auto',name:'Мой VPN',timezone:'UTC',blank_page_html:'<h1>Private</h1>',telemetry_retention_days:7,availability_retention_days:45,traffic_retention_days:60,telemetry_interval_seconds:120,heartbeat_interval_seconds:40}});
    expect(w.document.querySelector('#summary')!.textContent).toContain('<h1>Private</h1>');
    expect(w.document.querySelector('#summary h1')).toBeNull();
    expect(form.elements.namedItem('version')).toBeNull();
    expect(w.document.querySelector('#release')!.textContent).toBe('v1.2.3');
    expect(w.document.querySelector('#summary')!.textContent).toContain('203-0-113-1.sslip.io');
  } finally { vi.clearAllTimers(); vi.useRealTimers(); sessionStorage.removeItem('lazgate-installer-session'); localStorage.removeItem('lazgate-installer-language'); document.body.innerHTML = original; vi.unstubAllGlobals(); }
});
