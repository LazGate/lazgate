<script setup lang="ts">
import { domainLabel } from "@shared/domainname";
import { message as contextualMessage } from '@shared/uiText';

import { computed, inject, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElMessageBox, ElOption, ElSelect, ElSkeleton, ElTableColumn, ElTooltip, type FormInstance } from 'element-plus';
import { Plus, Pencil, Trash2, ShieldCheck, RefreshCw } from '@lucide/vue';
import AppTable from '@shared/AppTable';
import { uiText } from '@shared/uiText';
import { APIError } from '@shared/api';
import { publicError } from '@shared/error';
import { formatDateTime } from '@shared/datetime';
import serverDiagnostics from '@shared/locales/serverDiagnostics.json';
import { generateSubdomain } from '@shared/subdomainGenerator';
import { adminContext } from '../context';

interface Entry { id: string; name: string; provider: string; domain: string; subdomain: string; checked_ms: number }
interface Provider { id: string; name: string; domains: string[]; existing_domain?: boolean }
const session = inject(adminContext)!;
const { t, locale } = useI18n();
const rows = ref<Entry[]>([]), providers = ref<Provider[]>([]), selected = ref('');
const loading = ref(true), loaded = ref(false), busy = ref(false), editing = ref(false), error = ref(''), dialogError = ref('');
const checkErrors = reactive<Record<string,string>>({});
const fieldErrors = reactive({token:'',subdomain:''});
const form = ref<FormInstance>();
const draft = reactive({ id:'', name:'', provider:'dynv6', domain:'dynv6.net', subdomain:'', token:'' });
const generating = ref(false), generationError = ref('');
let generationRequest: AbortController | undefined;
function cancelGeneration() { generationRequest?.abort(); generationRequest=undefined; generating.value=false; }
function manualSubdomain() { cancelGeneration(); generationError.value=''; }
async function regenerateSubdomain() {
  cancelGeneration();
  const request=new AbortController();generationRequest=request;generating.value=true;generationError.value='';
  try {
    const value=await generateSubdomain(1,request.signal);
    if(generationRequest===request&&!request.signal.aborted&&editing.value&&!draft.id)draft.subdomain=value;
  } catch {
    if(generationRequest===request&&!request.signal.aborted)generationError.value="Could not generate a subdomain. Enter one manually or try again.";
  } finally { if(generationRequest===request){generationRequest=undefined;generating.value=false} }
}
watch(editing,value=>{if(!value){zoneRequest++;zonesBusy.value=false;cancelGeneration()}},{flush:'sync'});
const writable = computed(()=>session.can('settings:write'));
const provider = computed(()=>providers.value.find(p=>p.id===draft.provider));
const ownDomain = computed(()=>!!provider.value?.existing_domain);
const existingZone=ref(true), existingZones=ref<string[]>([]), zonesBusy=ref(false), zonesLoaded=ref(false);let zoneRequest=0;
async function loadExistingZones(){
 if(!draft.token)return;const request=++zoneRequest;zonesBusy.value=true;dialogError.value='';zonesLoaded.value=false;
 try{const response=await session.json<{zones:string[]}>('/ddns/zones',{method:'POST',body:{provider:draft.provider,token:draft.token}});if(request!==zoneRequest)return;existingZones.value=response.zones;zonesLoaded.value=true}
 catch(e){if(request===zoneRequest)dialogError.value=message(e)}finally{if(request===zoneRequest)zonesBusy.value=false}
}
function connectionMode(existing:boolean){cancelGeneration();existingZone.value=existing;draft.subdomain='';draft.domain=existing?'':provider.value?.domains[0]||'';if(!existing)void regenerateSubdomain()}
function chooseExistingZone(zone:string){cancelGeneration();existingZone.value=true;draft.domain=zone;draft.subdomain=''}
const accountDomains=ref<string[]>([]), domainsLoading=ref(false), domainsLoaded=ref(false);
let domainRequest:AbortController|undefined;
const domains = computed(()=>existingZone.value || draft.id ? [draft.domain] : ownDomain.value ? accountDomains.value : provider.value?.domains || []);
const tokenURLs:Record<string,string>={dynv6:'https://dynv6.com/keys',desec:'https://desec.io/tokens',cloudflare:'https://dash.cloudflare.com/profile/api-tokens',timeweb:'https://timeweb.cloud/my/api-keys'};
const tokenURL=computed(()=>tokenURLs[draft.provider]||'');
const tokenLabel=computed(()=>draft.id?uiText("New token"):draft.provider==='dynv6'?uiText("dynv6 HTTP token"):uiText("API token"));
const zone = computed(()=>draft.subdomain.trim().toLowerCase() ? `${draft.subdomain.trim().toLowerCase()}.${draft.domain}` : existingZone.value ? draft.domain : '');
const controller = new AbortController();
const emit=defineEmits<{busy:[value:boolean]}>();
watch([busy,loading,domainsLoading],()=>emit('busy',busy.value||loading.value||domainsLoading.value),{immediate:true});
function clearDomains(){zoneRequest++;zonesBusy.value=false;zonesLoaded.value=false;existingZones.value=[];domainRequest?.abort();domainRequest=undefined;domainsLoading.value=false;domainsLoaded.value=false;accountDomains.value=[];if(!draft.id&&ownDomain.value)draft.domain=''}
watch(()=>draft.token,()=>{fieldErrors.token='';clearDomains()});
function changeProvider(){existingZone.value=['dynv6','desec'].includes(draft.provider);clearDomains();draft.token='';draft.domain=existingZone.value?'':provider.value?.domains[0]||'';dialogError.value='';form.value?.clearValidate()}
async function loadDomains(){
 if(!draft.token||domainsLoading.value)return;
 if(!(await form.value?.validateField('token').catch(()=>false)))return;
 domainRequest?.abort();const request=new AbortController();domainRequest=request;domainsLoading.value=true;dialogError.value='';
 try{const r=await session.json<{domains:string[]}>('/ddns/domains',{method:'POST',body:{provider:draft.provider,token:draft.token},signal:request.signal});if(request.signal.aborted)return;accountDomains.value=r.domains;domainsLoaded.value=true;if(r.domains.length===1)draft.domain=r.domains[0]!;}
 catch(e){if(!request.signal.aborted)dialogError.value=message(e)}finally{if(domainRequest===request)domainsLoading.value=false}
}
watch(()=>draft.subdomain,()=>{fieldErrors.subdomain=''});
function message(e:unknown) {
  if(e instanceof APIError && e.detail.startsWith('DDNS:')) return uiText(e.detail);
  return publicError(e,t);
}
const rules = computed(()=>({
  name:[{required:true, whitespace:true, message:uiText("Enter a name"), trigger:'blur'},{max:80,message:uiText("No more than 80 characters"),trigger:'blur'}],
  provider:[{required:true,message:uiText("Select a provider"),trigger:'change'}],
  domain:[{required:true,message:uiText("DDNS: select a provider domain"),trigger:'change'}],
  subdomain:[{validator:(_rule:unknown,value:string,callback:(e?:Error)=>void)=>{try{if(!existingZone.value)domainLabel(value);callback()}catch{callback(new Error(uiText("DDNS: select a connection and enter a valid subdomain")))}},trigger:'blur'}],
  token:[{validator:(_rule:unknown,value:string,callback:(e?:Error)=>void)=>callback((!draft.id&&!value)|| (value && (value.length>4096||/[\s\0]/.test(value))) ? new Error(uiText("DDNS: enter a valid token")):undefined),trigger:'blur'}],
}));
let fetching=false;
async function load(){
  if(fetching)return;
  fetching=true;
  loading.value=true;error.value='';
  try{const r=await session.json<{items:Entry[];default_id:string|null;providers:Provider[]}>('/ddns',{signal:controller.signal});rows.value=r.items;selected.value=r.default_id||'';providers.value=r.providers;loaded.value=true;}
  catch(e){if(!controller.signal.aborted)error.value=message(e)}finally{loading.value=false;fetching=false}
}
function edit(row?:Entry){
 existingZone.value=!row || row.subdomain==='';
  cancelGeneration();generationError.value='';
  clearDomains();
  Object.assign(draft,row ? {...row,token:''} : {id:'',name:'',provider:'dynv6',domain:'dynv6.net',subdomain:'',token:''});
  dialogError.value='';fieldErrors.token='';fieldErrors.subdomain='';editing.value=true;
  if(!row)draft.domain='';
}
async function save(){
  if(busy.value||!writable.value||!(await form.value?.validate().catch(()=>false)))return;
  cancelGeneration();
  busy.value=true;dialogError.value='';fieldErrors.token='';fieldErrors.subdomain='';
  try{
    await session.json(`/ddns${draft.id?'/'+draft.id:''}`,{method:draft.id?'PUT':'POST',body:{name:draft.name.trim(),provider:draft.provider,domain:draft.domain,subdomain:draft.subdomain.toLowerCase(),token:draft.token},signal:controller.signal});
    delete checkErrors[draft.id];draft.token='';editing.value=false;await load();
  }catch(e){if(!controller.signal.aborted){
    const detail=e instanceof APIError?e.detail:'';
    if(Object.hasOwn(serverDiagnostics.ddns,detail)&&detail.includes('токен'))fieldErrors.token=message(e);
    else if(Object.hasOwn(serverDiagnostics.ddns,detail)&&detail.includes('поддомен'))fieldErrors.subdomain=message(e);
    else dialogError.value=message(e);
  }}finally{busy.value=false}
}
async function choose(value:string){
  if(busy.value||!writable.value)return;
  busy.value=true;error.value='';
  try{await session.json('/ddns/default',{method:'PUT',body:{id:value||null},signal:controller.signal});selected.value=value}
  catch(e){if(!controller.signal.aborted)error.value=message(e)}finally{busy.value=false}
}
async function check(row:Entry){
  if(busy.value)return;busy.value=true;delete checkErrors[row.id];
  try{const entry=await session.json<Entry>(`/ddns/${row.id}/check`,{method:'POST',signal:controller.signal});Object.assign(row,entry)}
  catch(e){if(!controller.signal.aborted)checkErrors[row.id]=message(e)}finally{busy.value=false}
}
async function remove(row:Entry){
  try{await ElMessageBox.confirm(uiText("The connection will be removed from settings. The provider will keep the zone and its DNS records."),uiText("Remove DDNS connection?"),{confirmButtonText:uiText("Delete"),cancelButtonText:uiText("Cancel"),type:'warning'})}catch{return}
  busy.value=true;error.value='';
  try{await session.json(`/ddns/${row.id}`,{method:'DELETE',signal:controller.signal});delete checkErrors[row.id];await load()}
  catch(e){if(!controller.signal.aborted)error.value=message(e)}finally{busy.value=false}
}
onMounted(load);onUnmounted(()=>{cancelGeneration();draft.token='';controller.abort();domainRequest?.abort();emit('busy',false)});
defineExpose({load});
</script>
<template>
  <section class="ddns-settings">
    <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon class="form-error" />
    <ElSkeleton v-if="loading&&!loaded" :rows="4" animated />
    <template v-else>
      <ElForm label-position="top" @submit.prevent>
        <ElFormItem :label="uiText('DDNS for new servers')">
          <ElSelect :model-value="selected" :empty-values="[null,undefined]" :placeholder="uiText('Do not use')" :disabled="!writable||busy||loading" @update:model-value="choose">
            <ElOption value="" :label="uiText('Do not use')" />
            <ElOption v-for="row in rows" :key="row.id" :value="row.id" :label="`${row.name} (${[row.subdomain,row.domain].filter(Boolean).join('.')})`" />
          </ElSelect>
        </ElFormItem>
      </ElForm>
      <div class="table-toolbar"><ElButton v-if="writable" :icon="Plus" :disabled="busy||loading" @click="edit()">{{uiText("Add DDNS")}}</ElButton></div>
      <AppTable :data="rows" row-key="id">
        <ElTableColumn prop="name" :label="uiText(contextualMessage('Name', 'resource'))" min-width="150" />
        <ElTableColumn :label="uiText('Provider')" min-width="140"><template #default="{row}">{{providers.find(p=>p.id===row.provider)?.name||row.provider}}</template></ElTableColumn>
        <ElTableColumn :label="uiText('Domain')" min-width="220"><template #default="{row}">{{[row.subdomain,row.domain].filter(Boolean).join('.')}}</template></ElTableColumn>
        <ElTableColumn :label="uiText('Last check')" min-width="190"><template #default="{row}"><span v-if="checkErrors[row.id]" class="check-error">{{checkErrors[row.id]}}</span><span v-else>{{uiText("Access verified")}}<br /><span class="muted">{{formatDateTime(row.checked_ms,locale)}}</span></span></template></ElTableColumn>
        <ElTableColumn v-if="writable" :label="uiText('Actions')" width="176"><template #default="{row}"><div class="inline-actions">
          <ElTooltip :content="uiText('Check connection')"><ElButton :icon="ShieldCheck" :aria-label="uiText('Check connection')" :disabled="busy" @click="check(row as Entry)" /></ElTooltip>
          <ElTooltip :content="uiText('Edit')"><ElButton :icon="Pencil" :aria-label="uiText('Edit')" :disabled="busy" @click="edit(row as Entry)" /></ElTooltip>
          <ElTooltip :content="row.id===selected?uiText('DDNS: change the selection for new servers first'):uiText('Delete')"><span><ElButton :icon="Trash2" :aria-label="uiText('Delete')" :disabled="busy||row.id===selected" @click="remove(row as Entry)" /></span></ElTooltip>
        </div></template></ElTableColumn>
      </AppTable>
    </template>
    <ElDialog v-model="editing" :title="draft.id?uiText('Edit DDNS'):uiText('Connect DDNS')" class="application-dialog" destroy-on-close :close-on-click-modal="false" :close-on-press-escape="!busy" :show-close="!busy" @closed="draft.token=''">
      <ElForm ref="form" :model="draft" :rules="rules" label-position="top" :disabled="busy" @submit.prevent="save">
        <ElAlert v-if="dialogError" :title="dialogError" type="error" :closable="false" show-icon class="form-error" />
        <ElFormItem :label="uiText(contextualMessage('Name', 'resource'))" prop="name"><ElInput v-model="draft.name" maxlength="80" /></ElFormItem>
        <ElFormItem :label="uiText('Provider')" prop="provider"><ElSelect v-model="draft.provider" :disabled="!!draft.id" @change="changeProvider"><ElOption v-for="p in providers" :key="p.id" :value="p.id" :label="p.name" /></ElSelect></ElFormItem>
        <ElFormItem :label="tokenLabel" prop="token" :required="!draft.id" :error="fieldErrors.token"><ElInput v-model="draft.token" type="password" show-password autocomplete="new-password" data-lpignore="true" data-1p-ignore maxlength="4096" /></ElFormItem>
        <p v-if="draft.id" class="helper">{{uiText("A token is saved. Leave blank to keep it.")}}</p>
        <p v-if="draft.provider==='cloudflare'" class="helper">{{uiText("Token permissions: Zone:Read and DNS:Edit for the selected domain. The domain must use Cloudflare DNS.")}}</p>
        <p v-if="draft.provider==='timeweb'" class="helper">{{uiText("The token must allow domain and DNS management. The domain must use Timeweb Cloud DNS.")}}</p>
        <p v-if="draft.provider==='desec'" class="helper">{{uiText("New zone registration depends on provider availability and token permissions. Connect an existing zone to reuse a name.")}}</p>
        <p class="helper"><a :href="tokenURL" target="_blank" rel="noopener noreferrer">{{uiText("Get a token")}}</a></p>
        <ElButton v-if="ownDomain&&!draft.id" :icon="RefreshCw" :loading="domainsLoading" :disabled="!draft.token" @click="loadDomains">{{uiText("Load domains")}}</ElButton>
        <ElAlert v-if="domainsLoaded&&!accountDomains.length&&!draft.id" :title="uiText('No domains available. Check the token permissions and that the domain uses this provider\'s DNS.')" type="warning" :closable="false" class="form-error" />
        <template v-if="!draft.id && ['dynv6','desec'].includes(draft.provider)">
          <ElSelect data-testid="ddns-mode" aria-label="DDNS connection mode" :model-value="existingZone ? 'existing' : 'create'" @change="connectionMode($event==='existing')"><ElOption value="existing" :label="uiText('Connect existing zone')"/><ElOption value="create" :label="uiText('Create a new zone (if permitted)')"/></ElSelect>
          <ElFormItem v-if="existingZone" :label="uiText('Existing zone')" prop="domain"><ElInput v-model="draft.domain" :placeholder="uiText('Enter the zone manually if listing is unavailable')" /></ElFormItem>
          <p v-if="zonesLoaded && !existingZones.length">{{uiText('The token returned no zones. Enter a known zone manually to check access.')}}</p>
          <ElButton :loading="zonesBusy" :disabled="!draft.token" @click="loadExistingZones">{{uiText('Load existing zones')}}</ElButton>
          <ElSelect v-if="existingZones.length" :model-value="existingZone ? draft.domain : ''" @change="chooseExistingZone"><ElOption v-for="zone in existingZones" :key="zone" :value="zone" :label="zone" /></ElSelect>
          <p v-if="existingZone" class="helper">{{uiText('Connect the selected existing zone. No DNS records will be changed.')}}</p>
        </template>
        <div v-if="!existingZone" class="ddns-domain">
          <ElFormItem :label="uiText('Your subdomain')" prop="subdomain" :error="fieldErrors.subdomain || (generationError ? uiText(generationError) : '')"><ElInput v-model="draft.subdomain" maxlength="63" :disabled="!!draft.id" autocapitalize="none" :spellcheck="false" @update:model-value="manualSubdomain"><template v-if="!draft.id" #append><ElTooltip :content="uiText('Generate another subdomain')"><ElButton :icon="RefreshCw" :loading="generating" :aria-label="uiText('Generate another subdomain')" @click="regenerateSubdomain" /></ElTooltip></template></ElInput></ElFormItem>
          <ElFormItem :label="ownDomain?uiText('Registered domain'):uiText('Domain')" prop="domain"><ElSelect v-model="draft.domain" filterable :disabled="!!draft.id||(ownDomain&&!domainsLoaded)" :placeholder="uiText('Select a domain')"><ElOption v-for="d in domains" :key="d" :value="d" :label="d" /></ElSelect></ElFormItem>
        </div>
        <p v-if="zone" class="zone-preview">{{zone}}</p>
        <div class="modal-actions"><ElButton :disabled="busy" @click="editing=false">{{uiText("Cancel")}}</ElButton><ElButton type="primary" native-type="submit" :loading="busy">{{draft.id?uiText("Save"):uiText("Connect")}}</ElButton></div>
      </ElForm>
    </ElDialog>
  </section>
</template>
<style scoped>
.ddns-settings { margin-top: 12px; }
.ddns-settings > .el-form { max-width: 540px; }
.ddns-domain { display:grid;grid-template-columns:1fr 1fr;gap:16px;margin-top:16px; }
.zone-preview { overflow-wrap:anywhere;color:var(--el-text-color-secondary);margin:0 0 20px; }
.check-error { color:var(--el-color-danger); }
@media(max-width:500px){.ddns-domain{grid-template-columns:1fr;gap:0;}}
</style>
