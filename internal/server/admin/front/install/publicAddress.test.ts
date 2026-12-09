import { afterEach, expect, it, vi } from 'vitest';
import { createApp, h, nextTick, reactive } from 'vue';
import { createAppI18n } from '@shared/i18n';
import { uiLanguage } from '@shared/uiText';
import { uiText } from '@shared/uiText';
import { APIError } from '@shared/api';
import { addressErrors, ddnsPayload, publicIP, type PublicAddress } from './publicAddress';
import PublicAddressFields from './PublicAddressFields.vue';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { generateSubdomain } from '@shared/subdomainGenerator';
vi.mock('@shared/subdomainGenerator',()=>({generateSubdomain:vi.fn(async()=> 'silver-comet')}));
afterEach(()=>{uiLanguage.value='ru';vi.unstubAllGlobals()});
const choices=[{id:'id',name:'Primary',domain:'example.com',subdomain:'harbor'}];
it('offers DDNS only when configured entries exist',async()=>{
 vi.stubGlobal('matchMedia',()=>({matches:false,addEventListener(){},removeEventListener(){}}));
 const d=reactive(draft());d.mode='auto';
 const entries=reactive<typeof choices>([]);
 const host=document.createElement('div');document.body.append(host);
 const app=createApp(()=>h(PublicAddressFields,{model:d,choices:entries,endpoint:'8.8.8.8',errors:{},loading:false,loadError:false}));
 app.use(createAppI18n('en'));app.mount(host);
 try{
  await nextTick();
  expect(Array.from(document.body.querySelectorAll('[role="option"]')).some(el=>el.textContent==='DDNS')).toBe(false);
  entries.push(...choices);await nextTick();
  expect(Array.from(document.body.querySelectorAll('[role="option"]')).some(el=>el.textContent==='DDNS')).toBe(true);
  entries.splice(0);await nextTick();
  expect(Array.from(document.body.querySelectorAll('[role="option"]')).some(el=>el.textContent==='DDNS')).toBe(false);
 }finally{app.unmount();host.remove()}
});
function draft():PublicAddress{return {mode:'ddns',entry_id:'id',subdomain:'silver-comet',ip_mode:'dual',ipv4:'auto',ipv6:'auto',manual:''}}
it('validates selected families and excludes hidden addresses from the request',()=>{
 const d=draft();expect(addressErrors(d,choices)).toEqual({});
 d.ipv6='';expect(addressErrors(d,choices).ipv6).toBeTruthy();d.ip_mode='v4';expect(addressErrors(d,choices)).toEqual({});
 expect(ddnsPayload(d)).toMatchObject({ipv4:'auto',ipv6:'',ip_mode:'v4'});
 d.mode='manual';expect(ddnsPayload(d)).toBeUndefined();
});
it('accepts public IPv4 and IPv6 but rejects wrong families and non-public ranges',()=>{
 expect(publicIP('8.8.8.8',4)).toBe(true);expect(publicIP('2001:4860::1',6)).toBe(true);
 for(const value of ['10.0.0.1','127.0.0.1','100.64.0.1','192.0.2.1','555.1.2.3','::ffff:8.8.8.8'])expect(publicIP(value,4)).toBe(false);
 for(const value of ['::1','fc00::1','fe80::1','2001:db8::1','8.8.8.8'])expect(publicIP(value,6)).toBe(false);
});
it('shows generated name and localized auto values without overwriting manual input',async()=>{
 vi.stubGlobal('matchMedia',()=>({matches:false,addEventListener(){},removeEventListener(){}}));
 const d=reactive(draft());d.subdomain='';
 const host=document.createElement('div');document.body.append(host);
 const i18n=createAppI18n('en');const app=createApp(()=>h(PublicAddressFields,{model:d,choices,endpoint:d.subdomain+'.harbor.example.com',errors:{},loading:false,loadError:false}));app.use(i18n);app.mount(host);
 try{
  await vi.waitFor(()=>expect(d.subdomain).toBe('silver-comet'));expect(generateSubdomain).toHaveBeenCalledWith(2,expect.any(AbortSignal));
  expect(host.textContent).not.toMatch(/[А-Яа-яЁё]/);
  const v4=host.querySelector<HTMLInputElement>('input[aria-label="IPv4"]')!;expect(v4.value).toBe(uiText("Automatic"));
  v4.value='1';v4.dispatchEvent(new Event('input',{bubbles:true}));await nextTick();expect(d.ipv4).toBe('1');expect(host.querySelector('input[aria-label="IPv4"]')).toBe(v4);
  v4.value='555';v4.dispatchEvent(new Event('input',{bubbles:true}));await nextTick();expect(d.ipv4).toBe('1');
  v4.value='auto';v4.dispatchEvent(new Event('input',{bubbles:true}));await nextTick();expect(d.ipv4).toBe('auto');
  i18n.global.locale.value='ru';await nextTick();expect(v4.value).toBe('Автоматически');
  d.ip_mode='v4';await nextTick();expect(host.querySelector('input[aria-label="IPv6"]')).toBeNull();
 }finally{app.unmount();host.remove()}
});

