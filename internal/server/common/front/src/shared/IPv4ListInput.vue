<script setup lang="ts">
import { uiText } from './uiText';
import { computed } from 'vue';
import ipaddr from 'ipaddr.js';
import IPv4Input from './IPv4Input.vue';
import TokenSetInput from './TokenSetInput.vue';
import { tokenKey, type Token, type TokenRules } from './tokenRules';
import { ipv4InputHint } from './ipv4InputHint';
const props = defineProps<{ modelValue: string; label: string }>();
const emit = defineEmits<{ 'update:modelValue': [value: string]; validation: [message: string] }>();
const split = (value: string) => value.split(/[,\s]+/).filter(Boolean);
const valid = (value: string) => ipaddr.IPv4.isValidFourPartDecimal(value);
const rules: TokenRules = { normalize: value => valid(value) ? value : undefined, get invalid() { return uiText("Enter a complete IPv4 address") } };
const tokens = computed<Token[]>(() => split(props.modelValue || '').map(value => ({ kind: 'value', value })));
function update(values: Token[]) { emit('update:modelValue', values.map(tokenKey).join(', ')) }
function paste(event: ClipboardEvent, input: (value: string) => void, report: (message: string) => void) {
  const raw = event.clipboardData?.getData('text').trim() || '';
  if (!/[,\s]/.test(raw)) return;
  event.preventDefault();
  const values = split(raw);
  if (!values.length || !values.every(valid)) { report(uiText("The list must contain only complete IPv4 addresses")); return }
  input(values.join(',') + ',');
}
</script>
<template>
  <TokenSetInput :input-hint="value => ipv4InputHint(value, true)" :model-value="tokens" :rules="rules" :label="label" :show-error="false" @update:model-value="update" @validation="emit('validation', $event)">
    <template #input="{ value, input, keydown, commit, report }">
      <IPv4Input :model-value="value" :label="label" defer-validation @update:model-value="input" @validation="message => { if (message) report(message) }" @keydown="keydown" @blur="commit" @paste="paste($event, input, report)" />
    </template>
  </TokenSetInput>
</template>
