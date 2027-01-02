import { domain, ip, fieldError, randomSecret, type Field, type Section, type SettingsModel } from './model';
import ipaddr from 'ipaddr.js';
import { uiText } from '@shared/uiText';

const number = (path: string, label: string, min: number, max: number): Field => ({path:'settings.'+path,label,min,max,type:'number',required:true});
const toggle = (path:string,label:string):Field => ({path,label,type:'boolean'});
const select = (path:string,label:string,choices:string[]):Field => ({path:'settings.'+path,label,type:'select',options:choices.map(value=>({value,label:value})),required:true});
const web = (model:SettingsModel)=>model.web_enabled;
const manual = (model:SettingsModel)=>web(model)&&model.settings.masquerade.mode==='manual';
const windows = ['quic_send_window','quic_receive_window','quic_stream_window'];
const override = (scope:string,key:string,min:number,max:number):Field => ({
  path:'settings.'+scope+'.'+key,label:key,min,max,type:'number'
});
export const shoesSections:Section[]=[
  {id:'main',title:'General settings',fields:[
    {path:'endpoint_host',label:'Public address',required:true},
    {path:'endpoint_port',label:'UDP port',required:true,type:'number',min:1,max:65535},
    toggle('settings.udp_enabled','UDP'),toggle('settings.speed_test','Speed Test'),
    {...toggle('settings.sniff','TCP hostname inspection'),description:'Only TCP hostnames are inspected. UDP and HTTP/3 are unaffected.'},
    toggle('obfs_enabled','Salamander'),
    {path:'settings.salamander',label:'Salamander password',description:'Leave empty to keep the current password.',type:'password',when:m=>m.obfs_enabled}
  ]},
  {id:'web',title:'Masquerade',fields:[
    toggle('web_enabled','Enable web responses'),
    {...select('masquerade.mode','Web listeners',['auto','http3','manual']),when:web},
    {path:'settings.masquerade.listen_http',label:'HTTP',when:manual},
    {path:'settings.masquerade.listen_https',label:'HTTPS',when:manual},
    {...toggle('settings.masquerade.force_https','Redirect HTTP to HTTPS'),when:manual},
    {...toggle('settings.masquerade.html','HTML'),when:web},
    {...number('masquerade.status','HTTP status',200,599),when:web},
    {path:'settings.masquerade.content',label:'Response body',type:'textarea',when:web},
    {path:'web_headers',label:'Response headers (JSON)',type:'textarea',when:web}
  ]},
  {id:'performance',title:'Performance',fields:[
    number('workers','Workers',0,32768),number('endpoints','QUIC endpoints',0,32768),
    select('algorithm','QUIC congestion control',['abcgh','bbr','cubic']),
    select('stream_policy','Stream policy',['adaptive','standard','grants']),
    toggle('settings.path_mtu_discovery','Path MTU discovery'),
    number('max_udp_payload','Maximum UDP payload, bytes',1200,1472),
    number('udp_idle_seconds','UDP idle timeout, seconds',2,600),
    number('datagram_tx_queue','UDP TX queue',1200,67108864),
    number('datagram_rx_queue','UDP RX queue',1200,67108864)
  ]},
  {id:'global',title:'Global limits',fields:[
    ...windows.map((k,i)=>override('global',k,i===2?16384:65536,67108864)),
    ...['max_connections','max_connections_per_ip','max_streams','max_udp_destinations','quic_memory_bytes'].map(k=>override('global',k,1,Number.MAX_SAFE_INTEGER)),
    override('global','max_streams_per_connection',1,65535),
    override('global','quic_socket_buffer',65536,16777216),
    override('global','quic_dns_memory_bytes',1048576,1073741824),
    override('global','hy2_fragment_ttl_ms',1,60000),
    {...override('global','hy2_quic_idle_seconds',1,4294967295),label:'QUIC idle timeout, seconds',description:'The transport default is 30 seconds.'}
  ]},
  {id:'routing',title:'Routing',fields:[
    {path:'settings.acl_yaml',label:'Inline ACL rules (YAML)',type:'textarea',when:d=>!d.acl_set||d.fragments_loaded},
    {path:'settings.outbound_yaml',label:'Outbound groups (YAML)',type:'textarea',when:d=>!d.outbound_set||d.fragments_loaded}
  ]},
  {id:'dns',title:'DNS',fields:[
    {path:'dns_json',label:'DNS upstreams (JSON)',type:'textarea',description:'An empty list uses the system resolver with a 60-second cache.'}
  ]},
  {id:'client',title:'Cascade client',fields:[
    ...windows.map((k,i)=>override('client',k,i===2?16384:65536,67108864)),
    override('client','datagram_tx_queue',1452,67108864),
    override('client','datagram_rx_queue',1452,67108864)
  ]},
  {id:'advanced',title:'Advanced',fields:[select('log_level','Log level',['off','error','warn','info','debug','trace'])]},
  {id:'windows',title:'Hysteria2 overrides',fields:windows.map((k,i)=>override('windows',k,i===2?16384:65536,67108864))}
];
export function shoesDraft(raw?:SettingsModel):SettingsModel {
  const d=raw?JSON.parse(JSON.stringify(raw)):{endpoint_host:'',endpoint_port:443,obfs_enabled:true,outgoing_ipv6:'auto',settings:{
    salamander:randomSecret(),workers:0,endpoints:0,algorithm:'abcgh',stream_policy:'adaptive',speed_test:true,udp_enabled:true,
    udp_idle_seconds:60,path_mtu_discovery:true,max_udp_payload:1452,datagram_tx_queue:1048576,datagram_rx_queue:262144,sniff:false
  }};
  d.settings.log_level??='error';
  d.web_enabled=!!d.settings.masquerade;
  d.settings.masquerade??={mode:'auto',html:false,status:200,content:''};
  d.web_headers=JSON.stringify(d.settings.masquerade.headers??{},null,2);
  d.dns_json=JSON.stringify(d.settings.dns??[],null,2);
  d.settings.client??={};d.settings.global??={};d.settings.windows??={};
  return d;
}
export function shoesPayload(d:SettingsModel):SettingsModel{
  const {config_version_ms,endpoint_host,endpoint_port,network,obfs_enabled}=d;
  const settings=JSON.parse(JSON.stringify(d.settings));
  settings.port=endpoint_port;
  settings.dns=JSON.parse(d.dns_json||'[]');
  if(d.acl_set&&!d.fragments_loaded)delete settings.acl_yaml;
  if(d.outbound_set&&!d.fragments_loaded)delete settings.outbound_yaml;
  if(!obfs_enabled)delete settings.salamander;
  if(!d.web_enabled)delete settings.masquerade;
  else {
    settings.masquerade.headers=JSON.parse(d.web_headers||'{}');
    if(settings.masquerade.mode!=='manual'){
      delete settings.masquerade.listen_http;delete settings.masquerade.listen_https;delete settings.masquerade.force_https;
    }
  }
  for(const scope of ['global','windows','client']) for(const k of Object.keys(settings[scope])) if(settings[scope][k]==null)delete settings[scope][k];
  return {config_version_ms,endpoint_host,endpoint_port,network,obfs_enabled,settings};
}
function dnsURL(raw:string,bootstrap=false){
  if(raw==='system')return true;
  if(!/^(udp|tcp|tls|https):\/\//.test(raw)||/[\s?#@]/.test(raw))return false;
  const url=new URL(raw);
  if(!url.hostname||url.port==='0'||raw.endsWith(':'))return false;
  if(url.protocol!=='https:'&&url.pathname)return false;
  const host=url.hostname.replace(/^\[|\]$/g,'');
  return ip(host)||(!bootstrap&&domain(host));
}

function validDNS(v:SettingsModel){
  if(!v||typeof v.url!=='string'||!dnsURL(v.url))return false;
  if(v.url==='system')return !v.ip_strategy&&!v.server_name&&!v.bootstrap_url&&v.attempts==null&&v.connect_timeout_secs==null;
  if(v.native_cache_secs!=null)return false;
  if(v.server_name&&(!/^(tls|https):/.test(v.url)||!domain(v.server_name)))return false;
  return !v.bootstrap_url||dnsURL(v.bootstrap_url,true);
}

function webBind(value:string){
  const match=/^(?:\[([^\]]+)\]|([^:]+)):(\d+)$/.exec(value);
  if(!match)return;
  const host=match[1]??match[2]!,port=Number(match[3]);
  if(!ip(host,match[1]?'ipv6':'ipv4')||port<1||port>65535)return;
  const address=ipaddr.parse(host);
  if(address.range()==='ipv4Mapped')return;
  return {port,host:address.toString(),family:address.kind(),range:address.range()};
}

