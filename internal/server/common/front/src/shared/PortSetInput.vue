<script setup lang="ts">
import { uiText } from './uiText';
import { computed } from 'vue';
import { useI18n } from '@shared/i18n';
import TokenSetInput from './TokenSetInput.vue';
import { digitHint, numberTokenRules, parseToken, tokenKey, type Token, type TokenRules } from './tokenRules';
const props = withDefaults(defineProps<{ modelValue: string; label: string; showError?: boolean; required?: boolean }>(), { showError: true });
const emit = defineEmits<{ 'update:modelValue': [value: string]; validation: [message: string] }>();
const { locale } = useI18n();
const rules = computed<TokenRules>(() => ({
  ...numberTokenRules(1, 65535, true),
  specials: [{ value: 'all', aliases: locale.value.startsWith('ru') ? ['all', 'все'] : ['all'], label: uiText('All'), exclusive: true }],
  acceptsInput: text => /^[\dA-Za-zА-Яа-я-]*$/.test(text),
}));
const tokens = computed(() => (props.modelValue || '').split(',').filter(Boolean).map(value => {
  const parsed = parseToken(value, rules.value);
  return typeof parsed === 'string' ? { kind: 'value' as const, value } : parsed;
}));
function update(values: Token[]) { emit('update:modelValue', values.map(tokenKey).join(',')) }
function inputHint(value: string) {
  const special = rules.value.specials![0]!;
  if (!value) return `[1-9] ${special.label}`;
  if (!/^\d+(?:-\d*)?$/.test(value)) {
    return special.aliases.find(alias => alias.startsWith(value.toLowerCase())) ? special.label : '';
  }
  const [start, end] = value.split('-');
  const part = end ?? start!;
  const digits = digitHint(digit => (part !== '' || digit !== '0') && part.length < 5 && Number(part + digit) <= 65535);
  const complete = typeof parseToken(value, rules.value) !== 'string';
  return [digits, complete ? ',' : '', end === undefined && complete && Number(start) < 65535 ? '-' : ''].filter(Boolean).join(' ');
}
</script>
<template><TokenSetInput :input-hint="inputHint" :model-value="tokens" :rules="rules" :label="label" :show-error="showError" :required="required" @update:model-value="update" @validation="emit('validation', $event)" /></template>
