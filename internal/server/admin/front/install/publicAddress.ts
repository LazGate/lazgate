import { domainLabel } from '@shared/domainname';
import { computed, onMounted, reactive, ref, watch, type Ref } from 'vue';
import ipaddr from 'ipaddr.js';
import { uiText } from '@shared/uiText';
import type { AdminSession } from '../session';
import type { SettingsModel } from '../settings/model';
import { automaticDomain, parseIP, type Identity, type Protocol } from './model';

export interface DDNSChoice {id:string;name:string;domain:string;subdomain:string}
export interface PublicAddress {plan_id?:string;adopt_existing?:boolean;expected_records?:{Type:string;Value:string}[];mode:'auto'|'manual'|'ddns';entry_id:string;subdomain:string;ip_mode:'dual'|'v4'|'v6';ipv4:string;ipv6:string;manual:string}
export function publicIP(value:string,family:4|6):boolean{
 if(family===4&&value.includes(':'))return false;
 const ip=parseIP(value);if(!ip||ip.kind()!==`ipv${family}`||ip.range()!=='unicast')return false;
 const blocked=['0.0.0.0/8','100.64.0.0/10','192.0.0.0/24','192.0.2.0/24','198.18.0.0/15','198.51.100.0/24','203.0.113.0/24','240.0.0.0/4','2001:db8::/32'];
 if(blocked.some(v=>{const [net,bits]=ipaddr.parseCIDR(v);return net.kind()===ip.kind()&&ip.match(net,bits)}))return false;
 return family===4||ip.match(ipaddr.parse('2000::'),3);
}
export function addressErrors(value:PublicAddress,choices:DDNSChoice[]):Record<string,string>{
 const errors:Record<string,string>={};if(value.mode!=='ddns')return errors;
 const selected=choices.find(e=>e.id===value.entry_id);
 if(!selected)errors.entry_id=uiText("DDNS: select a connection and enter a valid subdomain");
 let subdomain=""; try{subdomain=domainLabel(value.subdomain)}catch{errors.subdomain=uiText("DDNS: select a connection and enter a valid subdomain")}
 if(selected&&[subdomain,selected.subdomain,selected.domain].filter(Boolean).join('.').length>253)errors.subdomain=uiText("DDNS: the full subdomain name is too long");
 if(!['dual','v4','v6'].includes(value.ip_mode))errors.ip_mode=uiText("DDNS: select an IP version");
 if(value.ip_mode!=='v6'&&value.ipv4!=='auto'&&!publicIP(value.ipv4,4))errors.ipv4=uiText("DDNS: enter a public IPv4 address or auto");
 if(value.ip_mode!=='v4'&&value.ipv6!=='auto'&&!publicIP(value.ipv6,6))errors.ipv6=uiText("DDNS: enter a public IPv6 address or auto");
 return errors;
}
export function ddnsPayload(value:PublicAddress){
 if(value.mode!=='ddns')return undefined;
 return {...(value.adopt_existing ? {adopt_existing:true,expected_records:value.expected_records,plan_id:value.plan_id}:{}),entry_id:value.entry_id,subdomain:domainLabel(value.subdomain),ip_mode:value.ip_mode,ipv4:value.ip_mode==='v6'?'':value.ipv4,ipv6:value.ip_mode==='v4'?'':value.ipv6};
}
export function usePublicAddress(protocol:Protocol,identity:Identity,draft:Ref<SettingsModel>,session:AdminSession,signal:AbortSignal){
 const value=reactive<PublicAddress>({mode:'auto',entry_id:'',subdomain:'',ip_mode:'dual',ipv4:'auto',ipv6:'auto',manual:''});
 const choices=ref<DDNSChoice[]>([]),loadError=ref(false),loading=ref(true);
 const endpoint=computed(()=>{
  if(value.mode==='manual')return value.manual;
  if(value.mode==='auto')return protocol==='amnezia'?parseIP(identity.ssh_host)?.toString()||'':automaticDomain(identity.ssh_host).replace(/^h2\./,protocol==='shoes'?'sh2.':protocol==='masque'?'masque.':'h2.');
  const entry=choices.value.find(e=>e.id===value.entry_id);
  return entry&&value.subdomain?[value.subdomain,entry.subdomain,entry.domain].filter(Boolean).join('.'):'';
 });
 watch(endpoint,v=>{draft.value.endpoint_host=v},{immediate:true});
 async function load(){
  loading.value=true;loadError.value=false;
  try{const r=await session.json<{items:DDNSChoice[];default_id:string|null}>('/ddns',{signal});if(signal.aborted)return;choices.value=r.items;if(r.default_id&&r.items.some(e=>e.id===r.default_id)&&!value.entry_id&&value.mode==='auto'){value.entry_id=r.default_id;value.mode='ddns'}}
  catch{if(!signal.aborted)loadError.value=true}finally{loading.value=false}
 }
 onMounted(load);
 return {value,choices,endpoint,loadError,loading,load,errors:computed(()=>addressErrors(value,choices.value))};
}