function validateWebBinds(web:SettingsModel,errors:Record<string,string>){
  const http='settings.masquerade.listen_http',https='settings.masquerade.listen_https';
  const a=webBind(web.listen_http||''),b=webBind(web.listen_https||'');
  if(!web.listen_http&&!web.listen_https)errors[http]=uiText('This field is required');
  if(web.listen_http&&!a)errors[http]=uiText('Invalid address');
  if(web.listen_https&&!b)errors[https]=uiText('Invalid address');
  if(web.force_https&&(!a||!b))errors[!a?http:https]=uiText('Redirecting requires both HTTP and HTTPS listeners.');
  if(a?.port===80&&a.range==='loopback')errors[http]=uiText('HTTP-01 requires a reachable HTTP listener on TCP 80.');
  if(b?.port===80)errors[https]=uiText('TCP 80 is reserved for HTTP-01.');
  if(a&&b&&a.port===b.port&&(a.host===b.host||
    a.range==='unspecified'&&(a.family==='ipv6'||b.family==='ipv4')||
    b.range==='unspecified'&&(b.family==='ipv6'||a.family==='ipv4'))){
    errors[https]=uiText('HTTP and HTTPS listeners overlap.');
  }
}

export function shoesErrors(d:SettingsModel):Record<string,string>{
  const errors:Record<string,string>={};
  for(const {fields} of shoesSections) for(const f of fields){
    if(f.when&&!f.when(d))continue;
    if(!f.required&&f.type==='number'&&f.path.split('.').reduce((v,k)=>v?.[k],d)==null) continue;
    if(f.type==='number'&&Number.isNaN(f.path.split('.').reduce((v,k)=>v?.[k],d))){errors[f.path]=uiText('Enter a whole number of bytes');continue}
    const err=fieldError(f,d);if(err)errors[f.path]=err;
  }
  if(!domain(d.endpoint_host)&&!d.network?.ddns)errors.endpoint_host=uiText('Invalid address');
  try {
    const list=JSON.parse(d.dns_json||'[]');
    if(!Array.isArray(list)||!list.every(validDNS))throw Error();
  } catch { errors.dns_json=uiText('Use system or a valid UDP, TCP, TLS or HTTPS resolver URL.') }
  const s=d.settings;
  if(d.obfs_enabled){
    if((s.salamander||!d.obfs_password_set)&&new TextEncoder().encode(s.salamander||'').length<4)errors['settings.salamander']=uiText('Use at least four UTF-8 bytes');
    if(s.max_udp_payload<1208)errors['settings.max_udp_payload']=uiText('Salamander requires at least 1208 bytes');
  }
  if(d.web_enabled){
    try{
      const h=JSON.parse(d.web_headers||'{}');
      if(!h||typeof h!=='object'||Array.isArray(h)||Object.values(h).some(v=>typeof v!=='string'))throw Error();
    }catch{errors.web_headers=uiText('Use a JSON object with string values')}
    if(manual(d))validateWebBinds(s.masquerade,errors);
  }
  return errors;
}
