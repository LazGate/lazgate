import { expect, it, vi } from 'vitest';
import { createApp, h, ref } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { createAppI18n } from '@shared/i18n';
import OperationsPage from './OperationsPage.vue';

it('reloads on SSE invalidation without periodic requests', async () => {
  const revision = ref(0);
  const json = vi.fn(async () => []);
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/operations', component: OperationsPage }] });
  await router.push('/nodes/operations'); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationsPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, operationsRevision: revision, can: () => true } as unknown as AdminSession);
  vi.useFakeTimers();
  app.mount(host);
  try {
    await vi.advanceTimersByTimeAsync(0);
    expect(json).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(10000);
    expect(json).toHaveBeenCalledTimes(1);
    revision.value++;
    await vi.advanceTimersByTimeAsync(0);
    expect(json).toHaveBeenCalledTimes(2);
  } finally { app.unmount(); host.remove(); vi.useRealTimers() }
});

it.each(['amneziawg.install', 'amneziawg.reinstall'])('cleans an unregistered failed installation only after confirmation (%s)', async (kind) => {
  const source = '10000000-0000-4000-8000-000000000001';
  const cleanup = '10000000-0000-4000-8000-000000000002';
  const op = { id: source, node_id: 'unregistered-node', node_name: 'Incomplete VPN', kind, state: 'failed', current_step: 'awg.install.prepare', steps: [], started_at_ms: 1 };
  const json = vi.fn(async (path: string, init?: RequestInit) => init?.method === 'POST' ? { operation_id: cleanup } : path.endsWith(cleanup) ? { ...op, id: cleanup, kind: 'vpn.cleanup', state: 'running' } : op);
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/operations/:operationId', component: OperationsPage }] });
  await router.push('/nodes/operations/' + source); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationsPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, operationsRevision: ref(0), can: () => true } as unknown as AdminSession);
  const settle = async () => { for (let i=0;i<5;i++) await new Promise(resolve => setTimeout(resolve, 0)); };
  app.mount(host);
  try {
    await settle();
    const button = [...host.querySelectorAll('button')].find(b => b.textContent?.trim() === 'Отменить установку');
    expect(button).toBeDefined(); button!.click(); await settle();
    expect(json.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(false);
    const dialog = document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain('SSH-доступ сохранится');
    dialog.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();
    expect(json).toHaveBeenCalledWith('/nodes/operations/' + source + '/cleanup-vps', { method: 'POST' });
    expect(router.currentRoute.value.params.operationId).toBe(cleanup);
  } finally { app.unmount(); host.remove() }
});

it('keeps installation history but hides retry after cleanup was requested', async () => {
  const source = '10000000-0000-4000-8000-000000000001';
  const cleanup = '10000000-0000-4000-8000-000000000002';
  const json = vi.fn(async () => ({ id: source, node_id: 'unregistered-node', node_name: 'Incomplete VPN', kind: 'amneziawg.install', state: 'failed', current_step: 'awg.install.prepare', cleanup_operation_id: cleanup, continuation: { available: false, reason: 'Запрошена очистка; прежняя установка больше не может продолжаться' }, steps: [], started_at_ms: 1 }));
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/operations/:operationId', component: OperationsPage }] });
  await router.push('/nodes/operations/' + source); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationsPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, operationsRevision: ref(0), can: () => true } as unknown as AdminSession);
  vi.useFakeTimers(); app.mount(host);
  try {
    await vi.advanceTimersByTimeAsync(0);
    expect(host.textContent).toContain('Incomplete VPN');
    expect(host.textContent).toContain('Продолжить её нельзя');
    expect(host.textContent).not.toContain('прежняя установка больше не может продолжаться');
    expect(host.textContent).not.toContain('Повторить этап установки');
    const link = host.querySelector(`a[href="/nodes/operations/${cleanup}"]`);
    expect(link?.textContent).toContain('Открыть операцию очистки');
    expect([...host.querySelectorAll('button')].some(b => b.textContent?.trim() === 'Отменить установку')).toBe(false);
  } finally { app.unmount(); host.remove(); vi.useRealTimers() }
});

it('uses one backend-authorized continuation command with the current attempt', async () => {
  const id = '10000000-0000-4000-8000-000000000001';
  const attempt = '10000000-0000-4000-8000-000000000003';
  const op = { id, node_id: id, node_name: 'VPN', kind: 'hysteria2.update', state: 'failed', current_step: 'settings.dns_wait', started_at_ms: 1, attempt_id: attempt, continuation: { available: true } };
  const json = vi.fn(async () => op);
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/operations/:operationId', component: OperationsPage }] });
  await router.push('/nodes/operations/' + id); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationsPage)); app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, operationsRevision: ref(0), can: () => true } as unknown as AdminSession);
  vi.useFakeTimers(); app.mount(host);
  try {
    await vi.advanceTimersByTimeAsync(0);
    const buttons = [...host.querySelectorAll('button')].filter(b => b.textContent?.trim() === 'Продолжить обновление *');
    expect(buttons).toHaveLength(1);
    expect(host.textContent).not.toContain('Continue DNS step');
    buttons[0]!.click(); await vi.advanceTimersByTimeAsync(0);
    expect(json).toHaveBeenCalledWith('/nodes/operations/' + id + '/continue', { method: 'POST', body: { attempt_id: attempt } });
  } finally { app.unmount(); host.remove(); vi.useRealTimers() }
});

