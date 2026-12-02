import {expect,it,vi} from 'vitest';
import {createApp,h,nextTick,reactive} from 'vue';
import {createAppI18n} from '@shared/i18n';
import {adminContext} from '../context';
import type {AdminSession} from '../session';
import type {Operation} from './operationProgress';
import DDNSRecovery from './DDNSRecovery.vue';
it('requires a reviewed recovery plan and never retries the installation implicitly',async()=>{
 const operation=reactive<Operation>({id:'op',node_id:'node',node_name:'VPN',kind:'hysteria2.install',state:'failed',current_step:'hysteria.install.dns',started_at_ms:1});
 const plan={id:'preview',name:'vpn.example',initial:[{Type:'A',Value:'1.1.1.1'}],desired:[{Type:'A',Value:'8.8.8.8'}],actions:[{before:[{Type:'A',Value:'1.1.1.1'}],after:[{Type:'A',Value:'8.8.8.8'}]}],preserved_types:['TXT']};
 const json=vi.fn(async()=>({plan}));const host=document.createElement('div');document.body.append(host);
 const app=createApp(()=>h(DDNSRecovery,{operation}));app.use(createAppI18n('en'));app.provide(adminContext,{json,can:()=>true} as unknown as AdminSession);app.mount(host);
 const button=(label:string)=>[...host.querySelectorAll<HTMLButtonElement>('button')].find(b=>b.textContent?.trim()===label)!;
 try{
  expect(json).not.toHaveBeenCalled();button('Refresh DNS recovery plan').click();await vi.waitFor(()=>expect(host.textContent).toContain('1.1.1.1'));
  expect(button('Save recovery plan').disabled).toBe(true);
  host.querySelector<HTMLInputElement>('input[type="checkbox"]')!.click();await nextTick();button('Save recovery plan').click();
  await vi.waitFor(()=>expect(json).toHaveBeenLastCalledWith('/nodes/operations/op/dns-plan',{method:'POST',body:{plan_id:'preview'}}));
  expect(json.mock.calls).toHaveLength(2);operation.state='running';await nextTick();expect(host.textContent).toBe('');
 }finally{app.unmount();host.remove()}
});
