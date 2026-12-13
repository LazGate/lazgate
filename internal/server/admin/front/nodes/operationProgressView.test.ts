import { beforeEach as selectTestLocale } from 'vitest';
import { uiLanguage as testLanguage } from '@shared/uiText';
selectTestLocale(() => { testLanguage.value = 'ru' });
import { expect, it, vi } from 'vitest';
import { createApp, h, nextTick, ref } from 'vue';
import OperationProgress from './OperationProgress.vue';
import type { Operation } from './operationProgress';

it('updates progress in place and stops the elapsed timer after completion', async () => {
  vi.useFakeTimers();
  vi.setSystemTime(155000);
  const operation = ref<Operation>({ id: 'op', node_id: 'node', node_name: 'VPN', kind: 'hysteria2.restart', state: 'waiting', current_step: 'node.restart', started_at_ms: 1000 });
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp(() => h(OperationProgress, { operation: operation.value }));
  app.mount(host);
  try {
    expect(host.querySelector('[aria-current="step"]')?.textContent).toContain('Ожидает подтверждения');
    expect(host.textContent).toContain('2 мин 34 сек');
    await vi.advanceTimersByTimeAsync(1000);
    expect(host.textContent).toContain('2 мин 35 сек');
    operation.value = { ...operation.value, state: 'done', finished_at_ms: 156000, steps: [{ type: 'node.restart', state: 'applied', completed_at_ms: 156000 }] };
    await nextTick();
    expect(host.querySelector('[aria-current="step"]')).toBeNull();
    expect(host.querySelector('li.success')?.textContent).toContain('Готово');
    expect(host.textContent).toContain('Завершено 1 из 1 этапов');
    await vi.advanceTimersByTimeAsync(10000);
    expect(host.textContent).toContain('Продолжительность 2 мин 35 сек');
  } finally { app.unmount(); host.remove(); vi.useRealTimers() }
});

it('keeps the previous failed cleanup run collapsed when a retry appears', async () => {
  const first = {id:'one', kind:'cleanup_stage', name:'account', step:'cleanup.account.one', executor:'root', state:'failed', started_at_ms:1000, finished_at_ms:1400};
  const command = {...first,id:'cmd',kind:'ssh.exec',name:'Inspect processes',output:'PID 314 (sleep)'};
  const operation = ref<Operation>({id:'op', node_id:'node', node_name:'VPN', kind:'vpn.cleanup',state:'failed',current_step:'hysteria.uninstall.cleanup',started_at_ms:1,actions:[first,command]});
  const host = document.createElement('div');
  const app = createApp(() => h(OperationProgress,{operation:operation.value}));
  app.mount(host);
  try {
    const details = host.querySelector<HTMLDetailsElement>('li.error:has(.execution-actions) > details')!;
    expect(details.open).toBe(true);
    details.querySelector('summary')!.click();
    await nextTick();
    expect(details.open).toBe(false);
    operation.value={...operation.value,state:'running',actions:[first,command,{...first,id:'two',step:'cleanup.account.two',state:'running',started_at_ms:2000,finished_at_ms:0}]};
    await nextTick();
    expect(details.open).toBe(false);
    expect(host.querySelectorAll<HTMLDetailsElement>('li.active > details')[0]!.open).toBe(true);
    details.querySelector('summary')!.click();
    await nextTick();
    expect(details.open).toBe(true);
    expect(details.textContent).toContain('PID 314 (sleep)');
  } finally {app.unmount()}
});

it('collapses the children of server preparation and restores them on expansion', async()=>{
 const operation=ref<Operation>({id:'op',node_id:'node',node_name:'Fi',kind:'amneziawg.install',state:'failed',current_step:'awg.install.prepare',started_at_ms:1,planned_steps:['awg.install.dns','awg.install.prepare']});
 const host=document.createElement('div');
 const app=createApp(()=>h(OperationProgress,{operation:operation.value}));
 app.mount(host);
 try {
   const summary=Array.from(host.querySelectorAll('summary')).find(el=>el.textContent==='Подготовка сервера')!;
   expect(host.querySelectorAll('li.nested')).toHaveLength(4);
   summary.click();
   await nextTick();
   operation.value={...operation.value};
   await nextTick();
   expect(host.querySelectorAll('li.nested')).toHaveLength(0);
   expect(host.textContent).toContain('Создание DNS-записей');
   summary.click();
   await nextTick();
   expect(host.querySelectorAll('li.nested')).toHaveLength(4);
 } finally {app.unmount()}
});

it('shows only the latest shared cleanup failure and omits the outer script transcript', async()=>{
 const first={id:'a',kind:'cleanup_stage',step:'cleanup.shared.a',name:'shared',state:'failed',executor:'root',started_at_ms:10,finished_at_ms:20,output:'first failure'};
 const second={...first,id:'b',step:'cleanup.shared.b',started_at_ms:30,finished_at_ms:40,output:'second failure'};
 const operation:Operation={id:'op',node_id:'n',node_name:'Fi',kind:'vpn.cleanup',state:'failed',started_at_ms:1,current_step:'hysteria.uninstall.cleanup',
 actions:[{...first,id:'root',kind:'ssh.script',step:'hysteria.uninstall.cleanup',started_at_ms:1,output:'outer transcript'},first,second]};
 const host=document.createElement('div');
 const app=createApp(()=>h(OperationProgress,{operation}));
 app.mount(host);
 try {
   const attempts=host.querySelectorAll<HTMLDetailsElement>('li.error > details');
   expect([...attempts].map(a=>a.open)).toEqual([false,true]);
   expect(host.textContent).not.toContain('outer transcript');
   expect(host.querySelectorAll('.operation-steps > li')).toHaveLength(5);
   attempts[0]!.querySelector('summary')!.click();
   await nextTick();
   expect(attempts[0]!.open).toBe(true);
 } finally {app.unmount()}
});
