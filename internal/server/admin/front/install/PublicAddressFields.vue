<script setup lang="ts">
import { inject, onUnmounted, ref, watch } from 'vue';
import { ElCheckbox, ElFormItem, ElInput, ElSelect, ElOption, ElButton, ElTooltip, ElAlert } from 'element-plus';
import { RefreshCw } from '@lucide/vue';
import { uiText } from '@shared/uiText';
import IPAddressInput from '@shared/IPAddressInput.vue';
import { generateSubdomain } from '@shared/subdomainGenerator';
import { ddnsPayload, type PublicAddress, type DDNSChoice } from './publicAddress';
import { adminContext } from '../context';
const session=inject(adminContext);
const records=ref<{Type:string;Value:string}[]>([]),recordsLoaded=ref(false),recordsBusy=ref(false),recordsError=ref('');
const props=defineProps<{model:PublicAddress;choices:DDNSChoice[];endpoint:string;errors:Record<string,string>;endpointError?:string;loadError:boolean;loading:boolean;allowAutomatic?:boolean}>();
async function inspectRecords(){
 if(!session)return;const request=JSON.stringify(ddnsPayload(props.model));recordsBusy.value=true;recordsError.value='';
 try{const result=await session.json<{records:{Type:string;Value:string}[]}>('/nodes/install-dns-records',{method:'POST',body:ddnsPayload(props.model)});if(request!==JSON.stringify(ddnsPayload(props.model)))return;records.value=result.records || [];recordsLoaded.value=true;props.model.expected_records=records.value}
 catch{recordsError.value=uiText('Could not inspect DNS records')}
 finally{recordsBusy.value=false}
}
watch(()=>[props.model.entry_id,props.model.subdomain,props.model.ipv4,props.model.ipv6,props.model.ip_mode],()=>{recordsLoaded.value=false;records.value=[];props.model.adopt_existing=false;props.model.expected_records=undefined});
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
watch(()=>props.model.mode,mode=>{if(mode==='ddns'&&!props.model.subdomain)void generate();else if(mode!=='ddns')cancel()},{immediate:true});onUnmounted(cancel);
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
    <ElCheckbox v-if="records.length" v-model="model.adopt_existing">{{uiText('Adopt these records only if their addresses match this installation. No records will be deleted or replaced.')}}</ElCheckbox>
   </template>
  </div>
  <p class="helper settings-field-wide">{{uiText("Automatic addresses are detected on the VPN server. If a selected IP version is unavailable or multiple addresses are found, the operation stops with an explanation.")}}</p>
 </template>
 <ElFormItem v-else :label="uiText('Public VPN address')" required :error="endpointError"><ElInput v-if="model.mode==='manual'" v-model="model.manual" autocomplete="off"/><ElInput v-else :model-value="endpoint" readonly/></ElFormItem>
</template>