it('discards late plan responses after parameter changes and clears confirmation',async()=>{
 vi.stubGlobal('matchMedia',()=>({matches:false,addEventListener(){},removeEventListener(){}}));
 let resolve:(value:unknown)=>void=()=>{};
 const json=vi.fn(()=>new Promise(r=>{resolve=r}));
 const d=reactive(draft());d.ipv4='8.8.8.8';d.ip_mode='v4';d.ipv6='';
 const host=document.createElement('div');document.body.append(host);
 const app=createApp(()=>h(PublicAddressFields,{model:d,choices,endpoint:'vpn.example',errors:{},loading:false,loadError:false}));
 app.use(createAppI18n('en'));app.provide(adminContext,{json} as unknown as AdminSession);app.mount(host);
 const inspect=()=>[...host.querySelectorAll<HTMLButtonElement>('button')].find(b=>b.textContent?.includes('Inspect existing DNS records'))!;
 const result={plan:{id:'plan-1',name:'vpn.example',initial:[{Type:'A',Value:'1.1.1.1'}],desired:[{Type:'A',Value:'8.8.8.8'}],actions:[],preserved_types:[]},resolved:{ipv4:'8.8.8.8',ipv6:''}};
 try{
  inspect().click();await nextTick();d.subdomain='different';await nextTick();resolve(result);await nextTick();await nextTick();expect(d.plan_id).toBeUndefined();expect(host.textContent).not.toContain('1.1.1.1');
  inspect().click();await nextTick();resolve(result);await vi.waitFor(()=>expect(d.plan_id).toBe('plan-1'));
  d.adopt_existing=true;d.ipv4='9.9.9.9';await nextTick();expect(d.plan_id).toBeUndefined();expect(d.adopt_existing).toBe(false);
 }finally{app.unmount();host.remove()}
});

it('waits for SSH trust before inspecting automatic addresses and shows the error ID', async () => {
 vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
 let confirm: (trusted: boolean) => void = () => {};
 const ensureSshTrust = vi.fn(() => new Promise<boolean>(resolve => { confirm = resolve }));
 const json = vi.fn(async () => { throw new APIError(502, 'err_test', 'Could not connect to the server over SSH. Check the IP address, port and credentials.') });
 const model = reactive(draft());
 const identity = { node_name: 'vpn', region: '', ssh_host: '192.0.2.10', ssh_port: 22, bootstrap_user: 'root', bootstrap_password: 'fixture' };
 const host = document.createElement('div');
 document.body.append(host);
 const app = createApp(() => h(PublicAddressFields, { model, identity, ensureSshTrust, choices, endpoint: 'vpn.example', errors: {}, loading: false, loadError: false }));
 app.use(createAppI18n('en'));
 app.provide(adminContext, { json } as unknown as AdminSession);
 app.mount(host);
 const inspect = () => [...host.querySelectorAll('button')].find(button => button.textContent?.includes('Inspect existing DNS records'))!.click();
 try {
  inspect();
  expect(ensureSshTrust).toHaveBeenCalledWith({ host: identity.ssh_host, port: identity.ssh_port });
  expect(json).not.toHaveBeenCalled();
  confirm(false);
  await Promise.resolve();
  await nextTick();
  expect(json).not.toHaveBeenCalled();
  inspect();
  confirm(true);
  await vi.waitFor(() => expect(host.textContent).toContain('Error ID: err_test'));
  expect(json).toHaveBeenCalledTimes(1);
 } finally {
  app.unmount();
  host.remove();
 }
});