it('offers backend-authorized reinstallation separately from continuation', async () => {
  const id = '10000000-0000-4000-8000-000000000001';
  const next = '10000000-0000-4000-8000-000000000009';
  const op = { id, node_id: id, node_name: 'VPN', kind: 'hysteria2.install', state: 'failed', current_step: 'hysteria.install.write_config', started_at_ms: 1, reinstallation: {available: true}, continuation: {available: true} };
  const json = vi.fn(async (_: string, init?: RequestInit) => init?.method === 'POST' ? {operation_id: next} : op);
  const router = createRouter({history:createMemoryHistory(),routes:[{path:'/nodes/operations/:operationId',component:OperationsPage}]});
  await router.push('/nodes/operations/'+id); await router.isReady();
  const host=document.createElement('div');document.body.append(host);
  const app=createApp(()=>h(OperationsPage));app.use(router);app.use(createAppI18n('ru'));app.provide(adminContext,{json,operationsRevision:ref(0),can:()=>true} as unknown as AdminSession);
  const settle=async()=>{for(let i=0;i<5;i++)await new Promise(resolve=>setTimeout(resolve,0))};
  app.mount(host);
  try {
    await settle();
    const buttons=[...host.querySelectorAll('button')];
    expect(buttons.filter(b=>b.textContent?.trim()==='Продолжить установку *')).toHaveLength(1);
    buttons.find(b=>b.textContent?.trim()==='Очистить и установить заново')!.click();await settle();
    expect(json.mock.calls.some(([,init])=>init?.method==='POST')).toBe(false);
    const dialog=document.body.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain('SSH');
    dialog.querySelector('form')!.dispatchEvent(new Event('submit',{bubbles:true,cancelable:true}));await settle();
    expect(json).toHaveBeenCalledWith('/nodes/operations/'+id+'/reinstall',{method:'POST'});
    expect(router.currentRoute.value.params.operationId).toBe(next);
  } finally {app.unmount();host.remove()}
});

it('edits addresses of the reserved operation without creating a new operation', async () => {
 const id='10000000-0000-4000-8000-000000000001', attempt='10000000-0000-4000-8000-000000000002', node='10000000-0000-4000-8000-000000000003';
 const op={id,node_id:node,kind:'hysteria2.addresses.update',state:'failed',current_step:'settings.network',started_at_ms:1,attempt_id:attempt,continuation:{available:true}};
 const endpoint=`/nodes/${node}/addresses?continuation=${id}`;
 const json=vi.fn(async (path:string,init?:{method?:string})=>path.startsWith(endpoint)?init?.method==='POST'?{operation_id:id,saved:true}:{attempt_id:attempt,endpoint:'vpn.example',ip_mode:'v4',ipv4:'8.8.8.8',input_ipv4:'8.8.8.8',ddns:true,outgoing_ipv6:'auto'}:op);
 const router=createRouter({history:createMemoryHistory(),routes:[{path:'/nodes/operations/:operationId',component:OperationsPage}]});
 await router.push(`/nodes/operations/${id}`);await router.isReady();
 const host=document.createElement('div');document.body.append(host);
 const app=createApp(()=>h(OperationsPage));app.use(router);app.use(createAppI18n('ru'));app.provide(adminContext,{json,operationsRevision:ref(0),can:()=>true} as unknown as AdminSession);
 const settle=async()=>{for(let i=0;i<5;i++)await new Promise(resolve=>setTimeout(resolve,0))};
 app.mount(host);
 try{
  await settle();expect(host.querySelector(`a[href*="/settings"]`)).toBeNull();
  [...host.querySelectorAll('button')].find(b=>b.textContent?.trim()==='Настройки обновления')!.click();await settle();
  const dialog=document.body.querySelector('[role="dialog"]')!;expect(dialog).not.toBeNull();
  const input=[...dialog.querySelectorAll('input')].find(i=>i.value==='8.8.8.8')!;
  input.value='1.1.1.1';input.dispatchEvent(new Event('input',{bubbles:true}));await settle();
  [...dialog.querySelectorAll('button')].find(b=>b.textContent?.trim()==='Сохранить')!.click();await settle();
  const writes=json.mock.calls.filter(([,init])=>init?.method==='POST');
  expect(writes).toHaveLength(1);expect(writes[0]![0]).toBe(`${endpoint}&attempt_id=${attempt}`);
  expect(writes[0]![1]).toMatchObject({body:{ipv4:'1.1.1.1',ipv6:''}});
  expect(router.currentRoute.value.params.operationId).toBe(id);
 }finally{app.unmount();host.remove()}
});

