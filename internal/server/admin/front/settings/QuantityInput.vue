<script setup lang="ts">
import { uiText, uiLanguage } from '@shared/uiText';
import { ref, watch } from 'vue';
import { ElInputNumber, ElOption, ElSelect } from 'element-plus';
import { bandwidthUnits, durationUnits, formatQuantity, parseQuantity, type QuantityKind } from './quantity';
const props = defineProps<{ modelValue: string; kind: QuantityKind; label: string }>();
const emit = defineEmits<{ 'update:modelValue': [value: string] }>();
const amount = ref<number>(), unit = ref('');
let previousAmount = 1;
watch(() => [props.modelValue, props.kind], () => {
  if (props.modelValue === '' && unit.value) { amount.value = undefined; return }
  const parsed = parseQuantity(props.modelValue, props.kind);
  amount.value = parsed.amount; unit.value = parsed.unit;
  if (parsed.amount !== undefined && parsed.amount > 0) previousAmount = parsed.amount;
}, { immediate: true });
function updateAmount(value: number | undefined) { amount.value = value; publish() }
function updateUnit(value: string) { unit.value = value; if (value !== 'unlimited' && amount.value === undefined) amount.value = previousAmount; publish() }
function publish() { emit('update:modelValue', formatQuantity(amount.value, unit.value, props.kind)) }
</script>
<template>
  <div class="quantity-controls">
    <!-- Element Plus initializes aria-disabled on mount; refresh it when changing modes. -->
    <ElInputNumber :key="unit === 'unlimited' ? 'unlimited' : 'amount'" :model-value="amount" :min="kind === 'bandwidth' ? 1 : 0" :max="Number.MAX_SAFE_INTEGER" :precision="kind === 'bandwidth' ? 0 : undefined" :controls="false" :disabled="unit === 'unlimited'" :aria-label="label" class="quantity-number" @update:model-value="updateAmount" />
    <ElSelect :model-value="unit" :aria-label="uiText('Unit: {label}', { label })" class="quantity-unit" @update:model-value="updateUnit"><ElOption v-for="option in kind === 'bandwidth' ? bandwidthUnits : durationUnits" :key="option.value" :value="option.value" :label="uiText(option.label)" /></ElSelect>
  </div>
</template>
