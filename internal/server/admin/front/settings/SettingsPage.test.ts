import { expect, it, vi } from 'vitest';
import { createApp, h, nextTick } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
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
  const app=createApp(()=>h(SettingsPage));app.use(router);app.use(createAppI18n(language));app.provide(adminContext,{json,can:()=>true} as unknown as AdminSession);app.mount(host);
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
