'use strict';
const $=s=>document.querySelector(s), form=$('#config');
const i18n=window.installerI18n, t=i18n.t;
let lastState, lastCheckAttempts=[], lastChecks=[], lastMessage='';
let stage=0, checking=false, checkPassed=false, starting=false, defaultPlaceholder='';
let session=sessionStorage.getItem('lazgate-installer-session'), config, timer;
const numericFields=['telemetry_retention_days','availability_retention_days','traffic_retention_days','telemetry_interval_seconds','heartbeat_interval_seconds'];
const zoneList=$('#timezone-list'), customZone=$('#timezone-input');
function setZoneMode(){
  $('#zone-toggle').textContent=zoneList.selectedOptions[0]?.textContent || '';
  const custom=zoneList.value==='custom';
  $('#custom-zone').hidden=!custom;
  customZone.disabled=!custom;
}
function populateZones(current){
  const zones=new Set(['UTC','Europe/Moscow','Europe/Berlin','America/New_York',...(Intl.supportedValuesOf?.('timeZone') ?? [])]);
  if(current)zones.add(current);
  zoneList.replaceChildren(...[...zones].sort().map(zone=>new Option(zone,zone)));
  const other=new Option(t('Enter an IANA time zone'),'custom');
  other.dataset.i18n='Enter an IANA time zone';
  zoneList.add(other);
  zoneList.value=current || 'UTC';
  setZoneMode();
}
zoneList.addEventListener('change',setZoneMode);
const zoneToggle=$('#zone-toggle');
let zoneBeforeOpen='';
function closeZones(restoreFocus=false){
  zoneList.hidden=true;zoneToggle.setAttribute('aria-expanded','false');
  if(restoreFocus)zoneToggle.focus();
}
function openZones(){
  zoneBeforeOpen=zoneList.value;zoneList.hidden=false;zoneToggle.setAttribute('aria-expanded','true');zoneList.focus();
  zoneList.selectedOptions[0]?.scrollIntoView?.({block:'nearest'});
}
zoneToggle.onclick=()=>zoneList.hidden?openZones():closeZones(true);
zoneToggle.onkeydown=event=>{if(event.key==='ArrowDown'){event.preventDefault();openZones()}};
zoneList.onclick=()=>{setZoneMode();closeZones(true)};
zoneList.onkeydown=event=>{
  if(event.key==='Escape'){event.preventDefault();zoneList.value=zoneBeforeOpen;setZoneMode();closeZones(true)}
  if(event.key==='Enter'){event.preventDefault();setZoneMode();closeZones(true)}
};
zoneList.onblur=event=>{if(event.relatedTarget!==zoneToggle)closeZones()};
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
  $('#threshold').textContent=input.value&&input.checkValidity()?(t('If the panel receives no VPN status reports for {seconds} seconds, it marks the server as unavailable.', {seconds})):'';
}
function readConfig(){
  const values=Object.fromEntries(new FormData(form));
  if(zoneList.value==='custom')values.timezone=customZone.value.trim();
  for(const key of numericFields)values[key]=Number(values[key]);
  if(form.elements.enable_ufw.checked)values.enable_ufw=true;
  else delete values.enable_ufw;
  return values;
}
function summary(c){
  const items=[["Domain",c.domain==='auto'?t("Detected automatically"):c.domain],["Service name",c.name],["Time zone",c.timezone],["Release",lastState?.release||''],["Detailed VPN history",t('{count} days',{count:c.telemetry_retention_days})],["Availability history",t('{count} days',{count:c.availability_retention_days})],["Detailed statistics",t('{count} days',{count:c.traffic_retention_days})],["Statistics collection",t('{count} sec',{count:c.telemetry_interval_seconds})],["VPN health checks",t('{count} sec',{count:c.heartbeat_interval_seconds})],["Public placeholder HTML",t(c.blank_page_html&&c.blank_page_html!==defaultPlaceholder?"Custom placeholder":"Default placeholder")]];
  if(c.enable_ufw)items.push(['UFW',t($('#ufw-action').dataset.i18n)]);
  const box=$('#summary');box.replaceChildren();
  for(const [label,value] of items){const dt=document.createElement('dt'),dd=document.createElement('dd');dt.textContent=t(label);dd.textContent=value;box.append(dt,dd);}
}
function showStage(value,focus=false){
  stage=value;
  form.hidden=stage!==0;
  $('#review').hidden=stage!==1;
  $('#verification').hidden=stage!==2;
  $('#progress').hidden=stage!==3;
  for(const item of document.querySelectorAll('[data-stage]')){
    const i=Number(item.dataset.stage),done=i<stage&&(i!==2||checkPassed)||i===3&&lastState?.status==='done';
    item.classList.toggle('complete',done);item.classList.toggle('current',i===stage);
    if(i===stage)item.setAttribute('aria-current','step');else item.removeAttribute('aria-current');
    item.querySelector('.wizard-marker').textContent=done?'✓':String(i+1);
  }
  $('#start').disabled=!checkPassed||checking||starting;
  $('#check').disabled=checking;
  $('#checks-back').disabled=checking||starting;
  $('#check-again').disabled=checking||starting;
  if(focus){const target=[form,$('#review'),$('#verification'),$('#progress')][stage];target.tabIndex=-1;target.focus();target.scrollIntoView?.({block:'start'});}
}
function renderCheckState(){
  $('#check-state').textContent=t(checking?"Checking server and settings…":checkPassed?"Checks passed. You can start installation.":"Resolve the errors or return to settings, then run the checks again.");
}
async function runChecks(){
  if(checking||starting)return;
  checking=true;checkPassed=false;checks([]);message('');showStage(2,true);renderCheckState();
  try{
    const checked=await api('check',config);
    reviewedUFW=checked.ufw_review||'';
    lastCheckAttempts=checked.check_attempts || [];
    checks(checked.checks||[]);
    if(Object.keys(checked.fields||{}).length)throw Error("Correct the highlighted fields");
    checkPassed=lastChecks.length>0&&!lastChecks.some(x=>x.level==='error');
    if(checkPassed){config=checked.config;summary(config);}
  }catch(e){message(e.message);}
  finally{checking=false;showStage(2);renderCheckState();}
}
const names={ufw:'UFW activation',reserve:"Reserve directories",packages:"System packages",download:"Download and verify releases",files:"Keys and configuration",services:"Start services",health:"Check service and HTTPS"};
const statuses={pending:"Pending",running:"Running",done:"Done",error:"Error"};
const descriptions={reserve:"Preparing directories and checking permissions.",packages:"Installing required system packages.",download:"Downloading the selected release and verifying its files.",files:"Saving service settings and creating keys.",services:"Configuring and starting services.",health:"Checking service availability and the secure connection."};
let renderedSteps='', configInitialized=false;
const disclosureChoices = new Map();
function journalDisclosure(key, title, expanded=false){
  const block=document.createElement('details'), summary=document.createElement('summary');
  block.open=disclosureChoices.get(key) ?? expanded;
  summary.textContent=title;
  summary.addEventListener('click',()=>disclosureChoices.set(key,!block.open));
  block.append(summary);
  return block;
}
function journalText(parent,tag,text){
  const element=document.createElement(tag);element.textContent=text;parent.append(element);return element;
}
function renderAttempts(section,step){
  for(const [index,attempt] of (step.attempts || []).entries()){
    const key=step.name+'/'+index;
    const when=ms=>new Date(ms).toLocaleString(i18n.locale);
    const attemptBox=journalDisclosure(key,t('Attempt {number}',{number:index+1})+' · '+when(attempt.started_at_ms)+' · '+t(statuses[attempt.status]),['running','error'].includes(attempt.status));
    attemptBox.className='journal-attempt';
    if(attempt.finished_at_ms)journalText(attemptBox,'small',[t('End time')+' '+when(attempt.finished_at_ms),t('Duration')+' '+Math.round((attempt.finished_at_ms-attempt.started_at_ms)/1000)+' '+t('sec')].join(' · '));
    if(attempt.error)journalText(attemptBox,'p',t(attempt.error)).className='step-error';
    for(const [n,action] of attempt.actions.entries()){
      const card=document.createElement('article');
      card.className='journal-action';
      journalText(card,'small',[attempt.host || 'VPS','root',action.kind].join(' · '));
      journalText(card,'strong',t(action.name)+' · '+t(statuses[action.status]));
      if(action.error)journalText(card,'p',t(action.error)).className='step-error';
      const command=journalDisclosure(key+'/'+n+'/command',t('Full command'));
      journalText(command,'pre',action.kind==='Bash'?action.command:t(action.command));
      const result=journalDisclosure(key+'/'+n+'/result',t('Result'));
      if(action.exit_code!=null)journalText(result,'span',t('Exit code')+' '+action.exit_code);
      if(action.packages?.length)journalText(result,'p',t('Packages processed')+' · '+action.packages.join(', '));
      if(action.output)journalText(result,'pre',t(action.output));
      if(action.private_output)journalText(result,'small',t('Additional output is in diagnostic.private.log on the VPS.'));
      if(action.error)journalText(result,'p',t(action.error));
      if(action.exit_code==null && !action.output && !action.error)journalText(result,'span',t(statuses[action.status]));
      card.append(command,result);
      const timing=[t('Start time')+' '+when(action.started_at_ms)];
      if(action.finished_at_ms)timing.push(t('End time')+' '+when(action.finished_at_ms),t('Duration')+' '+Math.round((action.finished_at_ms-action.started_at_ms)/1000)+' '+t('sec'));
      journalText(card,'small',timing.join(' · '));
      attemptBox.append(card);
    }
    section.append(attemptBox);
  }
}
function progress(s){
  $('#progress-name').textContent=s.config.name;
  $('#progress-domain').textContent=s.config.domain==='auto'?t("Detected automatically"):s.config.domain;
  $('#progress-status').textContent=t(statuses[s.status]||s.status);
  $('#progress-status').className=s.status;
  const done=s.steps.filter(st=>st.status==='done').length;
  $('#progress-count').textContent=t('{done} of {total} steps completed', {done, total:s.steps.length});
  const seconds=Math.max(0,Math.floor(((s.finished_at_ms||Date.now())-s.started_at_ms)/1000));
  $('#elapsed').textContent=s.started_at_ms?(s.status==='running'?(t('Elapsed')+' '):(t('Duration')+' '))+(seconds>=3600?Math.floor(seconds/3600)+(' '+t('h')+' '):'')+(seconds>=60?Math.floor(seconds%3600/60)+(' '+t('min')+' '):'')+seconds%60+(' '+t('sec')):'';
  const signature=i18n.locale+JSON.stringify([s.steps,s.check_attempts]);
  if(signature===renderedSteps)return;
  renderedSteps=signature;
  const list=$('#steps');list.replaceChildren();
  if(s.check_attempts?.length){
    const row=document.createElement('li'), history=document.createElement('div');
    history.className='step-content';
    const checkStatus=s.check_attempts.at(-1).status;
    row.className=checkStatus;
    const marker=journalText(row,'span',checkStatus==='done'?'✓':checkStatus==='error'?'×':'');
    marker.className='step-marker';marker.setAttribute('aria-hidden','true');
    journalText(history,'strong',t('Checks'));
    renderAttempts(history,{name:'preflight',attempts:s.check_attempts});
    row.append(history);list.append(row);
  }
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
    renderAttempts(content,st);
    li.append(marker,content,status);list.append(li);
  }
}
function message(v){lastMessage=v;$('#message').textContent=t(v.trim());}
let reviewedUFW='';
async function api(path,body){const r=await fetch('/api/'+path,{method:body===undefined?'GET':'POST',signal:(path==='state'||path==='session')?AbortSignal.timeout(6000):undefined,headers:{'Content-Type':'application/json',...(session?{Authorization:'Bearer '+session}:{}),...(path==='start' && reviewedUFW?{'X-Lazgate-UFW-Review':reviewedUFW}:{})},body:body===undefined?undefined:JSON.stringify(body)});const text=await r.text();let data;try{data=JSON.parse(text);}catch{data={};}if(!r.ok){if(data.fields)for(const [k,v]of Object.entries(data.fields)){const el=document.querySelector('[data-error="'+k+'"]');if(el){el.dataset.i18n=v;el.textContent=t(v);}}if(data.checks)checks(data.checks);throw Object.assign(Error(data.fields?"Correct the highlighted fields":data.checks?"Resolve the failed checks":text),{status:r.status});}return data;}
function transient(error){
  return error instanceof TypeError || error.name==='TimeoutError' || error.status>=500 || error.status===408 || error.status===429;
}
const retryNotice='The wizard is temporarily unavailable. Retrying…';
function firewallPlan(plan, applied=false){
  const list=document.createElement('ul');
  const add=text=>{const li=document.createElement('li');li.textContent=text;list.append(li);};
  const policy=plan.policies;
  add(`INPUT ${policy.incoming} · OUTPUT ${policy.outgoing} · FORWARD ${policy.routed}`);
  for(const entry of plan.entries){
    const status=entry.disposition==='needs-allow'?(applied?'Permission added':'Add permission'):entry.disposition==='default-allows'?'Allowed by policy':'Already allowed';
    const direction=entry.direction==='outgoing'?'OUTPUT':entry.direction==='routed'?'FORWARD':'INPUT';
    const source=entry.source||t('any address'), destination=entry.destination||t('any address');
    const protocol=entry.transport?.toUpperCase()||t('any protocol');
    const service=entry.port?protocol+'/'+entry.port:protocol;
    const from=[entry.input_interface,source].filter(Boolean).join(' ');
    const to=[entry.output_interface,destination].filter(Boolean).join(' ');
    let purpose=entry.reason;
    if(purpose==='managed Caddy listener')purpose=entry.port===80?'HTTP access and certificate issuance':'HTTPS access to the panel';
    add(`${t(status)} · ${t(purpose || '')} · ${direction} · IPv${entry.family} ${service} · ${from} → ${to}`);
  }
  return list;
}
function checks(items){lastChecks=items;const box=$('#checks');box.replaceChildren();for(const c of items){const row=document.createElement('div');row.className='check-row '+c.level;const marker=document.createElement('span');marker.className='check-marker';marker.textContent=c.level==='ok'?'✓':c.level==='error'?'×':'!';marker.setAttribute('aria-hidden','true');const content=document.createElement('div'),title=document.createElement('strong'),detail=document.createElement('p');title.textContent=t(c.name);detail.textContent=t(c.message);content.append(title,detail);if(c.plan)content.append(firewallPlan(c.plan));row.append(marker,content);box.append(row);}if(items.length)renderAttempts(box,{name:'preflight',attempts:lastCheckAttempts});}
function link(id,url){const el=$(id);try{const u=new URL(url);if(u.protocol!=='https:')throw Error();el.href=u.href;}catch{el.removeAttribute('href');}}
let disconnected=false;
function renderConnection(){
  const notice=$('#connection');
  notice.hidden=!disconnected;
  if(disconnected)notice.textContent=t('Connection to the local SSH launcher was lost. If you closed install.sh or install.cmd, run it again and open the wizard from that window.');
}
const ufwLabels={
  preparing:'Preparing UFW verification.',
  restore_failed:'The server could not finish restoring UFW. It will retry automatically.',
  restoring:'SSH verification did not complete. Restoring UFW.',
  rolled_back:'SSH verification did not complete. UFW was restored.',
  confirmed:'The launcher verified a new SSH connection. UFW is active.',
  already_active:'UFW is active.',
  failed:'UFW preparation failed. See diagnostic.private.log.'
};
let countdownEnd=0;
function renderUFW(){
  const receipt=lastState?.ufw, el=$('#ufw-result');
  el.hidden=!receipt;
  if(!receipt)return;
  if(receipt.phase==='waiting'||receipt.phase==='preparing'){
    const left=Math.max(0,Math.ceil((countdownEnd-Date.now())/1000));
    el.textContent=left?t('Waiting for the launcher to verify a new SSH connection. Time left: {seconds} s.',{seconds:left}):
      t('SSH verification time has expired. Reconnect to see the recovery result.');
  }else if(['rolled_back','restoring','restore_failed'].includes(receipt.phase) && receipt.verified?.includes('management_ssh')){
    const actions={ownership:'Record UFW rule ownership',ssh_key_cleanup:'Remove the temporary SSH key',confirmation:'Save UFW confirmation',ufw_rules:'Verify UFW rules',listener:'Verify listeners',vpn_paths:'VPN connectivity',panel_http:'Panel HTTP',public_https:'Public HTTPS',agent_grpc_tls:'Local agent gRPC TLS'};
    const recovery={restoring:'Restoring UFW.',rolled_back:'UFW changes were restored.',restore_failed:ufwLabels.restore_failed};
    el.textContent=[t('The launcher verified a new SSH connection.'),receipt.failed_check?t('Failed step: {step}.',{step:t(actions[receipt.failed_check]||receipt.failed_check)}):'',t(recovery[receipt.phase])].filter(Boolean).join(' ');
  }else if(receipt.phase==='rolled_back' && receipt.reason==='network_check_failed'){
    const checks={listener:'TCP/UDP',ufw_rules:'UFW',panel_http:'Panel HTTP',public_https:'Public HTTPS',agent_grpc_tls:'Local agent gRPC TLS',vpn_paths:'VPN connectivity'};
    el.textContent=t('The {check} check failed. UFW was restored.',{check:t(checks[receipt.failed_check])});
  }else if(receipt.phase==='rolled_back' && receipt.reason==='apply_failed'){
    el.textContent=t('UFW activation failed. Its changes were restored.');
  }else el.textContent=t(ufwLabels[receipt.phase]||receipt.phase);
  if(receipt.unobserved) el.textContent+=' '+t('Traffic not yet confirmed')+': '+receipt.unobserved;
  if(receipt.phase==='confirmed' && receipt.verified?.includes('agent_grpc_tls')){
    el.textContent+=' '+t('Panel HTTP, public HTTPS and the local agent TLS connection with HTTP/2 were verified.');
  }
  if(receipt.phase==='rolled_back' && receipt.package_installed){
    el.textContent+=' '+t('The UFW package installed by the wizard remains installed and inactive.');
  }
}
setInterval(renderUFW,1000);
let pollGeneration=0;
async function poll(generation=++pollGeneration){
  clearTimeout(timer);
  try{
    const s=await api('state');
    if(generation!==pollGeneration)return;
    if(lastMessage===retryNotice)message('');
    lastState=s;
    disconnected=s.launcher_online===false;
    renderConnection();
    if(['preparing','waiting'].includes(s.ufw?.phase)){
      countdownEnd=Date.now()+Math.max(0,s.ufw.deadline-s.server_time)*1000;
    }
    renderUFW();
    if(s.ufw?.plan){
      const plan=$('#ufw-applied-plan');
      const applied=s.ufw.phase==='confirmed';
      const key=[s.ufw.id,i18n.locale,applied].join('/');
      if(plan.dataset.applied!==String(applied)){
        plan.open=applied;
        plan.dataset.applied=String(applied);
      }
      if(plan.dataset.rendered!==key){
        plan.querySelector('summary').textContent=t(applied?'UFW configuration after activation':'UFW activation plan');
        plan.querySelector('summary').dataset.i18n=applied?'UFW configuration after activation':'UFW activation plan';
        plan.querySelector('div').replaceChildren(firewallPlan(s.ufw.plan,applied));
        plan.dataset.rendered=key;
      }
      plan.hidden=false;
    }
    $('#release').textContent=s.release;
    if(!configInitialized){
      defaultPlaceholder=s.config.blank_page_html||'';
      for(const [key,value] of Object.entries(s.config)){
        if(key==='timezone')populateZones(value);
        else if(key==='enable_ufw')form.elements.enable_ufw.checked=value===true;
        else if(form.elements[key])form.elements[key].value=value;
      }
      const active=s.initial_ufw==='active';
      $('#ufw-heading').hidden=active;
      $('#ufw-option').hidden=active;
      if(active || s.initial_ufw==='absent')form.elements.enable_ufw.checked=false;
      const action=$('#ufw-action');
      action.dataset.i18n=s.initial_ufw==='absent'?'Install and enable UFW on this VPS':'Enable UFW on this VPS';
      action.textContent=t(action.dataset.i18n);
      configInitialized=true;
      validateInputs();
      updateHints();
    }
    if(s.status==='draft'){
      showStage(stage);
    }else{
      checkPassed=true;
      showStage(3);
      $('#review').hidden=true;
      config=s.config;
      progress(s);
    }
    $('#retry').hidden=s.status!=='error';
    if(s.result){
      $('#finish').disabled=['preparing','waiting','restoring','restore_failed'].includes(s.ufw?.phase) || s.external_grpc==='checking' || (s.external_grpc==='pending' && s.launcher_online);
      const r=s.result;
      $('#result').hidden=false;
      link('#open',r.url);
      link('#register',r.invite.URL);
      $('#invite').textContent=r.invite.Code;
      $('#expiry').textContent=t("Expires")+' '+new Date(r.invite.ExpiresAt).toLocaleString(i18n.locale);
      $('#key').textContent=r.keyPath;
      const grpcMessages={pending:'Waiting for the launcher to check the public gRPC port.',checking:'Checking the public gRPC port from the launcher.',verified:'Public gRPC port 9443 verified (TLS and HTTP/2).',failed:'The launcher could not verify public gRPC port 9443. Check DNS, firewall and TLS.'};
      $('#retry-grpc').hidden=s.external_grpc!=='failed';
      const familyList=items=>items.map(f=>'IPv'+f).join(', ');
      const check=s.grpc_save_error?'Could not save the gRPC check result.':s.grpc_dns_failed?'Could not resolve the panel domain.':Array.isArray(s.grpc_dns)&&!s.grpc_dns.length?'No A or AAAA record for the panel domain.':grpcMessages[s.external_grpc];
      const details=check?[t(check)+(s.external_grpc_family?' · IPv'+s.external_grpc_family:'')]:[];
      if(s.grpc_save_error)details.push(s.grpc_save_error);
      if(r.grpc_families?.length)details.push(t('Server listener: {families}',{families:familyList(r.grpc_families)}));
      if(Array.isArray(s.grpc_dns)){
        const records=s.grpc_dns.map(f=>f===4?'A':'AAAA');
        if(records.length===1)records.push(t(s.grpc_dns[0]===4?'no AAAA record':'no A record'));
        details.push(t('DNS on the VPS: {records}',{records:records.join(', ')||'—'}));
      }
      if(s.grpc_verified?.length)details.push(t('Verified from launcher: {families}',{families:familyList(s.grpc_verified)}));
      const targets=$('#grpc-targets');
      const labels={pending:'Waiting for address check',verified:'TLS and HTTP/2 verified',failed:'TLS or HTTP/2 check failed'};
      targets.replaceChildren(...(s.grpc_targets||[]).map(target=>{
        const item=document.createElement('li');
        const family=target.address.includes(':')?'IPv6':'IPv4';
        item.textContent=family+' · '+target.address+' — '+t(labels[target.status]);
        return item;
      }));
      targets.hidden=!targets.childElementCount;
      $('#grpc-health').textContent=details.join(' · ');
      $('#health').textContent=r.healthy?t("LazGate and HTTPS checks passed."):'';
    }
  }catch(e){
    if(generation!==pollGeneration)return;
    if(transient(e)){
      message(retryNotice);
      if(!e.status){disconnected=true;renderConnection();}
    }else{
      message(e.message);
      return;
    }
  }
  timer=setTimeout(()=>poll(generation),2000);
}
form.addEventListener('input',()=>{validateInputs();checkPassed=false;for(const e of document.querySelectorAll('[data-error]')){e.textContent='';delete e.dataset.i18n;}updateHints();});
form.addEventListener('submit',e=>{
  e.preventDefault();message('');validateInputs();if(!form.reportValidity())return;
  if(new TextEncoder().encode(form.elements.blank_page_html.value).length>65536){$('[data-error="blank_page_html"]').textContent=t("Placeholder HTML must not exceed 64 KiB");return;}
  config=readConfig();checkPassed=false;summary(config);showStage(1,true);
});
form.elements.enable_ufw.addEventListener('change',()=>{
  config=readConfig();checkPassed=false;reviewedUFW='';summary(config);
});
$('#review-back').onclick=()=>{checkPassed=false;showStage(0,true);};
$('#checks-back').onclick=()=>{checkPassed=false;message('');showStage(1,true);};
$('#check').onclick=runChecks;$('#check-again').onclick=runChecks;
async function start(){
  if(starting||checking||stage===2&&!checkPassed)return;
  starting=true;showStage(stage);$('#retry').disabled=true;message('');
  try{await api('start',config);checkPassed=true;clearTimeout(timer);await poll();}
  catch(e){message(e.message);if(stage===2){checkPassed=false;renderCheckState();}}
  finally{starting=false;showStage(stage);$('#retry').disabled=false;}
}
$('#start').onclick=start;$('#retry').onclick=start;
$('#retry-grpc').onclick=async()=>{
  const button=$('#retry-grpc');
  button.disabled=true;
  try{await api('grpc/retry',{});await poll();}
  catch(e){message(e.message);}
  finally{button.disabled=false;}
};
$('#finish').onclick=async()=>{try{await api('finish',{});++pollGeneration;clearTimeout(timer);sessionStorage.removeItem('lazgate-installer-session');message("The installer has closed. LazGate is still running.");}catch(e){message(e.message);}};
let pendingSecret='';
async function authenticate(){
  const generation=++pollGeneration;
  clearTimeout(timer);
  if(location.hash){
    pendingSecret=location.hash.slice(1);
    history.replaceState(null,'',location.pathname+location.search);
  }
  try{
    message('');
    if(pendingSecret){
      const result=await api('session',{secret:pendingSecret});
      if(generation!==pollGeneration)return;
      pendingSecret='';
      session=result.session;
      sessionStorage.setItem('lazgate-installer-session',session);
    }
    if(!session)throw Error('Run the local script to access the installer.');
    await poll(generation);
  }catch(e){
    if(generation!==pollGeneration)return;
    if(pendingSecret && transient(e)){
      message(retryNotice);
      timer=setTimeout(authenticate,2000);
    }else{
      pendingSecret='';
      message(e.message);
    }
  }
}
window.addEventListener('hashchange',authenticate);
function renderLanguage(){
  i18n.render();setZoneMode();renderConnection();validateInputs();updateHints();checks(lastChecks);message(lastMessage);
  if(config)summary(config);
  showStage(stage);renderCheckState();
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
