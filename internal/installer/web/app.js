'use strict';
const $=s=>document.querySelector(s), form=$('#config');
const i18n=window.installerI18n, t=i18n.t;
let lastState, lastChecks=[], lastMessage='';
let session=sessionStorage.getItem('lazgate-installer-session'), config, timer;
const numericFields=['telemetry_retention_days','availability_retention_days','traffic_retention_days','telemetry_interval_seconds','heartbeat_interval_seconds'];
function validateInputs(){
  for(const input of form.querySelectorAll('input,textarea')){
    input.setCustomValidity('');
    if(input.validity.valueMissing)input.setCustomValidity(t('This field is required'));
    else if(input.validity.badInput||input.validity.stepMismatch)input.setCustomValidity(t('Enter a whole number'));
    else if(input.validity.rangeUnderflow||input.validity.rangeOverflow)input.setCustomValidity(t('Enter a number from {min} to {max}', {min: input.min, max: input.max}));
  }
}
function updateHints(){
  const input=form.elements.heartbeat_interval_seconds, seconds=Number(input.value)*3;
  $('#threshold').textContent=input.value&&input.checkValidity()?(t('The server is considered unavailable after {seconds} seconds without VPN status updates.', {seconds})):'';
}
function readConfig(){
  const values=Object.fromEntries(new FormData(form));
  for(const key of numericFields)values[key]=Number(values[key]);
  return values;
}
function summary(c){return [ ["Domain",c.domain],["Service name",c.name],["Time zone",c.timezone],["Release",lastState?.release||''],["Detailed VPN history",t('{count} days', {count:c.telemetry_retention_days})],["Availability history",t('{count} days', {count:c.availability_retention_days})],["Detailed statistics",t('{count} days', {count:c.traffic_retention_days})],["Statistics collection",t('{count} sec', {count:c.telemetry_interval_seconds})],["VPN health checks",t('{count} sec', {count:c.heartbeat_interval_seconds})],["Public placeholder HTML",c.blank_page_html||t("Default placeholder")] ].map(([label,value])=>t(label)+': '+value).join('\n');}
const names={reserve:"Reserve directories",packages:"System packages",download:"Download and verify releases",files:"Keys and configuration",services:"Start services",health:"Check service and HTTPS"};
const statuses={pending:"Pending",running:"Running",done:"Done",error:"Error"};
const descriptions={reserve:"Preparing directories and checking permissions.",packages:"Installing required system packages.",download:"Downloading the selected release and verifying its files.",files:"Saving service settings and creating keys.",services:"Configuring and starting services.",health:"Checking service availability and the secure connection."};
let renderedSteps='', configInitialized=false;
function progress(s){
  $('#progress-name').textContent=s.config.name;
  $('#progress-domain').textContent=s.config.domain==='auto'?t("Detected automatically"):s.config.domain;
  $('#progress-status').textContent=t(statuses[s.status]||s.status);
  $('#progress-status').className=s.status;
  const done=s.steps.filter(st=>st.status==='done').length;
  $('#progress-count').textContent=t('{done} of {total} steps completed', {done, total:s.steps.length});
  const seconds=Math.max(0,Math.floor(((s.finished_at_ms||Date.now())-s.started_at_ms)/1000));
  $('#elapsed').textContent=s.started_at_ms?(s.status==='running'?(t('Elapsed')+' '):(t('Duration')+' '))+(seconds>=3600?Math.floor(seconds/3600)+(' '+t('h')+' '):'')+(seconds>=60?Math.floor(seconds%3600/60)+(' '+t('min')+' '):'')+seconds%60+(' '+t('sec')):'';
  const signature=i18n.locale+JSON.stringify(s.steps);
  if(signature===renderedSteps)return;
  renderedSteps=signature;
  const list=$('#steps');list.replaceChildren();
  for(const st of s.steps){
    const li=document.createElement('li');li.className=st.status;
    if(st.status==='running')li.setAttribute('aria-current','step');
    const marker=document.createElement('span');marker.className='step-marker';marker.setAttribute('aria-hidden','true');
    marker.textContent=st.status==='done'?'✓':st.status==='error'?'×':'';
    const content=document.createElement('div');content.className='step-content';
    const title=document.createElement('strong');title.textContent=t(names[st.name]||st.name);content.append(title);
    if(st.error||st.status==='running'){
      const detail=document.createElement('p');detail.textContent=t(st.error||descriptions[st.name]||'');detail.className=st.error?'step-error':'step-description';content.append(detail);
    }
    const status=document.createElement('span');status.className='step-status';status.textContent=t(statuses[st.status]||st.status);
    li.append(marker,content,status);list.append(li);
  }
}
function message(v){lastMessage=v;$('#message').textContent=t(v.trim());}
async function api(path,body){const r=await fetch('/api/'+path,{method:body===undefined?'GET':'POST',headers:{'Content-Type':'application/json',...(session?{Authorization:'Bearer '+session}:{})},body:body===undefined?undefined:JSON.stringify(body)});const text=await r.text();let data;try{data=JSON.parse(text);}catch{data={};}if(!r.ok){if(data.fields)for(const [k,v]of Object.entries(data.fields)){const el=document.querySelector('[data-error="'+k+'"]');if(el){el.dataset.i18n=v;el.textContent=t(v);}}if(data.checks)checks(data.checks);throw Error(data.fields?"Correct the highlighted fields":data.checks?"Resolve the failed checks":text);}return data;}
function checks(items){lastChecks=items;const box=$('#checks');box.replaceChildren();for(const c of items){const p=document.createElement('p');p.className=c.level;p.textContent=t(c.name)+': '+t(c.message);box.append(p);}}
function link(id,url){const el=$(id);try{const u=new URL(url);if(u.protocol!=='https:')throw Error();el.href=u.href;}catch{el.removeAttribute('href');}}
async function poll(){try{const s=await api('state');lastState=s;$('#release').textContent=s.release;if(!configInitialized){for(const [key,value] of Object.entries(s.config)){if(form.elements[key])form.elements[key].value=value;}configInitialized=true;updateHints();}form.hidden=s.status!=='draft';$('#progress').hidden=s.status==='draft';$('#retry').hidden=s.status!=='error';if(s.status!=='draft'){$('#review').hidden=true;config=s.config;}if(s.status!=='draft')progress(s);if(s.result){const r=s.result;$('#result').hidden=false;link('#open',r.url);link('#register',r.invite.URL);$('#invite').textContent=r.invite.Code;$('#expiry').textContent=t("Expires")+' '+new Date(r.invite.ExpiresAt).toLocaleString(i18n.locale);$('#key').textContent=r.keyPath;$('#health').textContent=r.healthy?t("LazGate and HTTPS checks passed."):'';}timer=setTimeout(poll,2000);}catch(e){message(e.message);}}
form.addEventListener('input',()=>{validateInputs();$('#review').hidden=true;for(const e of document.querySelectorAll('[data-error]')){e.textContent='';delete e.dataset.i18n;}updateHints();});
form.addEventListener('submit',async e=>{e.preventDefault();message('');validateInputs();if(!form.reportValidity())return;if(new TextEncoder().encode(form.elements.blank_page_html.value).length>65536){$('[data-error="blank_page_html"]').textContent=t("Placeholder HTML must not exceed 64 KiB");return;}const button=form.querySelector('button');button.disabled=true;try{config=readConfig();const checked=await api('check',config);const c=checked.checks;checks(c);config=checked.config;if(Object.keys(checked.fields||{}).length)throw Error("Correct the highlighted fields");if(!c.some(x=>x.level==='error')){$('#summary').textContent=summary(config);$('#review').hidden=false;}}catch(e){message(e.message);}finally{button.disabled=false;}});
async function start(){message('');try{await api('start',config);clearTimeout(timer);await poll();}catch(e){message(e.message);}}
$('#start').onclick=start;$('#retry').onclick=start;
$('#finish').onclick=async()=>{try{await api('finish',{});clearTimeout(timer);sessionStorage.removeItem('lazgate-installer-session');message("The installer has closed. LazGate is still running.");}catch(e){message(e.message);}};
async function authenticate(){try{clearTimeout(timer);message('');const secret=location.hash.slice(1);history.replaceState(null,'',location.pathname);if(secret){const s=await api('session',{secret});session=s.session;sessionStorage.setItem('lazgate-installer-session',session);}if(!session)throw Error("Run the local script to access the installer.");await poll();}catch(e){message(e.message);}}
window.addEventListener('hashchange',authenticate);
function renderLanguage(){
  i18n.render();validateInputs();updateHints();checks(lastChecks);message(lastMessage);
  if(config)$('#summary').textContent=summary(config);
  if(lastState&&lastState.status!=='draft')progress(lastState);
  if(lastState?.result){const r=lastState.result;$('#expiry').textContent=t("Expires")+' '+new Date(r.invite.ExpiresAt).toLocaleString(i18n.locale);$('#health').textContent=r.healthy?t("LazGate and HTTPS checks passed."):'';}
}
$('#language').value=i18n.preference;
$('#language').onchange=()=>{i18n.apply($('#language').value);renderLanguage();};
window.addEventListener('languagechange',()=>{if(i18n.preference==='system')renderLanguage();});
$('#theme').value=window.installerTheme.preference;
$('#theme').onchange=()=>window.installerTheme.apply($('#theme').value);
renderLanguage();
authenticate();
