import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { createApp, h, nextTick } from 'vue';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { createAppI18n } from '@shared/i18n';
import { uiLanguage } from '@shared/uiText';
import { APIError } from '@shared/api';
import DDNSSettings from './DDNSSettings.vue';
import { generateSubdomain } from '@shared/subdomainGenerator';
vi.mock('@shared/subdomainGenerator',()=>({generateSubdomain:vi.fn()}));
beforeEach(()=>{vi.mocked(generateSubdomain).mockReset().mockResolvedValue('harbor')});

it('generates on creation, preserves manual input, and allows retry after failure',async()=>{
  vi.stubGlobal('matchMedia',()=>({matches:false,addEventListener(){},removeEventListener(){}}));
  let resolveName:(name:string)=>void=()=>{};
  vi.mocked(generateSubdomain).mockImplementationOnce(()=>new Promise(resolve=>{resolveName=resolve}));
  const json=vi.fn(async()=>({items:[],default_id:null,providers:[{id:'dynv6',name:'dynv6',domains:['dynv6.net']}]}));
  const host=document.createElement('div');document.body.append(host);const app=createApp(()=>h(DDNSSettings));app.use(createAppI18n('ru'));app.provide(adminContext,{json,can:()=>true} as unknown as AdminSession);app.mount(host);
  try {
    const add=()=>[...host.querySelectorAll<HTMLButtonElement>('button')].find(b=>b.textContent?.trim()==='Добавить DDNS')!;
    await vi.waitFor(()=>expect(add()?.disabled).toBe(false));add().click();await nextTick();
    await chooseCreation();await vi.waitFor(()=>expect(generateSubdomain).toHaveBeenCalledTimes(1));
    const input=document.querySelector<HTMLInputElement>('.el-dialog input[maxlength="63"]')!;
    input.value='mine';input.dispatchEvent(new Event('input',{bubbles:true}));await nextTick();resolveName('late');await nextTick();await nextTick();expect(input.value).toBe('mine');
    const button=()=>document.querySelector<HTMLButtonElement>('button[aria-label="Перегенерировать поддомен"]')!;
    vi.mocked(generateSubdomain).mockRejectedValueOnce(new Error('network'));button().click();
    await vi.waitFor(()=>expect(document.querySelector('.el-dialog')?.textContent).toContain('Не удалось сгенерировать поддомен'));
    expect(input.value).toBe('mine');button().click();await vi.waitFor(()=>expect(input.value).toBe('harbor'));
    expect(document.querySelector('.el-dialog')?.textContent).not.toContain('Не удалось сгенерировать поддомен');
  } finally {app.unmount();host.remove()}
});

