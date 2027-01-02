import {pathToFileURL} from 'node:url';
import {mkdir} from 'node:fs/promises';
import {join} from 'node:path';
import assert from 'node:assert/strict';

const [server, modulePath, output] = process.argv.slice(2);
const base='http://admin.localhost:'+new URL(server).port;
const {chromium}=await import(pathToFileURL(modulePath).href);
const browser=await chromium.launch();
const id='11111111-1234-4412-8123-123456789012';
const node={id,name:'Vixen',type:'native_shoes',status:'active'};
const config={endpoint_host:'vpn.example.org',endpoint_port:443,config_version_ms:123,obfs_enabled:true,obfs_password_set:true,settings:{
  port:443,workers:0,endpoints:0,algorithm:'abcgh',stream_policy:'adaptive',speed_test:true,udp_enabled:true,
  udp_idle_seconds:60,path_mtu_discovery:true,max_udp_payload:1452,datagram_tx_queue:1048576,datagram_rx_queue:262144,sniff:false
}};
const nic={interfaces:['ens3'],interface:'ens3',kernel:'7.0.0-44-generic',driver:'virtio_net',mtu:1500,cpus:1,max_queues:2,fixed:[],socket:{requested:8388608,send:212992,receive:212992},pending:false,values:{buffers:{rmem_max:212992,wmem_max:212992},napi:{gro_flush_timeout:0,napi_defer_hard_irqs:0},queues:{combined:1},offloads:{gro:'on',gso:'on','rx-gro-hw':'on','tx-udp-segmentation':'on'},coalesce:{'tx-frames':1}}};
try{
  await mkdir(output,{recursive:true});
  for(const language of ['ru','en']){
    const page=await browser.newPage({locale:language,viewport:{width:1440,height:1000}});
    page.setDefaultTimeout(7500);
    const errors=[];
    let deferred=false;
    const dns={entry_id:'22222222-1234-4412-8123-123456789012',subdomain:'vpn',ip_mode:'v4',ipv4:'8.8.8.8',ipv6:''};
    const plan={id:'33333333-1234-4412-8123-123456789012',name:config.endpoint_host,
      initial:[{Type:'A',Value:'8.8.8.8'}],desired:[{Type:'A',Value:'8.8.4.4'}],
      actions:[{before:[{Type:'A',Value:'8.8.8.8'}],after:[{Type:'A',Value:'8.8.4.4'}]}],preserved_types:['TXT']};
    const edits=[];
    page.on('pageerror',err=>errors.push(err.message));
    await page.addInitScript(()=>localStorage.setItem('laz_admin_csrf:/admin','fixture'));
    await page.route('**/*',route=>{
      const url=new URL(route.request().url()),path=url.pathname;
      if(url.origin!==base)return route.abort();
      if(path.endsWith('/events'))return route.fulfill({contentType:'text/event-stream',body:''});
      if(!path.includes('/api/v1/'))return route.continue();
      if(deferred){
        if(path.endsWith('/nodes/'+id))return route.fulfill({json:{node:{...node,status:'maintenance'}}});
        if(path.endsWith('/ddns'))return route.fulfill({json:{items:[{id:dns.entry_id,name:'Fixture',domain:'example.org',subdomain:''}]}});
        if(path.endsWith('/nodes/install-dns-records'))return route.fulfill({json:{plan,resolved:route.request().postDataJSON()}});
        if(path.endsWith('/shoes-settings')){
          const method=route.request().method();
          if(method==='GET')return route.fulfill({json:{...config,network:{outgoing_ipv6:'off',ddns:dns}}});
          edits.push([method,route.request().postDataJSON()]);
          return route.fulfill({json:method==='POST'?{ok:true,checks:[]}:{saved:true}});
        }
      }
      const json=path.endsWith('/auth/me')?{principal:{name:'Operator',role:'owner',permissions:['settings:write','nodes:write','users:write']}}:
        path.endsWith('/auth/preferences')?{language,theme:'light'}:
        path.endsWith('/status')?{online_nodes:1,total_nodes:1,online_connections:0,updated_at_ms:Date.now()}:
        path.endsWith('/nodes/'+id)?{node}:path.endsWith('/shoes-settings')?config:path.endsWith('/linux-settings')?nic:[];
      return route.fulfill({json});
    });
    async function shot(view){
      await page.evaluate(()=>document.fonts.ready);
      await page.screenshot({path:join(output,view+'-'+language+'.png'),fullPage:true,animations:'disabled'});
      assert.deepEqual(errors,[]);
    }
    try{
      await page.goto(base+'/admin/nodes/install/shoes');
      await page.locator('input').first().waitFor();
      await page.getByText(/Shoes \(Hysteria2\)/).first().waitFor();
      await shot('install');
      await page.goto(base+'/admin/nodes/'+id+'/settings');
      await page.getByText('Linux',{exact:true}).first().waitFor();
      await shot('settings');
      await page.getByText('Linux',{exact:true}).first().click();
      await page.getByText(/Прочитать настройки сервера|Read host settings/).click();
      await page.getByText(/gro_flush_timeout/).waitFor();
      await shot('linux');
      const linux=page.locator('.network-panel');
      await linux.locator('.el-select').last().click();
      await page.getByRole('option',{name:/800 (мкс|µs)/}).click();
      const applyLinux=linux.getByRole('button',{name:/Apply Linux settings separately|Применить настройки Linux отдельно/});
      assert.ok(await applyLinux.isDisabled());
      await linux.locator('.el-checkbox').click();
      assert.ok(await applyLinux.isEnabled());
      await linux.getByRole('textbox',{name:'gro_flush_timeout',exact:true}).fill('900');
      assert.ok(await applyLinux.isDisabled());
      await linux.locator('.el-checkbox').click();
      const [submission]=await Promise.all([
        page.waitForRequest(r=>r.method()==='POST'&&r.url().endsWith('/linux-settings')),
        applyLinux.click(),
      ]);
      const posted=submission.postDataJSON();
      assert.equal(posted.confirmed,true);
      assert.deepEqual(posted.changes,{
        napi:{gro_flush_timeout:900000,napi_defer_hard_irqs:1},
        coalesce:{'tx-frames':0},offloads:nic.values.offloads,queues:{combined:1},
      });
      await linux.locator('.el-alert--success').waitFor();
      deferred=true;
      await page.setViewportSize({width:1440,height:1340});
      await page.goto(base+'/admin/nodes/'+id+'/settings');
      await page.getByRole('textbox',{name:'IPv4',exact:true}).fill('8.8.4.4');
      await page.getByRole('button',{name:/Inspect existing DNS records|Проверить существующие DNS-записи/}).click();
      await page.getByText(/Confirm this plan|Подтверждаю план/).click();
      await page.getByText('A 8.8.8.8 → A 8.8.4.4',{exact:true}).waitFor();
      await shot('ddns');
      await page.getByRole('button',{name:/Finish configuration|Завершить настройку/}).click();
      await page.locator('.modal-actions').getByRole('button',{name:/^(Run checks|Проверить)$/}).click();
      await page.locator('.modal-actions').getByRole('button',{name:/^(Apply|Применить)$/}).click();
      await page.waitForURL(base+'/admin/nodes/'+id);
      assert.deepEqual(edits.map(([method])=>method),['POST','PUT']);
      assert.deepEqual(edits[0][1],edits[1][1]);
      const payload=edits[1][1];
      assert.equal(payload.network.ddns.plan_id,plan.id);
      assert.equal(payload.network.ddns.adopt_existing,true);
      assert.equal(payload.network.ddns.ipv4,'8.8.4.4');
      assert.equal(payload.endpoint_host,config.endpoint_host);
      assert.deepEqual(errors,[]);
    }catch(error){console.log(errors,await page.locator('body').innerText());throw error}
    await page.close();
  }
}finally{await browser.close()}
