<script setup lang="ts">
import { computed } from 'vue';
import { ElInput } from 'element-plus';
import { ipv4InputHint } from './ipv4InputHint';
import { uiText } from './uiText';
const props=withDefaults(defineProps<{modelValue:string;family:4|6|'any';label:string;allowAuto?:boolean}>(),{allowAuto:true});
const emit=defineEmits<{'update:modelValue':[value:string]}>();
const autoLabel=computed(()=>uiText("Automatic"));
const display=computed(()=>props.modelValue==='auto'?autoLabel.value:props.modelValue);
const word=computed(()=>props.allowAuto&&!!props.modelValue&&['auto',autoLabel.value.toLowerCase()].some(v=>v.startsWith(props.modelValue.toLowerCase())));
function update(value:string){
 const v=value.trim();
 if(props.allowAuto&&['auto',autoLabel.value.toLowerCase()].includes(v.toLowerCase())){emit('update:modelValue','auto');return}
 if(props.allowAuto&&['auto',autoLabel.value.toLowerCase()].some(w=>w.startsWith(v.toLowerCase()))){emit('update:modelValue',v);return}
 if(props.family===4){
  const parts=v.split('.');
  if(!/^(?:\d+\.)*\d*$/.test(v)||parts.length>4||parts.some(p=>p.length>3||Number(p)>255||/^0\d/.test(p)))return;
 }else if(!/^[0-9a-fA-F:.]*$/.test(v)||v.length>45)return;
 emit('update:modelValue',v);
}
function selectAuto(event:FocusEvent){if(props.modelValue==='auto')(event.target as HTMLInputElement).select()}
</script>
<template>
 <ElInput class="ip-address-input" :model-value="display" :aria-label="label" autocomplete="off" :spellcheck="false" @update:model-value="update" @focus="selectAuto">
  <template #suffix><span class="ip-address-hint" aria-hidden="true">{{ !modelValue ? (family===4 ? '[0-9] ' : '[0-9a-f] : ') + (allowAuto ? autoLabel : '') : word ? '' : family===4 ? ipv4InputHint(modelValue) : '[0-9a-f] : .' }}</span></template>
 </ElInput>
</template>
<style scoped>.ip-address-hint{visibility:hidden;color:var(--el-text-color-placeholder);pointer-events:none}.ip-address-input:focus-within .ip-address-hint{visibility:visible}</style>