afterEach(()=>{uiLanguage.value='ru';vi.unstubAllGlobals()});
it('adds, validates, translates and edits DDNS without receiving a token',async()=>{
  vi.stubGlobal('matchMedia',()=>({matches:false,addEventListener(){},removeEventListener(){}}));
  const entries:{id:string;name:string;provider:string;domain:string;subdomain:string;checked_ms:number}[]=[];
  let fail=false;
  const json=vi.fn(async(path:string,options?:{method?:string;body?:Record<string,string>})=>{
    if(options?.method==='POST'&&path==='/ddns'){
      if(fail)throw new APIError(400,'','DDNS: токен недействителен или не даёт доступа к зоне');
      const body=options.body!;entries.push({id:'id-1',name:body.name!,provider:body.provider!,domain:body.domain!,subdomain:body.subdomain!,checked_ms:Date.now()});return entries[0];
    }
    if(options?.method==='PUT')return {status:'ok'};
    return {items:[...entries],default_id:null,providers:[{id:'dynv6',name:'dynv6',domains:['dynv6.net','v6.rocks']}]};
  });
  const host=document.createElement('div');document.body.append(host);
  const i18n=createAppI18n('ru');const app=createApp(()=>h(DDNSSettings));app.use(i18n);app.provide(adminContext,{json,can:()=>true} as unknown as AdminSession);app.mount(host);
  const button=(label:string,root:ParentNode=document)=>[...root.querySelectorAll<HTMLButtonElement>('button')].find(b=>b.textContent?.trim()===label)!;
  const input=async(el:HTMLInputElement,value:string)=>{el.value=value;el.dispatchEvent(new Event('input',{bubbles:true}));await nextTick()};
  try{
    await vi.waitFor(()=>expect(button('Добавить DDNS')?.disabled).toBe(false));
    button('Добавить DDNS').click();await nextTick();
    await vi.waitFor(()=>expect(document.querySelector('.el-dialog input')).toBeTruthy());
    await chooseCreation();let dialog=document.querySelector('.el-dialog')!;
    button('Подключить',dialog).click();await vi.waitFor(()=>expect(dialog.textContent).toContain('Введите название'));
    expect(json.mock.calls.filter(c=>c[1]?.method==='POST')).toHaveLength(0);
    await input(dialog.querySelectorAll<HTMLInputElement>('.el-input__inner')[0]!,'Primary');
    await input(dialog.querySelector<HTMLInputElement>('input[maxlength="63"]')!,'mine');
    await input(dialog.querySelector<HTMLInputElement>('input[type="password"]')!,'test-secret');
    fail=true;button('Подключить',dialog).click();await vi.waitFor(()=>expect(dialog.textContent).toContain('токен недействителен'));
    fail=false;button('Подключить',dialog).click();await vi.waitFor(()=>expect(entries).toHaveLength(1));
    await vi.waitFor(()=>expect(host.textContent).toContain('mine.dynv6.net'));
    await new Promise(r=>setTimeout(r,400));
    host.querySelector<HTMLButtonElement>('button[aria-label="Редактировать"]')!.click();await nextTick();
    await vi.waitFor(()=>expect(document.querySelector('input[type="password"]')).toBeTruthy());
    dialog=document.querySelector('.el-dialog')!;
    expect(dialog.querySelector<HTMLInputElement>('input[type="password"]')!.value).toBe('');
    expect(dialog.querySelector<HTMLInputElement>('input[maxlength="63"]')!.disabled).toBe(true);
    i18n.global.locale.value='en';await nextTick();
    expect(dialog.textContent).toContain('Edit DDNS');expect(dialog.textContent).not.toMatch(/[А-Яа-яЁё]/);
    button('Save',dialog).click();await vi.waitFor(()=>expect(json.mock.calls.some(c=>c[0]==='/ddns/id-1'&&c[1]?.body?.token==='')).toBe(true));
  }finally{app.unmount();host.remove()}
});

it('does not load or mutate automatically after the initial request',async()=>{
  const json=vi.fn(async()=>({items:[],default_id:null,providers:[]}));
  const host=document.createElement('div');document.body.append(host);const app=createApp(()=>h(DDNSSettings));app.use(createAppI18n('ru'));app.provide(adminContext,{json,can:()=>false} as unknown as AdminSession);app.mount(host);
  try{await vi.waitFor(()=>expect(host.querySelector('.el-select__wrapper')?.classList.contains('is-disabled')).toBe(true));expect(json).toHaveBeenCalledTimes(1);expect(host.textContent).not.toContain('Добавить DDNS')}finally{app.unmount();host.remove()}
});

it('loads registered domains with a token and clears stale choices when the token changes',async()=>{
  vi.stubGlobal('matchMedia',()=>({matches:false,addEventListener(){},removeEventListener(){}}));
  let resolveDomains:(value:unknown)=>void=()=>{};
  const json=vi.fn(async(path:string)=>path==='/ddns/domains'?new Promise(resolve=>{resolveDomains=resolve}):({items:[],default_id:null,providers:[
    {id:'dynv6',name:'dynv6',domains:['dynv6.net']},
    {id:'cloudflare',name:'Cloudflare',domains:[],existing_domain:true},
    {id:'timeweb',name:'Timeweb Cloud',domains:[],existing_domain:true},
    {id:'desec',name:'deSEC (dedyn.io)',domains:['dedyn.io']},
  ]}));
  const host=document.createElement('div');document.body.append(host);const app=createApp(()=>h(DDNSSettings));app.use(createAppI18n('en'));app.provide(adminContext,{json,can:()=>true} as unknown as AdminSession);app.mount(host);
  const btn=(name:string)=>[...document.querySelectorAll<HTMLButtonElement>('button')].find(b=>b.textContent?.trim()===name)!;
  const fill=async(el:HTMLInputElement,value:string)=>{el.value=value;el.dispatchEvent(new Event('input',{bubbles:true}));await nextTick()};
  try{
    await vi.waitFor(()=>expect(btn('Add DDNS')?.disabled).toBe(false));btn('Add DDNS').click();await nextTick();
    await vi.waitFor(()=>expect(document.querySelector('.el-dialog .el-select__wrapper')).toBeTruthy());
    (document.querySelector('.el-dialog .el-select__wrapper') as HTMLElement).click();await nextTick();
    const option=[...document.querySelectorAll<HTMLElement>('.el-select-dropdown__item')].find(o=>o.textContent==='Cloudflare')!;option.click();await nextTick();
    await vi.waitFor(()=>expect(document.body.textContent).toContain('Registered domain'));
    const token=document.querySelector<HTMLInputElement>('.el-dialog input[type="password"]')!;
    await fill(token,'first-token');btn('Load domains').click();await vi.waitFor(()=>expect(json.mock.calls.some(c=>c[0]==='/ddns/domains')).toBe(true));
    await fill(token,'second-token');resolveDomains({domains:['stale.example']});await nextTick();await nextTick();
    expect(document.body.textContent).not.toContain('stale.example');
    btn('Load domains').click();await vi.waitFor(()=>expect(json.mock.calls.filter(c=>c[0]==='/ddns/domains')).toHaveLength(2));resolveDomains({domains:['my.example']});
    await vi.waitFor(()=>expect(document.body.textContent).toContain('my.example'));
    expect(document.querySelector('.el-dialog')!.textContent).not.toMatch(/[А-Яа-яЁё]/);
  }finally{app.unmount();host.remove()}
});

