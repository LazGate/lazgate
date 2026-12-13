import {describe,expect,it} from 'vitest';
import {changedPrivatePaths, configurationRows, reviewValues} from './configuration';
describe('configuration review',()=>{
 it('uses the frozen defaults and preserves empty lists and false',()=>{
  const requested={endpoint_port:8443,settings:{blocked_countries:[],disableUDP:false}};
  const rows=configurationRows({version:1,kind:'hysteria2.install',name:'test',requested,defaults:{...requested,endpoint_port:443}});
  expect(rows.filter(row=>row.changed).map(row=>row.path)).toEqual(['endpoint_port']);
  expect(rows.find(row=>row.path.endsWith('blocked_countries'))?.value).toEqual([]);
 });
 it('shows a return to default, a nested edit and a removed item',()=>{
  const rows=configurationRows({version:1,kind:'hysteria2.update',name:'test',before:{endpoint_port:8443,mtu:1401,settings:{quic:{timeout:5},list:['a','b']}},requested:{endpoint_port:443,mtu:1401,settings:{quic:{timeout:4},list:['a']}}});
  expect(rows.filter(r=>r.changed).map(r=>r.path)).toEqual(['endpoint_port','settings.quic.timeout','settings.list']);
  expect(rows.find(r=>r.path==='mtu')?.changed).toBe(false);
 });
 it('discards unlisted properties and masks URL, password and header values',()=>{
  const raw={bootstrap_password:'canary',settings:{obfs:{password:'canary'},masquerade:{headers:{Authorization:'canary'},url:'https://host/canary'},outbounds:[{password:'canary',unknown:'canary'}]}};
  const safe=reviewValues('hysteria2',raw);
  expect(JSON.stringify(safe)).not.toContain('canary');
  expect(safe.settings.outbounds).toEqual([{password:true}]);
 });
});

it('renders a selected installation port once and leaves the remaining parameters collapsed', async()=>{
 const { createApp,h }=await import('vue');
 const {default:ConfigurationView}=await import('./ConfigurationView.vue');
 const host=document.createElement('div');
 const app=createApp(()=>h(ConfigurationView,{view:{version:1,kind:'hysteria2.install',name:'original',
  requested:{ssh_host:'192.0.2.1',ssh_port:22,endpoint_port:8443,settings:{listen_port:8443,speedTest:false}},
  defaults:{ssh_port:22,endpoint_port:443,settings:{listen_port:443,speedTest:false}}}}));
 app.mount(host);
 try {
  expect(host.querySelector('h3')?.textContent).toContain('original');
  const rest=host.querySelector('details')!;
  expect(rest.open).toBe(false);
  expect(rest.textContent).not.toContain('8443');
  expect(host.textContent?.match(/8443/g)).toHaveLength(1);
  expect(host.textContent).not.toContain('443 →');
 } finally {app.unmount()}
});

it('marks replaced masked fields as changed without exposing either value',()=>{
  const keys=['i1','i2','i3','i4','i5'];
  const awg=(value:string)=>Object.fromEntries(keys.map(key=>[key,value]));
  const hy=(content:string)=>({settings:{masquerade:{content,url:'unchanged-private'}}});
  for (const [protocol,before,after,expected] of [
    ['amneziawg',awg('old-private'),awg('new-private'),keys],
    ['hysteria2',hy('old-private'),hy('new-private'),['settings.masquerade.content']],
  ] as const) {
    const changed_private=changedPrivatePaths(protocol,before,after);
    expect(changed_private).toEqual(expected);
    expect(changedPrivatePaths(protocol,before,before)).toEqual([]);
    const rows=configurationRows({version:1,kind:protocol+'.update',name:'test',before:reviewValues(protocol,before),requested:reviewValues(protocol,after),changed_private});
    expect(rows.filter(r=>r.changed).map(r=>r.path)).toEqual(expected);
    expect(JSON.stringify(rows)).not.toContain('-private');
  }
});

it.each([false,true])('shows release version changes and only requested UFW activation (%s)', async activate => {
 const {createApp,h}=await import('vue');
 const {default:ConfigurationView}=await import('./ConfigurationView.vue');
 const host=document.createElement('div');
 const app=createApp(()=>h(ConfigurationView,{view:{version:1,kind:'release.lazgate',name:'Panel',
   requested:{activate_ufw:activate,architecture:'amd64',components:[{component:'lazgate',from:'v1',target:'v2'}]}}}));
 app.mount(host);
 try {
   expect(host.querySelector('.configuration > div')?.textContent).toContain('v1 → v2');
   expect(host.querySelector('.configuration > div')?.textContent).not.toContain('amd64');
   expect(host.querySelector('details')?.textContent).toContain('amd64');
   expect((host.textContent ?? '').includes('UFW')).toBe(activate);
 } finally {app.unmount()}
});

it('matches records by id and treats a primitive list as one parameter',()=>{
 const rows=configurationRows({version:1,name:'',kind:'test.update',
   before:{servers:[{id:'a',name:'A'},{id:'b',name:'B'}],countries:[]},
   requested:{servers:[{id:'b',name:'B'}],countries:['DE']}});
 expect(rows.filter(r=>r.changed).map(r=>r.path).sort()).toEqual(['countries','servers.a.id','servers.a.name']);
});
