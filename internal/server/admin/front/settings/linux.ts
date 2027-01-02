export type Values = Record<string,Record<string,number|string>>;
export interface Snapshot {
  interface: string; interfaces:string[]; driver:string; kernel:string; mtu:number;
  cpus:number; max_queues:number; fixed:string[]; values:Values;
}
export interface Inspection extends Snapshot {
  pending:boolean; active?:Values; ambiguous?:boolean;
  socket:{requested:number;receive:number;send:number};
}
export function timeNs(input:string){
  const [whole,fraction='']=input.split('.');
  if(!/^\d{1,5}(\.\d{1,3})?$/.test(input))return NaN;
  const result=Number(whole)*1000+Number(fraction.padEnd(3,'0'));
  return result<=10000000?result:NaN;
}
export function vixenProfile(info:Snapshot,us:800|1500):Values|undefined{
  if(info.driver!=='virtio_net'||info.cpus!==1||info.mtu!==1500||info.kernel!=='7.0.0-44-generic')return;
  const v:Values={napi:{gro_flush_timeout:us*1000,napi_defer_hard_irqs:1},queues:{combined:1},
    offloads:{gro:'on',gso:'on','rx-gro-hw':'on','tx-udp-segmentation':'on'},coalesce:{'tx-frames':0}};
  for(const [group,fields] of Object.entries(v))for(const [key,value] of Object.entries(fields)){
    const current=info.values[group]?.[key];
    if(current===undefined||info.fixed.includes(key)&&current!==value)return;
  }
  return v;
}
export function displayValue(key:string,v:unknown){
  if(v===undefined)return '—';
  return String(key==='gro_flush_timeout'?Number(v)/1000:v);
}
export function networkPlan(s:Snapshot,draft:Values,profile?:Values){
  const changes:Values={};
  for(const [group,fields] of Object.entries(draft))for(const [key,v] of Object.entries(fields)){
    const old=s.values[group]?.[key];
    if(old===undefined||s.fixed.includes(key))continue;
    const value=typeof old==='string'?String(v):key==='gro_flush_timeout'?timeNs(String(v)):/^\d+$/.test(String(v))?Number(v):NaN;
    if(typeof value==='number'&&!Number.isSafeInteger(value))return;
    // A matching live value may still revert to a different default on boot.
    if(value!==old || profile?.[group]?.[key]!==undefined)(changes[group]??={})[key]=value;
  }
  return changes;
}
