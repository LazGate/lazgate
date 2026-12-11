import { createApp, h, nextTick, ref } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { afterEach, expect, it, vi } from 'vitest';
import { createAppI18n } from '@shared/i18n';
import { setServiceName } from '@shared/serviceName';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import UpdatesPage from './UpdatesPage.vue';

let cleanup = () => {};
afterEach(() => {cleanup();vi.useRealTimers();setServiceName('LazGate')});
const versions = ['0.1.7','0.1.6'];
const options = versions.map(version => ({
  version, immediate:version==='0.1.6', installed_panel:false,
  panels: version==='0.1.7' ? ['0.1.7'] : versions,
}));
async function mount(currentPanelSupportsLower = false, journal: object[] = [], {readOnly=false, pending=false, coLocated=false} = {}) {
  setServiceName('Мой VPN');
  let finish!: () => void;
  const slow = new Promise<void>(resolve => {finish=resolve});
  const json = vi.fn(async (path:string, req?:{method?:string;body?:{targets:{node_id:string|null;version:string;enable_ufw?:boolean}[]}}):Promise<unknown> => {
    if (path === '/updates?check=1' && req?.method === 'POST') {pending=false;return {checked:true}}
    if (path === '/nodes/operations?kind=release') return [...journal];
    if (req?.method === 'POST') return req.body!.targets.map((c,i) => ({
      ufw_activation:c.enable_ufw?{policies:{incoming:'DROP',outgoing:'ACCEPT',routed:'DROP'},blockers:['fixture path unavailable']}:undefined,
      id:String(i), inventory:{host_id:coLocated?'shared':c.node_id?'shared':'local',ufw_mode:c.node_id?"inactive":"absent"}, components:[], order:[], node_ids:c.node_id?['a','b']:[],
    }));
    if (path === '/updates') return {catalog:{checked_ms:pending?0:1},nodes:[
      {id:'a',name:'Берлин'},{id:'b',name:'Париж'},{id:'c',name:'Прага'},
    ]};
    if (path.endsWith('panel')) return {host_id:'local',current:'0.1.5', options:options.map(o=>({...o,immediate:true}))};
    if (path.endsWith('c')) {await slow;return {error:'SSH unavailable',options:[]}}
    return {host_id:'shared', current:'0.1.4', options:options.map(o=>({...o,installed_panel:currentPanelSupportsLower && o.immediate}))};
  });
  const router=createRouter({history:createMemoryHistory(),routes:[{path:'/:pathMatch(.*)*',component:{render:()=>null}}]});
  await router.push('/administration/updates?node_id=a');
  const app=createApp(()=>h(UpdatesPage));
  app.use(router).use(createAppI18n('ru'));
  const operationsRevision=ref(0);
  app.provide(adminContext,{json,operationsRevision,can:(p:string)=>!readOnly || p==='admin:read'} as unknown as AdminSession);
  const el=document.createElement('main');document.body.appendChild(el);
  app.mount(el);
  cleanup=()=>{finish();app.unmount();el.remove()};
  const row=(id:string)=>el.querySelector<HTMLTableRowElement>('#update-'+id)!;
  const select=(id:string)=>row(id).querySelector('select')!;
  async function pick(id:string,v:string) {select(id).value=v;select(id).dispatchEvent(new Event('change'));await nextTick()}
  if (!readOnly) await vi.waitFor(()=>expect(row('a')?.querySelector('select, a')).toBeTruthy());
  return {el,row,select,pick,finish,router,json,operationsRevision};
}
it('groups shared hosts, preserves the selected release during inspection, and previews skipped servers', async () => {
  const {el,row,select,pick,finish,json}=await mount();
  expect([...el.querySelectorAll('thead th')].map(e=>e.textContent)).toEqual(['Что обновляем','Текущая версия','Новая версия','Действие']);
  expect(row('panel').textContent).toContain('Мой VPN');
  expect(document.activeElement).toBe(row('a'));
  expect(row('a').textContent).toContain('Сначала обновите „Мой VPN“ до 0.1.7');
  expect(row('a').querySelector('button')!.disabled).toBe(true);
  await pick('a','0.1.6');expect(select('b').value).toBe('0.1.6');
  await pick('panel','0.1.6');
  expect([...select('a').options].map(o=>o.value)).toEqual(['0.1.6']);
  await pick('panel','0.1.7');expect(select('b').value).toBe('0.1.6');
  finish();await vi.waitFor(()=>expect(row('c').textContent).toContain('SSH unavailable'));
  const all=[...el.querySelectorAll('button')].find(b=>b.textContent?.includes('Обновить все'))!;
  all.click();
  await vi.waitFor(()=>expect(document.body.textContent).toContain('Не удалось обследовать: Прага'));
  expect(document.body.textContent).toContain('UFW выключен. Для текущего обновления разрешения UFW не требуются.')
  expect(document.body.textContent).toContain('UFW отсутствует. Для текущего обновления разрешения UFW не требуются.')
  expect(json).toHaveBeenCalledWith('/updates',{method:'POST',body:{panel_version:undefined,targets:[
    {node_id:null,version:'0.1.7'},{node_id:'a',version:'0.1.6'},
  ]}});
});
it('recalculates the firewall selection only for the chosen VPS and clears it on a new review',async()=>{
 const {el,finish,json,row}=await mount();
 finish();
 await vi.waitFor(()=>expect(row('c').textContent).toContain('SSH unavailable'));
 const all=[...el.querySelectorAll('button')].find(b=>b.textContent?.includes('Обновить все'))!;
 all.click();
 const boxes=()=>document.body.querySelectorAll<HTMLInputElement>('[role=dialog] input[type=checkbox]');
 await vi.waitFor(()=>expect(boxes()).toHaveLength(1));
 expect([...boxes()].every(box=>!box.checked)).toBe(true);
 expect(document.body.textContent).toContain('Для включения UFW требуется внешняя проверка SSH.');
 boxes()[0].click();
 await vi.waitFor(()=>expect(document.body.textContent).toContain('fixture path unavailable'));
 expect(json.mock.calls.at(-1)?.[1]?.body?.targets.map(t=>t.enable_ufw)).toEqual([undefined,true]);
 expect(document.body.textContent).toContain('INPUT DROP');
 const buttons=()=>[...document.body.querySelectorAll<HTMLButtonElement>('[role=dialog] button')];
 expect(buttons().at(-1)?.disabled).toBe(true);
 buttons().find(b=>b.textContent?.includes('Отмена'))!.click();
 all.click();
 await vi.waitFor(()=>expect(json.mock.calls.at(-1)?.[1]?.body?.targets.map(t=>t.enable_ufw)).toEqual([undefined,undefined]));
});
it('offers one firewall choice for a panel and agents sharing one VPS',async()=>{
 const {el,row,finish,json}=await mount(false,[],{coLocated:true});
 finish();
 await vi.waitFor(()=>expect(row('c').textContent).toContain('SSH unavailable'));
 [...el.querySelectorAll('button')].find(b=>b.textContent?.includes('Обновить все'))!.click();
 const selector='[role=dialog] input[type=checkbox]';
 await vi.waitFor(()=>expect(document.body.querySelectorAll(selector)).toHaveLength(1));
 document.body.querySelector<HTMLInputElement>(selector)!.click();
 await vi.waitFor(()=>expect(json.mock.calls.at(-1)?.[1]?.body?.targets.map(t=>[t.node_id,t.enable_ufw])).toEqual([[null,undefined],['a',true]]));
});
it.each(['Enter','click'])('returns to administration from a direct link using %s',async gesture=>{
  const {el,router}=await mount();
  const back=el.querySelector<HTMLElement>('.el-page-header__back')!;
  if (gesture==='click') back.click();
  else back.dispatchEvent(new KeyboardEvent('keydown',{key:gesture,bubbles:true}));
  await vi.waitFor(()=>expect(router.currentRoute.value.path).toBe('/administration'));
});

