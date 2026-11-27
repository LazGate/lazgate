<script setup lang="ts">
import { uiText } from './uiText';
import { ElInput } from 'element-plus';
import ipaddr from 'ipaddr.js';
import { ipv4InputHint } from './ipv4InputHint';
const props = defineProps<{ modelValue: string; label: string; required?: boolean; deferValidation?: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [value: string]; validation: [message: string] }>();
function update(value: string) {
  const parts = value.split('.');
  if (parts.length > 4 || !/^(?:\d+\.)*\d*$/.test(value)) {
    emit('validation', uiText("An IPv4 address consists of four numbers separated by dots"));
    return;
  }
  if (parts.some(part => part.length > 3 || Number(part) > 255 || /^0\d/.test(part))) {
    emit('validation', uiText("Enter a number from 0 to 255 without leading zeros"));
    return;
  }
  emit('update:modelValue', value);
  emit('validation', '');
}
function blur() {
  if (props.deferValidation) return;
  emit('validation', props.modelValue ? ipaddr.IPv4.isValidFourPartDecimal(props.modelValue) ? '' : uiText("Enter a complete IPv4 address") : props.required ? uiText("This field is required") : '');
}
</script>
<template>
  <ElInput class="ipv4-input" :model-value="modelValue" :aria-label="label" :validate-event="false" inputmode="decimal" autocomplete="off" :spellcheck="false" @update:model-value="update" @blur="blur">
    <template v-if="!deferValidation" #suffix><span class="ipv4-hint" aria-hidden="true">{{ ipv4InputHint(modelValue) }}</span></template>
  </ElInput>
</template>
<style scoped>
.ipv4-hint { visibility: hidden; color: var(--el-text-color-placeholder); pointer-events: none; }
.ipv4-input:focus-within .ipv4-hint { visibility: visible; }
</style>
