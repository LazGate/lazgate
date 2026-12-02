<script setup lang="ts">
import { computed, reactive, watch } from 'vue';
import { ElFormItem, ElSelect, ElOption, ElInputNumber } from 'element-plus';
import { uiText } from '@shared/uiText';
import FieldHelp from '@shared/FieldHelp.vue';
import PublicAddressFields from '../install/PublicAddressFields.vue';
import { addressErrors, ddnsPayload, type PublicAddress, type DDNSChoice } from '../install/publicAddress';
import type { SettingsModel } from './model';
const props=defineProps<{model:SettingsModel;choices:DDNSChoice[];loading:boolean;loadError:boolean;errors:Record<string,string>;attempted:boolean;hidePort?:boolean}>();
defineEmits<{reload:[]}>();
const address=reactive<PublicAddress>({mode:'manual',entry_id:'',subdomain:'',ip_mode:'dual',ipv4:'auto',ipv6:'auto',manual:''});
watch(()=>props.model,d=>{
 const binding=d.network?.ddns;
 Object.assign(address,{mode:binding?'ddns':'manual',entry_id:binding?.entry_id||'',subdomain:binding?.subdomain||'',ip_mode:binding?.ip_mode||'dual',ipv4:binding?.ipv4||'auto',ipv6:binding?.ipv6||'auto',manual:d.endpoint_host});
},{immediate:true});
const endpoint=computed(()=>{
 if(address.mode==='manual')return address.manual;
 const entry=props.choices.find(e=>e.id===address.entry_id);
 return entry&&address.subdomain?[address.subdomain,entry.subdomain,entry.domain].filter(Boolean).join('.'):'';
});
watch([()=>({...address}),endpoint],()=>{
 props.model.network.ddns=ddnsPayload(address)??null;
 props.model.endpoint_host=endpoint.value;
});
const issues=computed(()=>addressErrors(address,props.choices));
watch(()=>props.model.network.outgoing_ipv6,(mode,old)=>{
 if((old==='off'||old==='auto'&&props.model.outgoing_ipv6===false)&&mode!=='off'&&props.model.ipv6_mode==='off')props.model.ipv6_mode='all';
});
</script>
<template>
 <PublicAddressFields :model="address" :choices="choices" :endpoint="endpoint" :errors="attempted?issues:{}" :endpoint-error="attempted?errors.endpoint_host:undefined" :loading="loading" :load-error="loadError" :allow-automatic="false" @reload="$emit('reload')" />
 <ElFormItem :label="uiText('Allow outbound IPv6')" required>
  <template #label><span class="field-label-text">{{uiText("Allow outbound IPv6")}}</span><FieldHelp :label="uiText('Allow outbound IPv6')" :text="uiText('Allows access to IPv6 destinations through the VPN alongside IPv4. Automatic checks the server IPv6 address, route and HTTPS connectivity. Yes allows IPv6 without a connectivity check. The VPN connection address is configured separately.')" /></template>
  <ElSelect v-model="model.network.outgoing_ipv6"><ElOption value="off" :label="uiText('No')"/><ElOption value="on" :label="uiText('Yes')"/><ElOption value="auto" :label="uiText('Automatic')"/></ElSelect>
 </ElFormItem>
 <ElFormItem v-if="!hidePort" :label="uiText('Public UDP port')" required :error="attempted?errors.endpoint_port:undefined"><ElInputNumber v-model="model.endpoint_port" :min="1" :max="65535" :precision="0" controls-position="right"/></ElFormItem>
</template>
