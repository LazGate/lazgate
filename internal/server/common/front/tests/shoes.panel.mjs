// Drive the production wizard. Only the ephemeral panel can receive requests.
import {pathToFileURL} from 'node:url';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';

const [modulePath]=process.argv.slice(2);
const input=JSON.parse(readFileSync(0,'utf8'));
const base='https://admin.localhost:'+new URL(input.url).port;
const {chromium}=await import(pathToFileURL(modulePath).href);
const browser=await chromium.launch({args:['--ignore-certificate-errors-spki-list='+input.pin]});
const context=await browser.newContext({locale:'en',viewport:{width:1440,height:1100}});
const page=await context.newPage();
page.setDefaultTimeout(7500);
const messages=[];
let step='setup';
try {
 await context.addCookies([{name:input.cookieName,value:input.cookie,url:base+'/admin',httpOnly:true,secure:true}]);
 await page.addInitScript(csrf=>localStorage.setItem('laz_admin_csrf:/admin',csrf),input.csrf);
 await page.route('**/*',route=>new URL(route.request().url()).origin===base?route.continue():route.abort());
 page.on('response',response=>{
  const path=new URL(response.url()).pathname;
  if(path.includes('/api/v1/')&&response.status()>=400)messages.push([path,response.status()]);
  if(path.endsWith('/ssh-key')||path.endsWith('/install-shoes'))console.error(path,response.status());
 });
 const button=name=>page.getByRole('button',{name});
 const field=name=>page.locator('.el-form-item').filter({has:page.locator('.el-form-item__label').filter({hasText:name})}).first();
 const select=async(label,option)=>{
  await field(label).locator('.el-select').click();
  await page.getByRole('option',{name:option}).click();
 };
 const nodeURL=base+'/admin/nodes/'+input.node;
 const action=async(name,path,status)=>{
   await page.goto(nodeURL);
   await page.locator('.node-header-button').click();
   await page.getByRole('menuitem',{name}).click();
   const [res]=await Promise.all([
     page.waitForResponse(r=>r.request().method()==='POST' && new URL(r.url()).pathname.endsWith('/'+input.node+'/'+path)),
     page.getByRole('dialog').getByRole('button',{name}).click()
   ]);
   assert.equal(res.status(),status);
   return res.json();
 };
 step=input.action;
 if(input.action==='update'){
   process.stdout.write(JSON.stringify(await action(/^(Update Shoes|Обновить Shoes)$/,'commands',202)));
 }else if(input.action==='maintenance'){
   process.stdout.write(JSON.stringify(await action(/^(Enter maintenance mode|Перевести на обслуживание)$/,'maintenance',200)));
 }else if(input.action==='resume'){
   process.stdout.write(JSON.stringify(await action(/^(Return to service|Вернуть в работу)$/,'resume',202)));
 }else if(input.action==='edit'){
   await page.goto(nodeURL+'/settings');
   await page.getByText(/^(Masquerade|Маскировка)$/).first().click();
   await field(/Response body|Тело ответа/).locator('textarea').fill('panel-edited');
   await button(/Finish configuration|Завершить настройку/).click();
   await button(/^(Run checks|Проверить)$/).click();
   const [res]=await Promise.all([
    page.waitForResponse(r=>r.request().method()==='PUT'&&new URL(r.url()).pathname.endsWith('/shoes-settings')),
    button(/^(Apply|Применить)$/).click()
   ]);
   assert.equal(res.status(),200);
   assert.equal((await res.json()).saved,true);
   process.stdout.write('{}');
 }else{
 step='identity';
 await page.goto(base+'/admin/nodes/install/shoes');
 await field(/Server name|Имя сервера/).locator('input').fill('Browser');
 await select(/Region|Регион/,/Not specified|Не указан/);
 await page.locator('.install-section input').first().fill('127.0.0.1');
 await page.getByRole('spinbutton').fill(String(input.port));
 await page.locator('input[type=password]').fill(input.password);
 await button(/^(Next|Далее)$/).click();
 step='endpoint';
 await select(/^(Public address|Публичный адрес)$/, /^(Manual|Вручную)$/);
 await field(/Public VPN address|Публичный адрес VPN/).locator('input').fill('test.example.org');
 await select(/Allow outbound IPv6|Исходящий IPv6|Разрешить исходящий IPv6/,/^(No|Нет)$/);
 step='website';
 await page.getByText(/^(Masquerade|Маскировка)$/).first().click();
 await field(/Enable web responses|Включить веб-ответы/).locator('.el-checkbox').click();
 await field(/Response body|Тело ответа/).locator('textarea').fill('panel');
 await button(/Finish configuration|Завершить настройку/).click();
 step='review';
 await page.getByText(/^(Do not allow|Не разрешать)$/).click();
 const response=()=>Promise.race([
   page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/nodes/install-shoes'),{timeout:100000}),
   page.locator('.form-error:visible,.el-dialog:visible,.el-form-item__error:visible').first().waitFor({timeout:100000}).then(()=>{throw Error('wizard rejected input')})
 ]);
 const [pre]=await Promise.all([response(),button(/^(Run checks|Проверить)$/).click()]);
 step='preflight';
 assert.equal(pre.status(),200);
 const report=await pre.json();
 if(!report.ok)throw Error('checks: '+report.checks.filter(row=>row.status==='error').map(row=>row.id).join(','));
 step='install';
 const [created]=await Promise.all([response(),button(/^(Install|Установить)$/).click()]);
 assert.equal(created.status(),202);
 const op=(await created.json()).operation_id;
 await page.waitForURL(base+'/admin/nodes/operations/'+op);
 process.stdout.write(JSON.stringify({operation_id:op}));
 }
} catch(error) {
 // Keep form values, RPC bodies and credentials out of the test output.
 console.error(step, messages, error.name, await page.locator('.form-error:visible,.el-form-item__error:visible,.el-dialog__title:visible').allTextContents(),await page.locator('button:visible').allTextContents());
 process.exitCode=1;
} finally {
 await browser.close();
}
