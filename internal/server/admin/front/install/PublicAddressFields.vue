<script setup lang="ts">
import { inject, nextTick, onUnmounted, ref, watch } from 'vue';
import { ElCheckbox, ElFormItem, ElInput, ElSelect, ElOption, ElButton, ElTooltip, ElAlert } from 'element-plus';
import { RefreshCw } from '@lucide/vue';
import { uiText } from '@shared/uiText';
import IPAddressInput from '@shared/IPAddressInput.vue';
import { generateSubdomain } from '@shared/subdomainGenerator';
import { ddnsPayload, type PublicAddress, type DDNSChoice } from './publicAddress';
import { APIError } from '@shared/api';
import type { Identity } from './model';
import { adminContext } from '../context';
const session=inject(adminContext);
interface DNSPlan {id:string;name:string;initial:{Type:string;Value:string}[];desired:{Type:string;Value:string}[];preserved_types:string[];actions:{before:{Type:string;Value:string}[];after:{Type:string;Value:string}[]}[]}
const plan=ref<DNSPlan>();let inspection=0;
const records=ref<{Type:string;Value:string}[]>([]),recordsLoaded=ref(false),recordsBusy=ref(false),recordsError=ref('');
const props=defineProps<{identity?:Identity;ensureSshTrust?:(target:{host:string;port:number})=>Promise<boolean>;model:PublicAddress;choices:DDNSChoice[];endpoint:string;errors:Record<string,string>;endpointError?:string;loadError:boolean;loading:boolean;allowAutomatic?:boolean}>();
async function inspectRecords(){
 if(!session || recordsBusy.value)return;
 const id=++inspection;recordsBusy.value=true;recordsError.value='';props.model.adopt_existing=false;
 try{
  const body={...ddnsPayload(props.model),...(props.identity?{ssh:{host:props.identity.ssh_host,port:props.identity.ssh_port,user:props.identity.bootstrap_user,password:props.identity.bootstrap_password}}:{})};
  if((body.ipv4==='auto' || body.ipv6==='auto') && body.ssh && props.ensureSshTrust){
   if(!await props.ensureSshTrust({host:body.ssh.host,port:body.ssh.port}) || id!==inspection)return;
  }
  const result=await session.json<{plan:DNSPlan;resolved:{ipv4:string;ipv6:string}}>('/nodes/install-dns-records',{method:'POST',body});
  if(id!==inspection)return;
  props.model.ipv4=result.resolved.ipv4;props.model.ipv6=result.resolved.ipv6;
  const revision=inspection;await nextTick();if(revision!==inspection)return;
  plan.value=result.plan;records.value=result.plan.initial || [];recordsLoaded.value=true;props.model.plan_id=result.plan.id;
 }catch(e){if(id===inspection){
  const detail=e instanceof APIError && e.detail ? uiText(e.detail) : uiText('Could not inspect DNS records');
  recordsError.value=e instanceof APIError && e.errorID ? `${detail} ${uiText('Error ID: {id}', {id:e.errorID})}` : detail;
 }}
 finally{if(id===inspection || recordsLoaded.value)recordsBusy.value=false}
}
watch(()=>[props.model.mode,props.model.entry_id,props.model.subdomain,props.model.ipv4,props.model.ipv6,props.model.ip_mode,props.identity?.ssh_host,props.identity?.ssh_port,props.identity?.bootstrap_user,props.identity?.bootstrap_password],()=>{inspection++;recordsBusy.value=false;recordsError.value='';recordsLoaded.value=false;records.value=[];plan.value=undefined;props.model.adopt_existing=false;props.model.expected_records=undefined;props.model.plan_id=undefined},{flush:'sync'});
defineEmits<{reload:[]}>();
const generating=ref(false),generationError=ref(false);let request:AbortController|undefined;
function cancel(){request?.abort();request=undefined;generating.value=false}
function manual(){cancel();generationError.value=false}
async function generate(){
 cancel();const current=new AbortController();request=current;generating.value=true;generationError.value=false;
 try{const name=await generateSubdomain(2,current.signal);if(request===current&&!current.signal.aborted)props.model.subdomain=name}
 catch{if(request===current&&!current.signal.aborted)generationError.value=true}
 finally{if(request===current){request=undefined;generating.value=false}}
}
watch(()=>props.model.mode,mode=>{if(mode==='ddns'&&!props.model.subdomain)void generate();else if(mode!=='ddns')cancel()},{immediate:true});onUnmounted(()=>{inspection++;cancel()});
</script>
<template>
 <ElAlert v-if="loadError" class="settings-field-wide" type="error" :closable="false"><span>{{uiText("Could not load DDNS settings")}}</span> <ElButton link @click="$emit('reload')">{{uiText("Retry")}}</ElButton></ElAlert>
 <ElFormItem :label="uiText('Public address')" required><ElSelect v-model="model.mode" :loading="loading"><ElOption v-if="allowAutomatic !== false" value="auto" :label="uiText('Automatic')"/><ElOption value="manual" :label="uiText('Manual')"/><ElOption v-if="choices.length" value="ddns" label="DDNS"/></ElSelect></ElFormItem>
 <template v-if="model.mode==='ddns'">
  <ElFormItem label="DDNS" required :error="errors.entry_id"><ElSelect v-model="model.entry_id"><ElOption v-for="entry in choices" :key="entry.id" :value="entry.id" :label="`${entry.name} · ${[entry.subdomain,entry.domain].filter(Boolean).join('.')}`"/></ElSelect></ElFormItem>
  <ElFormItem :label="uiText('Subdomain')" required :error="errors.subdomain || (generationError?uiText('Could not generate a subdomain. Enter one manually or try again.'):'')"><ElInput v-model="model.subdomain" maxlength="63" autocapitalize="none" :spellcheck="false" @update:model-value="manual"><template #append><ElTooltip :content="uiText('Generate another subdomain')"><ElButton :icon="RefreshCw" :loading="generating" :aria-label="uiText('Generate another subdomain')" @click="generate"/></ElTooltip></template></ElInput></ElFormItem>
  <ElFormItem :label="uiText('Public VPN address')"><ElInput :model-value="endpoint" readonly/></ElFormItem>
  <ElFormItem :label="uiText('IP version')" required :error="errors.ip_mode"><ElSelect v-model="model.ip_mode"><ElOption value="dual" :label="uiText('IPv4 and IPv6')"/><ElOption value="v4" label="IPv4"/><ElOption value="v6" label="IPv6"/></ElSelect></ElFormItem>
  <ElFormItem v-if="model.ip_mode!=='v6'" label="IPv4" required :error="errors.ipv4"><IPAddressInput v-model="model.ipv4" :family="4" label="IPv4"/></ElFormItem>
  <ElFormItem v-if="model.ip_mode!=='v4'" label="IPv6" required :error="errors.ipv6"><IPAddressInput v-model="model.ipv6" :family="6" label="IPv6"/></ElFormItem>
  <div class="settings-field-wide">
   <ElButton :loading="recordsBusy" :disabled="!model.entry_id || !model.subdomain" @click="inspectRecords">{{uiText('Inspect existing DNS records')}}</ElButton>
   <p v-if="recordsError">{{recordsError}}</p>
   <template v-if="recordsLoaded"><pre>{{records.map(record=>`${record.Type} ${record.Value}`).join('\n') || uiText('No existing DNS records')}}</pre>
    <template v-if="plan"><p>{{plan.name}}</p><p>{{uiText('Desired addresses')}}</p><pre>{{plan.desired.map(r=>`${r.Type} ${r.Value}`).join('\n')}}</pre>
    <p v-for="(action,index) in plan.actions" :key="index">{{(action.before || []).map(r=>`${r.Type} ${r.Value}`).join(', ') || '∅'}} → {{(action.after || []).map(r=>`${r.Type} ${r.Value}`).join(', ') || '∅'}}</p>
    <p v-if="plan.preserved_types?.length">{{uiText('Preserved record types')}}: {{plan.preserved_types.join(', ')}}</p></template>
    <ElCheckbox v-model="model.adopt_existing">{{uiText('Confirm this plan: adopt the name and apply only the displayed address changes.')}}</ElCheckbox>
   </template>
  </div>
  <p class="helper settings-field-wide">{{uiText("Enter the previous name relative to the connected zone. The zone apex is not supported as a VPN address.")}}</p>
  <p class="helper settings-field-wide">{{uiText("Automatic addresses are detected on the VPN server. If a selected IP version is unavailable or multiple addresses are found, the operation stops with an explanation.")}}</p>
 </template>
 <ElFormItem v-else :label="uiText('Public VPN address')" required :error="endpointError"><ElInput v-if="model.mode==='manual'" v-model="model.manual" autocomplete="off"/><ElInput v-else :model-value="endpoint" readonly/></ElFormItem>
</template>