it('uses the installed panel ceiling when the panel is skipped', async () => {
  const {el,row,select,pick,finish,json}=await mount(true);
  expect(select('panel').value).toBe('0.1.7');
  await pick('panel','');
  expect(select('panel').selectedOptions[0]?.textContent).toBe('Не обновлять');
  finish();
  await vi.waitFor(()=>expect(row('c').textContent).toContain('SSH unavailable'));
  expect(row('a').querySelector('select')?.value).toBe('0.1.6');
  const all=[...el.querySelectorAll('button')].find(b=>b.textContent?.includes('Обновить все'))!;
  all.click();
  await vi.waitFor(()=>expect(json).toHaveBeenCalledWith('/updates',{method:'POST',body:{panel_version:undefined,targets:[{node_id:'a',version:'0.1.6'}]}}));
});
it('disables the batch when clearing the panel removes all server options', async () => {
  const {el,row,pick,finish}=await mount();
  await pick('panel','');
  finish();
  await vi.waitFor(()=>expect(row('a').textContent).toContain('Нет доступных обновлений'));
  expect(row('a').querySelector('button')).toBeNull();
  expect([...el.querySelectorAll('button')].find(b=>b.textContent?.includes('Обновить все'))?.disabled).toBe(true);
});
it('links both rows to a previously started host operation on reopen', async () => {
  const {row,json}=await mount(false,[{id:'running',node_id:'a',kind:'release.vps',state:'waiting',release_version:'0.1.6'}]);
  for(const id of ['a','b']) {
    await vi.waitFor(()=>expect(row(id).querySelector('a')?.getAttribute('href')).toBe('/nodes/operations/running'));
    expect(row(id).textContent).toContain('0.1.6');
  }
  expect(json.mock.calls.every(([,req])=>req?.method!=='POST')).toBe(true);
});

