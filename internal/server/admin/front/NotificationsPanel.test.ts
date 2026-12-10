import { afterEach,expect,it,vi } from 'vitest';
import { createApp,h,ref } from 'vue';
import { createMemoryHistory,createRouter } from 'vue-router';
import { createAppI18n } from '@shared/i18n';
import { adminContext } from './context';
import type { AdminSession } from './session';
import NotificationsPanel from './NotificationsPanel.vue';
const cleanups:(()=>void)[]=[];
afterEach(()=>{cleanups.splice(0).forEach(f=>f());vi.restoreAllMocks()});
async function mount(language:'ru'|'en', release=false){
 const item=release?{id:'n1',kind:'release',phase:'available',subject:'0.1.7',created_ms:1000,read:false}:{id:'n1',kind:'connection',phase:'opened',subject:'VPN-Test',node_id:'node1',created_ms:1000,read:false};
 const json=vi.fn(async(_path:string,options?:{method?:string})=>options?.method==='POST'?{}:{items:[item],has_more:false,unread:1});
 const router=createRouter({history:createMemoryHistory(),routes:[{path:'/:pathMatch(.*)*',component:{render:()=>null}}]});await router.push('/');
 const host=document.createElement('div');document.body.append(host);const changed=vi.fn();const revision=ref(0);
 const app=createApp(()=>h(NotificationsPanel));app.use(router).use(createAppI18n(language));app.provide(adminContext,{json,unread:ref(1),notificationsChanged:changed,notificationsRevision:revision} as unknown as AdminSession);app.mount(host);
 cleanups.push(()=>{app.unmount();host.remove()});await vi.waitFor(()=>expect(host.textContent).toContain(release?'0.1.7':'VPN-Test'));
 return{host,json,router,changed,revision};
}
it.each(['ru','en'] as const)('opening does not mark notifications read; following marks only one (%s)',async language=>{
 const{host,json,router,changed}=await mount(language);
 expect(json).toHaveBeenCalledTimes(1);expect(host.textContent).toContain(language==='ru'?'Не прочитано':'Unread');
 const actions=host.querySelectorAll('.notification-actions button');
 expect(actions[0]?.getAttribute('aria-label')).toBe(language==='ru'?'Обновить':'Refresh');
 expect(actions[1]?.textContent).toContain(language==='ru'?'Прочитать все':'Mark all as read');
 host.querySelector<HTMLButtonElement>('.notification-link')!.click();
 await vi.waitFor(()=>expect(router.currentRoute.value.path).toBe('/nodes/node1'));
 expect(json).toHaveBeenCalledWith('/notifications/n1/read',{method:'POST',body:{}});expect(changed).toHaveBeenCalledOnce();
});
it('keeps the empty state mounted while switching filters',async()=>{
 const{host,json,revision}=await mount('ru');
 json.mockResolvedValueOnce({items:[],has_more:false,unread:0});revision.value++;
 await vi.waitFor(()=>expect(host.querySelector('.el-empty')).toBeTruthy());
 const empty=host.querySelector('.el-empty');
 let finish!:()=>void;
 const pending=new Promise<void>(resolve=>{finish=resolve});
 json.mockImplementationOnce(async()=>{await pending;return {items:[],has_more:false,unread:0}});
 (host.querySelectorAll('.el-radio-button')[1] as HTMLElement).click();
 await vi.waitFor(()=>expect(host.querySelector('.notification-list')?.getAttribute('aria-busy')).toBe('true'));
 expect(host.querySelector('.el-empty')).toBe(empty);
 finish();
 await vi.waitFor(()=>expect(host.querySelector('.notification-list')?.getAttribute('aria-busy')).toBe('false'));
 expect(host.querySelector('.el-empty')).toBe(empty);
});
it('marks all read only on explicit action and refreshes on SSE invalidation',async()=>{
 const{host,json,changed,revision}=await mount('ru');revision.value++;await vi.waitFor(()=>expect(json).toHaveBeenCalledTimes(2));
 [...host.querySelectorAll('button')].find(b=>b.textContent?.includes('Прочитать все'))!.click();
 await vi.waitFor(()=>expect(json).toHaveBeenCalledWith('/notifications/read',{method:'POST',body:{}}));expect(changed).toHaveBeenCalledOnce();
});

it('renders the available release in bold and opens updates',async()=>{
 const {host,router}=await mount('ru',true);
 expect(host.querySelector('.release-notice')?.textContent).toBe('Доступна новая версия 0.1.7');
 expect(host.querySelector('.release-notice strong')?.textContent).toBe('0.1.7');
 host.querySelector<HTMLButtonElement>('.notification-link')!.click();
 await vi.waitFor(()=>expect(router.currentRoute.value.path).toBe('/administration/updates'));
});
