import {expect, it} from 'vitest';
import {networkPlan,timeNs,vixenProfile,type Snapshot} from './linux';
const info:Snapshot={interface:'ens3',interfaces:['ens3'],kernel:'7.0.0-44-generic',driver:'virtio_net',cpus:1,mtu:1500,max_queues:2,fixed:[],values:{napi:{gro_flush_timeout:0,napi_defer_hard_irqs:0},queues:{combined:1},offloads:{gro:'on',gso:'on','rx-gro-hw':'on','tx-udp-segmentation':'on'},coalesce:{'tx-frames':1}}};
it('converts microseconds exactly to kernel nanoseconds',()=>{
  expect(timeNs('800.001')).toBe(800001);
  for(const s of ['1.1111','-1','1e3',''])expect(timeNs(s)).toBeNaN();
  expect(networkPlan(info,{napi:{gro_flush_timeout:'1500'}})).toEqual({napi:{gro_flush_timeout:1500000}});
});
it('only suggests complete profiles on compatible hosts',()=>{
  expect(vixenProfile(info,1500)?.napi?.gro_flush_timeout).toBe(1500000);
  for(const diff of [{cpus:2},{mtu:1400},{driver:'ixgbe'},{values:{}},{fixed:['tx-frames']}]){
    expect(vixenProfile({...info,...diff},800)).toBeUndefined();
  }
});
it('persists the selected profile even when live settings already match',()=>{
  const profile=vixenProfile(info,800)!;
  const live={...info,values:{...profile,affinity:{'rx-0/rps_cpus':'0'}}};
  const draft={...live.values,napi:{gro_flush_timeout:'800',napi_defer_hard_irqs:'1'}};
  expect(networkPlan(live,draft)).toEqual({});
  expect(networkPlan(live,draft,profile)).toEqual(profile);
  draft.napi.gro_flush_timeout='900';
  expect(networkPlan({...live,fixed:['gro']},draft,profile)).toEqual({
    ...profile,napi:{gro_flush_timeout:900000,napi_defer_hard_irqs:1},
    offloads:{gso:'on','rx-gro-hw':'on','tx-udp-segmentation':'on'},
  });
});
