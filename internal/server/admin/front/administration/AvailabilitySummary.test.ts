import { afterEach, expect, it, vi } from 'vitest';
import { createApp, h } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createAppI18n } from '@shared/i18n';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import AvailabilitySummary from './AvailabilitySummary.vue';

const cleanups: (() => void)[]=[];
afterEach(()=>{cleanups.splice(0).forEach(f=>f());vi.restoreAllMocks()});
it.each(['ru','en'] as const)('shows partial failure and the previous state in the popup (%s)',async language=>{
 const json=vi.fn(async()=>({enabled:true,running:false,target_valid:true,target:'https://example.org/',manual_after_ms:0,countries:[{code:'CN',current:{status:'partial',first_ms:1000,last_ms:2000,probes:[]},previous:{status:'available',first_ms:100,last_ms:900,probes:[]}}]}));
 const host=document.createElement('div');document.body.append(host);
 const router=createRouter({history:createMemoryHistory(),routes:[{path:'/:pathMatch(.*)*',component:{render:()=>null}}]});await router.push('/administration');
 const app=createApp(()=>h(AvailabilitySummary));app.use(router);app.use(createAppI18n(language));app.provide(adminContext,{json,can:()=>true} as unknown as AdminSession);app.mount(host);cleanups.push(()=>{app.unmount();host.remove()});
 await vi.waitFor(()=>expect(host.textContent).toContain(language==='ru'?'Частично недоступен из:':'Partially unavailable from:'));
 expect(host.querySelector('.summary-action')?.textContent).toContain(language==='ru'?'Подробнее':'Details');
 expect(host.querySelector('.availability-summary')?.classList.contains('is-text')).toBe(true);
 host.querySelector<HTMLButtonElement>('button')!.click();
 await vi.waitFor(()=>expect(document.querySelector('[role="dialog"]')?.textContent).toContain(language==='ru'?'Предыдущее состояние':'Previous state'));
 const dialog=document.querySelector('[role="dialog"]')!;
 expect(dialog.textContent).toContain(language==='ru'?'Последняя проверка':'Last check');
 const check=[...dialog.querySelectorAll('button')].find(b=>b.textContent?.includes(language==='ru'?'Проверить сейчас':'Check now'))!;
 check.click();await vi.waitFor(()=>expect(json).toHaveBeenCalledTimes(3));
 expect(json.mock.calls[1]).toEqual(['/system/availability/check',{method:'POST',body:{}}]);
 const settings=[...dialog.querySelectorAll('button')].find(b=>b.textContent?.includes(language==='ru'?'Настройки':'settings'))!;
 settings.click();await vi.waitFor(()=>expect(router.currentRoute.value.fullPath).toBe('/administration/settings?tab=monitoring'));
});
