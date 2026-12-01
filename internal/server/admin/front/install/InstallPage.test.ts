import {expect,it,vi} from 'vitest';
import {createApp,h,nextTick,ref} from 'vue';
import {createRouter,createMemoryHistory} from 'vue-router';
import {createAppI18n} from '@shared/i18n';
import {uiLanguage} from '@shared/uiText';
import {adminContext} from '../context';
import type {AdminSession} from '../session';
import InstallPage from './InstallPage.vue';
vi.mock('../nodes/SSHTrustDialog.vue',()=>({default:{setup(_:unknown,{expose}:{expose:(v:unknown)=>void}){expose({ensure:async()=>true});return()=>null}}}));
vi.mock('@shared/PreferenceControls.vue',()=>({default:{render:()=>null}}));
vi.mock('./geo',()=>({useCountry:()=>({choice:ref('auto'),region:ref(''),countries:ref([]),autoLabel:ref('Auto'),lookup:async()=>{}})}));

it.each(['ru','en'] as const)('installation confirms, checks and only then starts (%s)',async language=>{
 vi.stubGlobal('matchMedia',vi.fn(()=>({matches:false,addEventListener:vi.fn(),removeEventListener:vi.fn()})));
 uiLanguage.value=language;
 const defaults=document.createElement('script');defaults.id='hysteria-defaults';defaults.textContent='{}';document.body.append(defaults);
 let valid=false;
 const json=vi.fn(async(path:string,options?:{method?:string})=>{
  if(path.includes('?check=1'))return {ok:valid,check_id:'f217763b-fafa-4685-80d5-d1d83442b2e0',expires_at:new Date(Date.now()+180000).toISOString(),checks:[{id:'port',title:'Порт {protocol} {port}',values:{protocol:'UDP',port:'51820'},status:valid?'success':'error',detail:valid?'':'occupied-port',recommendation:'Измените порт в настройках или освободите его, если занимающая его служба больше не нужна. Не останавливайте незнакомую службу.'}]};
  if(options?.method==='POST')return {operation_id:'operation'};
  return {items:[]};
 });
 const router=createRouter({history:createMemoryHistory(),routes:[{path:'/install/:protocol',component:InstallPage},{path:'/nodes/operations/:id',component:{render:()=>null}}]});await router.push('/install/amnezia');
 const host=document.createElement('div');document.body.append(host);
 const app=createApp(()=>h(InstallPage));app.use(router);app.use(createAppI18n(language));app.provide(adminContext,{json,can:()=>true,preferences:ref({}),savePreferences:async()=>{}} as unknown as AdminSession);app.mount(host);
 const button=(ru:string,en:string)=>Array.from(host.querySelectorAll<HTMLButtonElement>('button')).find(b=>b.textContent?.trim()===(language==='ru'?ru:en))!;
 const fill=async(label:string,value:string)=>{await nextTick();const item=Array.from(host.querySelectorAll('.el-form-item')).find(e=>e.querySelector('.el-form-item__label')?.textContent?.trim()===label);expect(item,host.textContent||label).toBeTruthy();const input=item!.querySelector('input')!;input.value=value;input.dispatchEvent(new Event('input'));await nextTick()};
 try{
  await fill(language==='ru'?'Имя сервера':'Server name','test-vpn');await fill('IP','192.0.2.10');await fill(language==='ru'?'Пароль':'Password','password');
  button('Далее','Next').click();await vi.waitFor(()=>expect(button('Завершить настройку','Finish configuration')).toBeTruthy());
  button('Завершить настройку','Finish configuration').click();await vi.waitFor(()=>expect(button('Проверить','Run checks')).toBeTruthy());
  expect(json.mock.calls.some(([,o])=>o?.method==='POST')).toBe(false);
  button('Проверить','Run checks').click();await nextTick();
  expect(json.mock.calls.some(([,o])=>o?.method==='POST')).toBe(false);
  const choice=host.querySelector<HTMLInputElement>('input[type=radio]')!;choice.click();await nextTick();
  button('Проверить','Run checks').click();await vi.waitFor(()=>expect(host.textContent).toContain('occupied-port'));
  expect(button('Установить','Install').disabled).toBe(true);
  button('Назад','Back').click();await nextTick();expect(host.textContent).toContain('test-vpn');
  valid=true;button('Проверить','Run checks').click();await vi.waitFor(()=>expect(button('Установить','Install').disabled).toBe(false));
  button('Установить','Install').click();await vi.waitFor(()=>expect(router.currentRoute.value.path).toBe('/nodes/operations/operation'));
  expect(json.mock.calls.filter(([p,o])=>o?.method==='POST'&&!p.includes('?check=1'))).toHaveLength(1);
 }finally{app.unmount();host.remove();defaults.remove();uiLanguage.value='ru';vi.unstubAllGlobals()}
});
