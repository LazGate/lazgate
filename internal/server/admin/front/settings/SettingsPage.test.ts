import { expect, it, vi } from 'vitest';
import { createApp, h, nextTick } from 'vue';
import { createMemoryHistory, createRouter, RouterView } from 'vue-router';
import { createAppI18n } from '@shared/i18n';
import { uiLanguage } from '@shared/uiText';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { defaults } from '../install/model';
import SettingsPage from './SettingsPage.vue';

it.each(['ru','en'] as const)('requires successful checks and preserves edits after going back (%s)', async language => {
  vi.stubGlobal('matchMedia', vi.fn(()=>({matches:false,addEventListener:vi.fn(),removeEventListener:vi.fn()})));
  uiLanguage.value=language;
  const value=defaults('amnezia',{}); value.endpoint_host='vpn.example.com';
  let valid=false;
  const json=vi.fn(async (path:string, options?:{method?:string;body?:any})=>{
    if(path==='/ddns')return {items:[]};
    if(path==='/nodes/node')return {node:{id:'node',name:'VPN',type:'native_amneziawg'}};
    if(options?.method==='POST')return {ok:valid,checks:[{id:'check',title:'Совместимость с каскадом',status:valid?'success':'error',detail:valid?'':'subnet conflict'}]};
    if(options?.method==='PUT')return {operation_id:'operation'};
    return structuredClone(value);
  });
  const router=createRouter({history:createMemoryHistory(),routes:[{path:'/nodes/:id/settings',component:SettingsPage},{path:'/nodes/operations/:id',component:{render:()=>null}}]});
  await router.push('/nodes/node/settings');
  const host=document.createElement('div');document.body.append(host);
  const app=createApp(()=>h(RouterView));app.use(router);app.use(createAppI18n(language));app.provide(adminContext,{json,can:()=>true} as unknown as AdminSession);app.mount(host);
  const button=(ru:string,en:string)=>Array.from(host.querySelectorAll<HTMLButtonElement>('button')).find(b=>b.textContent?.trim()===(language==='ru'?ru:en))!;
  try {
    await vi.waitFor(()=>expect(host.querySelector('input')).toBeTruthy());
    const input=host.querySelector<HTMLInputElement>('input')!;input.value='changed.example.com';input.dispatchEvent(new Event('input'));await nextTick();
    button('Завершить настройку','Finish configuration').click();
    await vi.waitFor(()=>expect(host.querySelector('.settings-review')).toBeTruthy());
    expect(json.mock.calls.some(([,o])=>o?.method==='POST')).toBe(false);
    button('Проверить','Run checks').click();
    await vi.waitFor(()=>expect(host.textContent).toContain('subnet conflict'));
    expect(button('Применить','Apply').disabled).toBe(true);
    button('Назад','Back').click();await nextTick();
    expect(host.querySelector<HTMLInputElement>('input')?.value).toBe('changed.example.com');
    valid=true;
    button('Завершить настройку','Finish configuration').click();await vi.waitFor(()=>expect(host.querySelector('.settings-review')).toBeTruthy());
    button('Проверить','Run checks').click();await vi.waitFor(()=>expect(button('Применить','Apply').disabled).toBe(false));
    button('Применить','Apply').click();await vi.waitFor(()=>expect(router.currentRoute.value.path).toBe('/nodes/operations/operation'));
    const bodies=json.mock.calls.filter(([,o])=>o?.method==='POST'||o?.method==='PUT').map(([,o])=>o?.body);
    expect(bodies).toHaveLength(3);expect(bodies.every(b=>b.endpoint_host==='changed.example.com')).toBe(true);
  } finally {app.unmount();host.remove();uiLanguage.value='ru';vi.unstubAllGlobals()}
});

it.each(['continuation', 'retry'] as const)('reloads the editor when %s changes and discards old checks', async query => {
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() })));
  const value = defaults('amnezia', {}); value.endpoint_host = 'original.example.com';
  const json = vi.fn(async (path: string, options?: { method?: string; body?: any; signal?: AbortSignal }) => {
    if (path === '/ddns') return { items: [] };
    if (path === '/nodes/node') return { node: { id: 'node', type: 'native_amneziawg' } };
    if (path === '/nodes/operations/A' || path === '/nodes/operations/B') return { attempt_id: path.endsWith('A') ? 'attempt-A' : 'attempt-B' };
    if (options?.method === 'POST') return { ok: true, checks: [{ id: 'check', title: 'check', status: 'success' }] };
    if (options?.method === 'PUT') return { saved: true };
    if (path.includes('/draft?')) return { ...structuredClone(value), endpoint_host: path.includes('/A/') ? 'a.example.com' : 'b.example.com' };
    return structuredClone(value);
  });
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/:id/settings', component: SettingsPage }, { path: '/nodes/:id', component: { render: () => null } }] });
  await router.push('/nodes/node/settings?' + query + '=A');
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(RouterView)); app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, can: () => true } as unknown as AdminSession); app.mount(host);
  const button = (text: string) => [...host.querySelectorAll<HTMLButtonElement>('button')].find(b => b.textContent?.trim() === text)!;
  try {
    await vi.waitFor(() => expect(host.querySelector<HTMLInputElement>('input')?.value).toBe('a.example.com'));
    button('Завершить настройку').click(); await vi.waitFor(() => expect(button('Проверить')).toBeTruthy());
    button('Проверить').click(); await vi.waitFor(() => expect(button('Применить')?.disabled).toBe(false));
    const oldRequest = json.mock.calls.find(([, options]) => options?.method === 'POST')![1]!;
    await router.push('/nodes/node/settings?' + query + '=B');
    await vi.waitFor(() => expect(host.querySelector<HTMLInputElement>('input')?.value).toBe('b.example.com'));
    expect(oldRequest.signal?.aborted).toBe(true);
    expect(button('Применить')).toBeUndefined();
    button('Завершить настройку').click(); await vi.waitFor(() => expect(button('Проверить')).toBeTruthy());
    button('Проверить').click(); await vi.waitFor(() => expect(button('Применить')?.disabled).toBe(false));
    button('Применить').click();
    await vi.waitFor(() => expect(json.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(1));
    const [path, options] = json.mock.calls.find(([, options]) => options?.method === 'PUT')!;
    expect(path).toBe('/nodes/node/amnezia-settings' + (query === 'continuation' ? '?continuation=B&attempt_id=attempt-B' : ''));
    expect(options?.body.endpoint_host).toBe('b.example.com');
  } finally { app.unmount(); host.remove(); vi.unstubAllGlobals() }
});
