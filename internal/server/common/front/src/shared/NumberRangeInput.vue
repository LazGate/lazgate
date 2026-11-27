<script setup lang="ts">
import { uiText } from './uiText';
import { computed } from 'vue';
import { ElInput } from 'element-plus';
import { useI18n } from '@shared/i18n';
import { digitHint, numberTokenRules, parseToken } from './tokenRules';
const props = defineProps<{ modelValue: string; label: string; min: number; max: number; required?: boolean; offValue?: string }>();
const emit = defineEmits<{ 'update:modelValue': [value: string]; validation: [message: string] }>();
const rules = computed(() => numberTokenRules(props.min, props.max, true));
const { locale } = useI18n();
const offLabel = computed(() => uiText('Off', {}, 'off-action'));
const offStateLabel = computed(() => uiText('Off', {}, 'off-state'));
const offWords = computed(() => props.offValue === undefined ? [] : ['off', offLabel.value.toLowerCase(), offStateLabel.value.toLowerCase()]);
const displayValue = computed(() => props.offValue !== undefined && props.modelValue === props.offValue ? offStateLabel.value : props.modelValue);
const hint = computed(() => {
  const value = props.modelValue;
  if (!/^(?:\d+(?:-\d*)?)?$/.test(value)) {
    return offWords.value.some(word => word.startsWith(value.toLowerCase())) ? offLabel.value : '';
  }
  const [start, end] = value.split('-');
  const part = end ?? start!;
  const digits = digitHint(digit => Number(part + digit) <= props.max && (part !== '' || digit !== '0' || props.min === 0));
  const range = end === undefined && !!start && Number(start) >= props.min && Number(start) < props.max;
  return [digits, range ? '-' : '', !value && props.offValue !== undefined ? offLabel.value : ''].filter(Boolean).join(' ');
});
function update(value: string) {
  const word = value.toLowerCase();
  if (offWords.value.includes(word)) {
    emit('update:modelValue', props.offValue!);
    emit('validation', '');
    return;
  }
  if (!/^(?:\d+(?:-\d*)?)?$/.test(value) && !offWords.value.some(option => option.startsWith(word))) return;
  emit('update:modelValue', value);
  const result = value ? parseToken(value, rules.value) : props.required ? uiText("This field is required") : '';
  emit('validation', typeof result === 'string' ? result : '');
}
</script>
<template>
  <ElInput class="number-range-input" :model-value="displayValue" :aria-label="label" :validate-event="false" autocomplete="off" :spellcheck="false" @update:model-value="update">
    <template #suffix><span v-if="hint" class="range-hint" aria-hidden="true"><span class="range-hint-value">{{ displayValue }}</span>{{ displayValue ? ' ' : '' }}{{ hint }}</span></template>
  </ElInput>
</template>
<style scoped>
.range-hint { position: absolute; inset-inline-start: 11px; top: 50%; transform: translateY(-50%); visibility: hidden; color: var(--el-text-color-placeholder); pointer-events: none; }
.range-hint-value { visibility: hidden; }
.number-range-input:focus-within .range-hint { visibility: visible; }
</style>
