import { expect, it } from 'vitest';
import { progressSteps, stepGroup, type Operation } from './operationProgress';

const operation = (overrides: Partial<Operation> = {}): Operation => ({
  id: 'op', node_id: 'node', node_name: 'VPN', kind: 'amneziawg.install', state: 'running',
  current_step: 'awg.install.poll', started_at_ms: 1000, steps: [], ...overrides,
});

it('marks only confirmed steps as completed and shows future steps', () => {
  const rows = progressSteps(operation({ steps: [{ type: 'install.bootstrap', state: 'applied', completed_at_ms: 2000 }] }));
  expect(rows.find(r => r.type === 'install.bootstrap')?.status).toBe('success');
  expect(rows.find(r => r.type === 'awg.install.prepare')?.status).toBe('skipped');
  expect(rows.find(r => r.type === 'awg.install.poll')?.status).toBe('active');
  expect(rows.find(r => r.type === 'awg.install.verify')?.status).toBe('pending');
});

it('collapses polling results but keeps the current poll active', () => {
  const steps = [2000, 3000].map(completed_at_ms => ({ type: 'awg.install.poll', state: 'applied', completed_at_ms }));
  const rows = progressSteps(operation({ steps })).filter(r => r.type === 'awg.install.poll');
  expect(rows).toHaveLength(1);
  expect(rows[0]?.status).toBe('active');
  expect(progressSteps(operation({ steps, current_step: 'awg.install.handoff' })).find(r => r.type === 'awg.install.poll')?.completed_at_ms).toBe(3000);
});

it('keeps the application error visible alongside the rollback result', () => {
  const rows = progressSteps(operation({ kind: 'hysteria2.update', state: 'restored', current_step: 'settings.rollback', steps: [
    { type: 'settings.apply', state: 'failed', reason: 'Invalid configuration', completed_at_ms: 2000 },
    { type: 'settings.rollback', state: 'applied', completed_at_ms: 3000 },
  ] }));
  expect(rows.filter(r=>r.status!=='skipped').map(r => r.status)).toEqual(['error', 'success']);
  expect(rows.find(r=>r.type==='settings.apply')?.reason).toBe('Invalid configuration');
});

it('shows terminal failures even without a recorded step result', () => {
  const rows = progressSteps(operation({ kind: 'other', current_step: 'other.step', state: 'expired' }));
  expect(rows).toHaveLength(1);
  expect(rows[0]?.status).toBe('error');
});

it('uses the persisted plan without inventing routing steps for a tunnel update', () => {
 const planned_steps=['cascade.prepare','cascade.credentials','cascade.wait_credentials','cascade.tunnel','cascade.tunnel_verify','cascade.publish','cascade.cleanup'];
 const op=operation({kind:'cascade.update',current_step:'cascade.tunnel_verify',planned_steps,steps:[{type:'cascade.tunnel',state:'applied',completed_at_ms:2000}]});
 const rows=progressSteps(op);
 expect(rows.map(r=>r.type)).toEqual(planned_steps);
 expect(rows.find(r=>r.type==='cascade.tunnel')?.status).toBe('success');
 expect(rows.find(r=>r.type==='cascade.tunnel_verify')?.status).toBe('active');
 expect(stepGroup('cascade.tunnel')).toBe(stepGroup('settings.tunnel_apply'));
 expect(stepGroup('cascade.tunnel')).not.toBe(stepGroup('cascade.apply'));
 expect(progressSteps(JSON.parse(JSON.stringify(op)))).toEqual(rows);
});

it('does not display deferred maintenance checks as remotely confirmed', () => {
 const rows=progressSteps(operation({kind:'cascade.update',state:'done',current_step:'cascade.cleanup',planned_steps:['cascade.tunnel_verify','cascade.cleanup'],steps:[{type:'cascade.tunnel_verify',state:'applied',reason:'На обслуживании: изменения сохранены для возвращения в работу',completed_at_ms:2000}]}));
 expect(rows[0]?.status).toBe('deferred');
 expect(rows[0]?.reason).toContain('сохранены');
});

it('shows five durable stages and explicitly marks prebuilt compilation inapplicable',()=>{
 const rows=progressSteps(operation({kind:'hysteria2.install'})).filter(r=>r.type.startsWith('provision.'));
 expect(rows).toHaveLength(5);
 expect(rows.filter(r=>r.state==='not_applicable').map(r=>r.type)).toEqual(['provision.prepare','provision.build']);
});
it('uses remote observations after reload and does not display a stopped unit as running',()=>{
 const op=operation({actions:[{id:'a',kind:'internal',step:'provision.build',executor:'VPS systemd',state:'stopped',started_at_ms:2000,output:'ExecMainStatus=9'}]});
 const row=progressSteps(JSON.parse(JSON.stringify(op))).find(r=>r.type==='provision.build');
 expect(row?.status).toBe('error');expect(row?.reason).toContain('ExecMainStatus=9');
});

it('shows a launched system upgrade in the active row and keeps its commands',()=>{
 const rows=progressSteps(operation({
  current_step:'install.system_packages',state:'waiting',actions:[
   {id:'observed',kind:'stage',step:'provision.system',executor:'VPS systemd',state:'absent',started_at_ms:2000},
   {id:'launch',kind:'ssh',step:'install.system_packages',executor:'root',state:'done',started_at_ms:2100}
  ]
 }));
 expect(rows.filter(row=>row.status==='active').map(row=>row.type)).toEqual(['provision.system']);
 expect(rows.some(row=>row.type==='install.system_packages')).toBe(false);
 expect(rows.find(row=>row.type==='provision.dependencies')?.status).toBe('pending');
});
