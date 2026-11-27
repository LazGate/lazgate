<script setup lang="ts">
import { message } from '@shared/uiText';

import { computed, inject, onMounted, onUnmounted, ref } from 'vue';
import { useI18n } from '@shared/i18n';
import { useRouter } from 'vue-router';
import { serviceName } from '@shared/serviceName';
import { ElAlert, ElButton, ElDialog, ElTableColumn } from 'element-plus';
import { Play, RefreshCw, Settings, ChevronRight } from '@lucide/vue';
import AppTable from '@shared/AppTable';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { formatDateTime } from '@shared/datetime';
import { formatRegion } from '@shared/region';
import { adminContext } from '../context';
interface Probe { country:string;city:string;network:string;asn:number;status:string;reason?:string;http_code?:number;latency_ms?:number;tls_valid?:boolean;tls_expires?:string }
interface Period { status:string;first_ms:number;last_ms:number;reason?:string;probes:Probe[] }
interface Country {code:string;current?:Period;previous?:Period}
interface Snapshot {enabled:boolean;running:boolean;target_valid:boolean;target:string;countries:Country[];manual_after_ms:number;next_ms:number}
const session=inject(adminContext)!;const {t,locale}=useI18n();
const router=useRouter();
function settings(){open.value=false;void router.push('/administration/settings?tab=monitoring')}
const data=ref<Snapshot>(),error=ref(''),loading=ref(false),open=ref(false),requesting=ref(false);
const writable=computed(()=>session.can('settings:write'));
let controller:AbortController|undefined;
const status=(value:string)=>uiText(({available:"Available",unavailable:message("Unavailable", "server"),partial:"Partially unavailable",unknown:"No data"} as Record<string,string>)[value]||message("Not checked", "certificate"));
const reason=(value?:string)=>uiText(({provider_unavailable:"Globalping is unavailable",quota:"Globalping quota exhausted",no_probes:"No probes available",probe_unavailable:"Probe did not respond",tls_unknown:"Certificate information unavailable",tls_invalid:"Certificate error",http_error:"HTTP error",connection_failed:"Could not connect to the server",dns_error:"DNS failure at the probe",incomplete:"Some results are missing"} as Record<string,string>)[value||'']||'');
const summary=computed(()=>{
 if(!data.value)return [uiText(message("Not checked", "certificate"))];if(!data.value.enabled)return [uiText("Monitoring disabled")];
 const lines:string[]=[];
 for(const [key,label] of [['unavailable',"Unavailable from: {countries}"],['partial',"Partially unavailable from: {countries}"],['unknown',"No data from: {countries}"]]){
  const countries=data.value.countries.filter(c=>(c.current?.status||'unknown')===key).map(c=>formatRegion(c.code,locale.value));
  if(countries.length)lines.push(uiText(label!,{countries:countries.join(', ')}));
 }
 return lines.length?lines:[uiText("Available from all monitored countries")];
});
const failed=computed(()=>data.value?.countries.some(c=>['unavailable','partial'].includes(c.current?.status||'')));
async function load(){controller?.abort();controller=new AbortController();const {signal}=controller;loading.value=true;error.value='';try{const r=await session.json<Snapshot>('/system/availability',{signal});if(!signal.aborted)data.value=r}catch(e){if(!signal.aborted)error.value=publicError(e,t)}finally{if(!signal.aborted)loading.value=false}}
async function check(){requesting.value=true;error.value='';try{await session.json('/system/availability/check',{method:'POST',body:{}});await load()}catch(e){error.value=publicError(e,t)}finally{requesting.value=false}}
defineExpose({refresh:load});onMounted(load);onUnmounted(()=>controller?.abort());
</script>
<template>
 <ElButton text class="availability-summary" @click="open=true"><span class="summary-content"><span :class="{danger:failed}"><span v-for="line in summary" :key="line" class="summary-line">{{line}}</span></span><span class="summary-action">{{uiText("Details")}}<ChevronRight :size="16" aria-hidden="true" /></span></span></ElButton>
 <ElDialog v-model="open" :title="uiText('Availability by country')" width="min(1000px, 96vw)" append-to-body>
  <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon />
  <ElAlert v-if="data?.enabled&&!data.target_valid" :title="uiText('A public HTTPS address is required')" type="warning" :closable="false" show-icon />
  <p v-if="data?.running">{{uiText("Check in progress")}}</p>
  <p v-if="!data?.enabled">{{uiText("Select countries in monitoring settings")}}</p>
  <p v-if="data?.target" class="muted">{{data.target}} · Globalping</p>
  <section v-for="country in data?.countries" :key="country.code" class="country-result">
   <h3>{{formatRegion(country.code,locale)}} <span :class="{danger:['unavailable','partial'].includes(country.current?.status||'')}">{{status(country.current?.status||'unknown')}}</span></h3>
   <template v-if="country.current">
    <dl>
     <dt>{{uiText("State first observed")}}</dt><dd>{{formatDateTime(country.current.first_ms,locale,'seconds')}}</dd>
     <dt>{{uiText("Last check")}}</dt><dd>{{formatDateTime(country.current.last_ms,locale,'seconds')}}</dd>
     <template v-if="country.previous"><dt>{{uiText("Previous state")}}</dt><dd>{{status(country.previous.status)}}: {{formatDateTime(country.previous.first_ms,locale,'seconds')}} — {{formatDateTime(country.previous.last_ms,locale,'seconds')}}</dd></template>
    </dl>
    <p v-if="country.current.reason">{{reason(country.current.reason)}}</p>
    <AppTable v-if="country.current.probes?.length" :data="country.current.probes">
     <ElTableColumn :label="uiText('Probe')" min-width="180"><template #default="{row}">{{row.city}}<div class="muted">{{row.network}} · AS{{row.asn}}</div></template></ElTableColumn>
     <ElTableColumn :label="uiText('Result')" min-width="190"><template #default="{row}">{{status(row.status)}}<div>{{reason(row.reason)}}<span v-if="row.http_code"> · HTTP {{row.http_code}}</span></div></template></ElTableColumn>
     <ElTableColumn :label="uiText('Latency, ms')" min-width="120"><template #default="{row}">{{row.latency_ms==null?'—':Math.round(row.latency_ms)}}</template></ElTableColumn>
     <ElTableColumn :label="uiText('Certificate')" min-width="180"><template #default="{row}">{{row.tls_valid==null?uiText(message("Not checked", "check")):row.tls_valid?uiText("Valid"):uiText("Certificate error")}}<div v-if="row.tls_expires">{{uiText("To")}} {{formatDateTime(row.tls_expires,locale,true)}}</div></template></ElTableColumn>
    </AppTable>
   </template>
  </section>
  <p v-if="data?.enabled&&data.manual_after_ms>Date.now()" class="muted">{{uiText("Next manual check available after")}} {{formatDateTime(data.manual_after_ms,locale,'seconds')}}</p>
  <template #footer>
   <ElButton v-if="writable" :icon="Settings" @click="settings">{{uiText("{serviceName} settings", {serviceName})}}</ElButton>
   <ElButton :icon="RefreshCw" :loading="loading" :aria-label="uiText('Refresh')" :title="uiText('Refresh')" @click="load" />
   <ElButton v-if="writable" :icon="Play" :loading="requesting" :disabled="!data?.enabled||!data.target_valid||data.running||data.manual_after_ms>Date.now()" @click="check">{{uiText("Check now")}}</ElButton>
  </template>
 </ElDialog>
</template>
<style scoped>
.availability-summary {height:auto;white-space:normal;text-align:right;padding:0;max-width:100%;}
.summary-content{display:flex;flex-wrap:wrap;justify-content:flex-end;align-items:center;gap:4px 8px;min-width:0;}
.summary-action{display:flex;align-items:center;gap:4px;color:var(--el-color-primary);font-size:12px;}
.summary-line{display:block;line-height:1.5;}
.danger{color:var(--el-color-danger);}.muted{color:var(--el-text-color-secondary);font-size:12px;}
.country-result{padding:12px 0;}h3{display:flex;justify-content:space-between;flex-wrap:wrap;gap:8px;font-size:15px;}
dl{display:grid;grid-template-columns:minmax(140px,1fr) minmax(0,2fr);gap:8px;font-size:13px;}dt{color:var(--el-text-color-secondary);}dd{margin:0;overflow-wrap:anywhere;}
</style>
