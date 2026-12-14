import { expect, it } from 'vitest';
import { journalActions, progressSteps, stepGroup, type Operation } from './operationProgress';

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

it('omits redundant build and install children for prebuilt binaries',()=>{
 const rows=progressSteps(operation({kind:'hysteria2.install'})).filter(r=>r.type.startsWith('provision.'));
 expect(rows.map(r=>r.type)).toEqual(['provision.system','provision.dependencies']);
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

it('places the failed Amnezia install inside server preparation after DNS',()=>{
 const steps=['awg.install.bootstrap','install.ufw_activation','install.system_packages','awg.install.addresses','awg.install.dns','awg.install.prepare'];
 const rows=progressSteps(operation({planned_steps:steps,state:'failed',current_step:'awg.install.prepare',
   actions:[{id:'failed',kind:'stage',step:'provision.install',executor:'systemd',state:'failed',started_at_ms:30}]}));
 expect(rows.slice(0,11).map(r=>r.type)).toEqual([...steps.slice(0,2),'provision.system','provision.dependencies',...steps.slice(3),'provision.compiler','provision.prepare','provision.build','provision.install']);
 expect(rows.find(r=>r.type==='provision.install')).toMatchObject({parentType:'awg.install.prepare',status:'error'});
 expect(rows.find(r=>r.type==='awg.install.prepare')?.launcher).toBe(true);
});

it('places observed cascade build stages under the tunnel before verification',()=>{
 const rows=progressSteps(operation({kind:'cascade.update',planned_steps:['cascade.tunnel','cascade.tunnel_verify','cascade.publish'],current_step:'cascade.publish',
 actions:[{id:'m',step:'provision.cascade-amnezia-build',kind:'stage',state:'done',executor:'systemd',started_at_ms:5}]}));
 expect(rows.map(r=>r.type)).toEqual(['cascade.tunnel','provision.cascade-amnezia-build','cascade.tunnel_verify','cascade.publish']);
 expect(rows[1]?.parentType).toBe('cascade.tunnel');
});

it('retains executor output when a release observation has no queue result',()=>{
 const rows=progressSteps(operation({kind:'release.vps',state:'failed',current_step:'release.ack',
 steps:[{type:'release.launch',state:'applied',completed_at_ms:2},{type:'release.confirm',state:'applied',completed_at_ms:8}],
 actions:[{id:'a',step:'release.observe',kind:'ssh.exec',state:'done',executor:'root',started_at_ms:3}]}));
 expect(rows.map(r=>r.type)).toEqual(['release.launch','release.observe','release.confirm','release.ack']);
});

it.each(['amneziawg','hysteria2','masque'])('keeps the %s installation plan stable through finalization',protocol=>{
 const prefix=protocol==='amneziawg'?'awg':protocol==='hysteria2'?'hysteria':'masque';
 const first=prefix+'.install.bootstrap';
 const op=operation({kind:protocol+'.install',attempt_id:'one',attempts:[{id:'one',number:1,step:first,started_at_ms:1,
   configuration:{kind:protocol+'.install',name:'test',version:1,requested:{ddns:null,enable_ufw:true,allow_package_upgrade:false}}}],
   planned_steps:[first],current_step:first});
 const start=progressSteps(op);
 const end=progressSteps({...op,planned_steps:[first,'install.ufw_activation','install.system_packages','operation.marker.finish'],current_step:'operation.marker.finish'});
 expect(start.map(r=>r.type)).toEqual(end.map(r=>r.type));
 expect(end.filter(r=>r.status==='active')).toHaveLength(1);
 expect(start.find(r=>r.type==='provision.system')?.status).toBe('skipped');
 expect(start.some(r=>r.type.endsWith('.dns'))).toBe(protocol==='masque');
});

it('keeps marker polls in service history without completing the package stage',()=>{
  const marker={step:'install.system_packages',kind:'ssh.sh',executor:'root',name:'SSH command',command:'LAZGATE_OPERATION_MARKER',state:'done',started_at_ms:1000};
  const op=operation({current_step:marker.step,actions:[
    {...marker,id:'one'}, {...marker,id:'two',state:'running',started_at_ms:2000},
  ]});
  const row=progressSteps(op).find(r=>r.type==='provision.system')!;
  expect(row.status).toBe('active');
  expect(journalActions(op,row)).toMatchObject({main:[],service:[{id:'two',history:[{id:'one'}]}]});
  op.actions![1]!.state='failed';
  expect(journalActions(op,row)).toMatchObject({main:[{id:'two'}],service:[{id:'one'}]});
});

it('keeps separate systemd attempts and requires reboot evidence for exit 75',()=>{
  const actions=[1,2].flatMap(n=>{
    const base={step:'provision.system',started_at_ms:n*2000,state:'failed',exit_code:75};
    return [{...base,id:'cmd'+n,name:'upgrade',executor:'root (systemd)',kind:'ssh',command:'upgrade script'},
      {...base,id:'out'+n,name:'system / upgrade / attempt '+n,executor:'VPS systemd',kind:'stage',
        output:n===1?'Server rebooted; previous action result requires verification':'failed',started_at_ms:n*2000+300}];
  });
  const afterReboot=operation({current_step:'install.system_packages',actions:actions.slice(0,2)});
  expect(progressSteps(afterReboot).find(r=>r.type==='provision.system')?.status).toBe('active');
  const op=operation({actions});
  const row=progressSteps(op).find(r=>r.type==='provision.system')!;
  expect(journalActions(op,row).main).toMatchObject([
    {id:'out1',stageAttempt:'1',state:'rebooted',command:'upgrade script'},
    {id:'out2',stageAttempt:'2',state:'failed',command:'upgrade script',output:'failed'},
  ]);
});

it('keeps each release confirmation and its commands in a separate card',()=>{
 const actions=[1,2].flatMap(n=>{
   const step='release.confirm.'+n;
   const common={step,executor:'Panel',started_at_ms:n*1000,finished_at_ms:n*1000+120,state:n===1?'failed':'done'};
   return [{...common,kind:'release_confirmation',id:'card'+n,output:n===1?'first failure':''},
     {...common,kind:'check',id:'probe'+n,name:'Verify changed VPN ports and transit'}];
 });
 const op=operation({kind:'release.vps',current_step:'release.ack',actions,
   steps:[{type:'release.observe',state:'applied',completed_at_ms:1250},{type:'release.confirm',state:'applied',completed_at_ms:2200}]});
 const cards=progressSteps(op).filter(r=>r.phase==='release.confirm');
 expect(cards.map(r=>[r.status,r.started_at_ms,r.completed_at_ms])).toEqual([['error',1000,1120],['success',2000,2120]]);
 expect(cards.map(r=>journalActions(op,r).main.map(a=>a.id))).toEqual([['probe1'],['probe2']]);
 expect(cards[0]?.reason).toBe('first failure');
 expect(progressSteps(op).some(r=>r.type==='release.confirm')).toBe(false);
});
