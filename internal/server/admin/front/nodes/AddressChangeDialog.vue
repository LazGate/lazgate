<script setup lang="ts">
import { computed, inject, onMounted, onUnmounted, reactive, ref } from 'vue';
import { ElAlert, ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElSkeleton } from 'element-plus';
import { useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { APIError } from '@shared/api';
import IPAddressInput from '@shared/IPAddressInput.vue';
import { publicIP as validPublicIP } from '../install/publicAddress';
import { adminContext } from '../context';

const props=defineProps<{nodeId:string; retry?:string; continuation?:string}>();
const emit=defineEmits<{close:[]}>();
const session=inject(adminContext)!, router=useRouter(), {t}=useI18n();
interface View {attempt_id?:string;maintenance?:boolean;endpoint:string;ip_mode:'v4'|'v6'|'dual';ipv4:string;ipv6:string;ddns:boolean;automatic_domain:boolean;direct_ip:boolean;outgoing_ipv6:string;client_config_may_change:boolean;input_ipv4?:string;input_ipv6?:string}
const view=ref<View>(),error=ref(''),busy=ref(false),attempted=ref(false);
const form=reactive({ipv4:'auto',ipv6:'auto'});
const controller=new AbortController();
const issues=computed(()=>({
 ipv4:view.value?.ip_mode!=='v6'&&form.ipv4!=='auto'&&!validPublicIP(form.ipv4,4)?uiText("DDNS: enter a public IPv4 address or auto"):'',
 ipv6:view.value?.ip_mode!=='v4'&&form.ipv6!=='auto'&&!validPublicIP(form.ipv6,6)?uiText("DDNS: enter a public IPv6 address or auto"):'',
}));
function message(cause:unknown){
 if(cause instanceof APIError && cause.detail && (cause.detail.startsWith('DDNS:') || ["Could not determine the current domain addresses. Check the DNS records","Changing IP addresses does not change the selected IP version"].includes(cause.detail)))return uiText(cause.detail);
 return publicError(cause,t);
}
async function load(){
 error.value='';busy.value=true;
 try{
  view.value=await session.json<View>(`/nodes/${encodeURIComponent(props.nodeId)}/addresses${props.continuation?`?continuation=${encodeURIComponent(props.continuation)}`:props.retry?`?retry=${encodeURIComponent(props.retry)}`:''}`,{signal:controller.signal});
  form.ipv4=view.value.ip_mode==='v6'?'':view.value.input_ipv4||'auto';
  form.ipv6=view.value.ip_mode==='v4'?'':view.value.input_ipv6||'auto';
 }catch(cause){if(!controller.signal.aborted)error.value=message(cause)}finally{busy.value=false}
}
async function submit(){
 attempted.value=true;
 if(busy.value||!view.value||issues.value.ipv4||issues.value.ipv6)return;
 busy.value=true;error.value='';
 try{
  const result=await session.json<{operation_id?:string;saved?:boolean}>(`/nodes/${encodeURIComponent(props.nodeId)}/addresses${props.continuation?`?continuation=${encodeURIComponent(props.continuation)}&attempt_id=${encodeURIComponent(view.value.attempt_id || '')}`:''}`,{method:'POST',body:{...form},signal:controller.signal});
  if(result.operation_id)await router.push(`/nodes/operations/${encodeURIComponent(result.operation_id)}`);emit('close');
 }catch(cause){if(!controller.signal.aborted)error.value=message(cause)}finally{busy.value=false}
}
onMounted(load);onUnmounted(()=>controller.abort());
</script>
<template>
 <ElDialog :model-value="true" :title="uiText('Update IP addresses')" width="min(640px, calc(100vw - 24px))" class="address-change-dialog" destroy-on-close @close="emit('close')">
  <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon class="form-error"/>
  <ElAlert v-if="props.continuation" title="Сохранение изменяет текущую операцию. Для запуска нажмите «Продолжить» в журнале." type="info" :closable="false"/>
 <ElSkeleton v-if="!view&&busy" :rows="4" animated/>
  <ElForm v-if="view" label-position="top" @submit.prevent="submit">
   <ElAlert v-if="view.maintenance" type="info" :closable="false" :title="uiText('Settings will be saved and applied when the server returns to service')"/>
   <ElFormItem :label="uiText('Public VPN address')"><ElInput :model-value="view.endpoint" readonly/></ElFormItem>
   <div class="address-fields">
    <ElFormItem v-if="view.ip_mode!=='v6'" label="IPv4" required :error="attempted?issues.ipv4:undefined">
     <IPAddressInput v-model="form.ipv4" :family="4" label="IPv4"/><span class="helper">{{uiText("Current address")}}: {{view.ipv4||'—'}}</span>
    </ElFormItem>
    <ElFormItem v-if="view.ip_mode!=='v4'" label="IPv6" required :error="attempted?issues.ipv6:undefined">
     <IPAddressInput v-model="form.ipv6" :family="6" label="IPv6"/><span class="helper">{{uiText("Current address")}}: {{view.ipv6||'—'}}</span>
    </ElFormItem>
   </div>
   <p class="helper">{{uiText("Automatic addresses are detected on the VPN server. If a selected IP version is unavailable or multiple addresses are found, the operation stops with an explanation.")}}</p>
   <p v-if="view.outgoing_ipv6==='auto'||!view.outgoing_ipv6" class="helper">{{uiText("Outbound IPv6 will be checked again. VPN settings will be updated based on the result.")}}</p>
   <ElAlert v-if="view.ddns" :title="uiText('DDNS will be updated automatically. The public domain will stay the same.')" type="info" :closable="false"/>
   <ElAlert v-else-if="!view.direct_ip&&!view.automatic_domain" :title="uiText('Update the domain DNS records at your provider. The operation will wait for them to match the new addresses.')" type="warning" :closable="false"/>
   <ElAlert v-if="view.client_config_may_change" class="form-error" :title="uiText('If the connection address or AmneziaWG IPv6 tunnel changes, you will need to update the configurations on your devices.')" type="warning" :closable="false"/>
  </ElForm>
  <template #footer>
   <ElButton @click="emit('close')">{{uiText("Cancel")}}</ElButton>
   <ElButton v-if="!view" :loading="busy" @click="load">{{uiText("Retry")}}</ElButton>
   <ElButton v-else type="primary" :loading="busy" @click="submit">{{props.continuation ? "Сохранить" : uiText("Update IP addresses")}}</ElButton>
  </template>
 </ElDialog>
</template>
<style scoped>
.address-fields{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,240px),1fr));gap:0 20px}.helper{overflow-wrap:anywhere}
</style>