it.each(['back', 'forward'] as const)('dismisses reinstallation confirmation on history %s and rejects its stale submit', async (direction) => {
  const a = '10000000-0000-4000-8000-000000000001';
  const b = '10000000-0000-4000-8000-000000000002';
  const next = '10000000-0000-4000-8000-000000000009';
  const path = (id: string) => '/nodes/operations/' + id;
  const json = vi.fn(async (url: string, init?: RequestInit) => init?.method === 'POST' ? { operation_id: next } : {
    id: url.split('/').at(-1), node_id: url.split('/').at(-1), node_name: url, kind: 'hysteria2.install', state: 'failed', current_step: 'hysteria.install.write_config', started_at_ms: 1, reinstallation: { available: true },
  });
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/operations/:operationId', component: OperationsPage }] });
  const settle = async () => { for (let i = 0; i < 5; i++) await new Promise(resolve => setTimeout(resolve, 0)) };
  if (direction === 'back') {
    await router.push(path(b)); await router.push(path(a));
  } else {
    await router.push(path(a)); await router.push(path(b)); router.back(); await settle();
  }
  await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(OperationsPage)); app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, operationsRevision: ref(0), can: () => true } as unknown as AdminSession);
  app.mount(host);
  const open = async () => {
    [...host.querySelectorAll('button')].find(button => button.textContent?.trim() === 'Очистить и установить заново')!.click();
    await settle();
    return document.body.querySelector('[role="dialog"] form')!;
  };
  try {
    await settle();
    expect(router.currentRoute.value.params.operationId).toBe(a);
    const staleForm = await open();
    expect(staleForm).not.toBeNull();
    router[direction](); await settle();
    expect(router.currentRoute.value.params.operationId).toBe(b);
    expect(document.body.querySelector('[role="dialog"]')).toBeNull();
    staleForm.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })); await settle();
    expect(json.mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(0);
    const currentForm = await open();
    currentForm.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })); await settle();
    const writes = json.mock.calls.filter(([, init]) => init?.method === 'POST');
    expect(writes).toEqual([[path(b) + '/reinstall', { method: 'POST' }]]);
  } finally { app.unmount(); host.remove() }
});

it('opens the selected configuration from the action before refresh', async () => {
  const operation = { id:'op', kind:'amneziawg.install', node_name:'VPN', state:'failed', current_step:'install.system_packages',
    started_at_ms:1, attempt_id:'a', attempts:[{id:'a',number:1,started_at_ms:1,
      configuration:{version:1,kind:'amneziawg.install',name:'Archived VPN',requested:{ssh_host:'192.0.2.8',ssh_port:2222}}}] };
  const router=createRouter({history:createMemoryHistory(),routes:[{path:'/nodes/operations/:operationId',component:OperationsPage}]});
  await router.push('/nodes/operations/op');await router.isReady();
  const host=document.createElement('div');document.body.append(host);
  const app=createApp(()=>h(OperationsPage));app.use(router);app.use(createAppI18n('ru'));
  app.provide(adminContext,{json:async()=>operation,operationsRevision:ref(0),can:()=>true} as unknown as AdminSession);
  app.mount(host);
  try {
    await new Promise(resolve=>setTimeout(resolve,0));
    expect(host.textContent).not.toContain('Archived VPN');
    const buttons=host.querySelectorAll<HTMLButtonElement>('.app-page-actions button');
    expect(buttons).toHaveLength(2);
    buttons[0]!.click();
    await new Promise(resolve=>setTimeout(resolve,20));
    expect(document.body.querySelector('[role=dialog]')?.textContent).toContain('Archived VPN');
  } finally {app.unmount();host.remove()}
});

it('limits journal reinstallation to stopped VPN and cascade operations', async () => {
  const id = '10000000-0000-4000-8000-000000000001';
  const router = createRouter({history:createMemoryHistory(),routes:[{path:'/nodes/operations/:operationId',component:OperationsPage}]});
  await router.push('/nodes/operations/'+id);
  await router.isReady();
  const revision = ref(0);
  const op = {id,node_id:id,node_name:'VPN',kind:'amneziawg.install',state:'done',current_step:'operation.marker.finish',started_at_ms:1,reinstallation:{available:true}};
  const host = document.createElement('div');
  const app = createApp(()=>h(OperationsPage));
  app.use(router);
  app.use(createAppI18n('ru'));
  app.provide(adminContext,{json:async()=>({...op}),operationsRevision:revision,can:()=>true} as unknown as AdminSession);
  app.mount(host);
  try {
    for (const kind of ['amneziawg.install','hysteria2.install','masque.install','amneziawg.reinstall','hysteria2.reinstall','masque.reinstall','cascade.update','cascade.reinstall']) {
      for (const state of ['done','failed','expired','cancelled','restored']) {
        Object.assign(op,{kind,state});
        revision.value++;
        await new Promise(resolve=>setTimeout(resolve,0));
        const offered = [...host.querySelectorAll('button')].some(b=>b.textContent?.trim()==='Очистить и установить заново');
        expect(offered,kind+' '+state).toBe(['failed','expired','cancelled'].includes(state));
      }
    }
  } finally {app.unmount()}
});