async function chooseCreation(){
 (document.querySelector('[data-testid="ddns-mode"] .el-select__wrapper') as HTMLElement).click();await nextTick();
 const option=[...document.querySelectorAll<HTMLElement>('.el-select-dropdown__item')].find(o=>o.textContent?.includes('Создать новую зону')||o.textContent?.includes('Create a new zone'))!;option.click();await nextTick();
}

it('connects a manually entered existing zone when listing is denied and ignores old-token responses',async()=>{
 vi.stubGlobal('matchMedia',()=>({matches:false,addEventListener(){},removeEventListener(){}}));
 let resolve:(value:unknown)=>void=()=>{};let listCalls=0;let saved:Record<string,string>|undefined;
 const json=vi.fn(async(path:string,options?:{method?:string;body?:Record<string,string>})=>{
  if(path==='/ddns/zones'){listCalls++;if(listCalls===1)return new Promise(r=>{resolve=r});throw new APIError(400,'','DDNS: HTTP 403: list denied')}
  if(path==='/ddns'&&options?.method==='POST'){saved=options.body;return {}}
  return {items:[],default_id:null,providers:[{id:'dynv6',name:'dynv6',domains:['dynv6.net']}]};
 });
 const host=document.createElement('div');document.body.append(host);const app=createApp(()=>h(DDNSSettings));app.use(createAppI18n('en'));app.provide(adminContext,{json,can:()=>true} as unknown as AdminSession);app.mount(host);
 const button=(name:string)=>[...document.querySelectorAll<HTMLButtonElement>('button')].find(b=>b.textContent?.trim()===name)!;
 const fill=async(el:HTMLInputElement,value:string)=>{el.value=value;el.dispatchEvent(new Event('input',{bubbles:true}));await nextTick()};
 try{
  await vi.waitFor(()=>expect(button('Add DDNS')?.disabled).toBe(false));button('Add DDNS').click();await nextTick();
  const dialog=document.querySelector('.el-dialog')!;const token=dialog.querySelector<HTMLInputElement>('input[type="password"]')!;
  expect(generateSubdomain).not.toHaveBeenCalled();await fill(token,'fixture-first');button('Load existing zones').click();await nextTick();
  await fill(token,'fixture-second');resolve({zones:['stale.example']});await nextTick();await nextTick();expect(document.body.textContent).not.toContain('stale.example');
  button('Load existing zones').click();await vi.waitFor(()=>expect(dialog.textContent).toContain('list denied'));
  await fill(dialog.querySelector<HTMLInputElement>('input[maxlength="80"]')!,'Existing');
  await fill(dialog.querySelector<HTMLInputElement>('input[placeholder="Enter the zone manually if listing is unavailable"]')!,'owned.example');
  button('Connect').click();await vi.waitFor(()=>expect(saved).toMatchObject({domain:'owned.example',subdomain:'',token:'fixture-second'}));
 }finally{app.unmount();host.remove()}
});