it('reinspects shared host rows when an active release drops out of the journal page', async () => {
  const journal = [{id:'running',node_id:'a',kind:'release.vps',state:'waiting'}];
  const { row, json, operationsRevision, finish } = await mount(false, journal);
  finish();
  await vi.waitFor(() => expect(row('b').querySelector('a')).toBeTruthy());
  const original = json.getMockImplementation()!;
  json.mockImplementation(async (path, req) => {
    if (path === '/updates?inspect=a' || path === '/updates?inspect=b') {
      return {host_id:'shared', current:'0.1.7', options:[]};
    }
    return original(path, req);
  });
  journal.pop();
  operationsRevision.value++;
  for (const id of ['a','b']) {
    await vi.waitFor(() => expect(row(id).cells[1].textContent).toBe('0.1.7'));
    expect(row(id).querySelector('select, button, a')).toBeNull();
  }
});

it.each([true,false])('leaves a pending catalog idle until a user action (readOnly=%s)', async readOnly => {
  vi.useFakeTimers();
  const {el,json,finish}=await mount(false,[],{readOnly,pending:true});
  finish();
  await vi.advanceTimersByTimeAsync(0);
  expect(el.textContent).toContain('Успешных проверок релизов ещё не было');
  const count = json.mock.calls.length;
  await vi.advanceTimersByTimeAsync(60000);
  expect(json.mock.calls).toHaveLength(count);
  const check = [...el.querySelectorAll('button')].find(b => b.textContent?.includes('Проверить сейчас'));
  if (readOnly) {
    expect(check).toBeUndefined();
  } else {
    check!.click();
    await vi.advanceTimersByTimeAsync(0);
    expect(json).toHaveBeenCalledWith('/updates?check=1', expect.objectContaining({method:'POST'}));
    expect(el.textContent).not.toContain('Успешных проверок релизов ещё не было');
  }
});

it('reloads changed catalog options and keeps a supported manual choice', async () => {
  vi.useFakeTimers();
  const {el,json,select,pick,finish}=await mount();
  finish();
  await pick('a','0.1.6');
  const original=json.getMockImplementation()!;
  const catalog={checked_ms:2, panel:{current:'0.1.5',available:'0.1.8'}};
  json.mockImplementation(async (path, req) => {
    if(path==='/updates') return {catalog,nodes:[{id:'a',name:'Берлин'}]};
    if(path==='/updates?inspect=panel') return {host_id:'local',current:'0.1.5',options:[{...options[0],version:'0.1.8'},...options]};
    if(path==='/updates?inspect=a') return {host_id:'shared',current:'0.1.4',options:options.map(o=>({...o,panels:['0.1.8']}))};
    return original(path,req);
  });
  const check = [...el.querySelectorAll('button')].find(b => b.textContent?.includes('Проверить сейчас'))!;
  check.click();
  await vi.advanceTimersByTimeAsync(0);
  expect(select('panel').value).toBe('0.1.8');
  expect(select('a').value).toBe('0.1.6');
  await vi.advanceTimersByTimeAsync(30000);
  expect(json.mock.calls.filter(([url])=>url==='/updates?inspect=panel')).toHaveLength(2);
});

it('reloads the saved table after a failed manual check and waits for another action', async () => {
  vi.useFakeTimers();
  const {el,json,select,finish}=await mount();
  finish();
  const original=json.getMockImplementation()!;
  json.mockImplementation(async (path, req)=>{
    if (path === '/updates?check=1') throw new Error('offline');
    return original(path,req);
  });
  const button = [...el.querySelectorAll('button')].find(b => b.textContent?.includes('Проверить сейчас'))!;
  button.click();
  await vi.advanceTimersByTimeAsync(0);
  expect(button.disabled).toBe(false);
  expect(el.textContent).toContain('Не удалось выполнить запрос');
  expect(select('panel').value).toBe('0.1.7');
  expect(json.mock.calls.filter(([path])=>path==='/updates')).toHaveLength(2);
  const count = json.mock.calls.length;
  await vi.advanceTimersByTimeAsync(60000);
  expect(json.mock.calls).toHaveLength(count);
});
