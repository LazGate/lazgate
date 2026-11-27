<script setup lang="ts">
import { uiText } from './uiText';
import { computed, ref } from 'vue';
import { ElInput, ElTag, useFormDisabled } from 'element-plus';
import { parseToken, tokenKey, type Token, type TokenRules } from './tokenRules';
const props = withDefaults(defineProps<{ modelValue: Token[]; rules: TokenRules; label: string; showError?: boolean; required?: boolean; inputHint?: (value: string) => string }>(), { showError: true });
const emit = defineEmits<{ 'update:modelValue': [value: Token[]]; validation: [message: string] }>();
const disabled = useFormDisabled();
const text = ref(''), error = ref('');
const focused = ref(false);
const exclusive = computed(() => props.modelValue.some(t => t.kind === 'special' && props.rules.specials?.find(s => s.value === t.value)?.exclusive));
const hint = computed(() => [
  ...(props.rules.ranges && /^\d+$/.test(text.value) ? ['–'] : []),
  ',',
  ...(props.rules.specials?.map(special => special.label) || []),
].join('  '));
function report(message: string) { error.value = message; emit('validation', message) }
function commit(current = props.modelValue): Token[] {
  if (!text.value.trim()) { report(props.required && !current.length ? uiText("Add a value") : ''); return current }
  const parsed = parseToken(text.value, props.rules);
  if (typeof parsed === 'string') { report(parsed); return current }
  const special = parsed.kind === 'special' && props.rules.specials?.find(s => s.value === parsed.value);
  const next = special && special.exclusive ? [] : current.filter(t => !(t.kind === 'special' && props.rules.specials?.find(s => s.value === t.value)?.exclusive));
  if (!next.some(t => tokenKey(t) === tokenKey(parsed))) next.push(parsed);
  emit('update:modelValue', next); text.value = ''; report('');
  return next;
}
function input(value: string) {
  if (props.rules.acceptsInput && !props.rules.acceptsInput(value.replace(/[\s,]/g, ''))) { report(props.rules.invalid); return }
  const parts = value.split(/[\s,]+/);
  let current = props.modelValue;
  for (const part of parts.slice(0, -1)) { text.value = part; current = commit(current); if (error.value) return }
  text.value = parts.at(-1) || '';
  report(text.value ? (typeof parseToken(text.value, props.rules) === 'string' ? String(parseToken(text.value, props.rules)) : '') : '');
}
function keydown(event: Event | KeyboardEvent) {
  if (!(event instanceof KeyboardEvent)) return;
  if (event.isComposing) return;
  if (['Enter', ' ', ','].includes(event.key)) { event.preventDefault(); commit() }
}
function tagLabel(token: Token) { return token.kind === 'special' ? props.rules.specials?.find(s => s.value === token.value)?.label || token.value : token.kind === 'range' ? `${token.from}–${token.to}` : token.value }
function remove(index: number) {
  const next = props.modelValue.filter((_, i) => i !== index);
  emit('update:modelValue', next);
  report(props.required && !next.length && !text.value ? uiText("Add a value") : '');
}
function focusInput(event: MouseEvent) {
  if (disabled.value || !(event.target instanceof Element) || event.target.closest('.el-tag__close, input')) return;
  (event.currentTarget as HTMLElement).querySelector('input')?.focus();
}
</script>
<template>
  <div class="token-set" :class="{ 'has-error': error }">
    <div class="token-set-control" :class="{ 'is-disabled': disabled }" @click="focusInput" @focusin="focused = ($event.target as HTMLElement).tagName === 'INPUT'" @focusout="focused = false">
    <ElTag v-for="(token, index) in modelValue" :key="tokenKey(token)" type="info" :closable="!disabled" @close="remove(index)">{{ tagLabel(token) }}</ElTag>
    <slot v-if="!exclusive" name="input" :value="text" :input="input" :keydown="keydown" :commit="() => commit()" :report="report">
      <ElInput :model-value="text" :validate-event="false" :aria-label="label" :aria-invalid="!!error" autocomplete="off" :spellcheck="false" @update:model-value="input" @keydown="keydown" @focus="focused = true" @blur="focused = false; commit()"><template #suffix><span v-show="focused && !inputHint" aria-hidden="true" class="token-set-hint">{{ hint }}</span></template></ElInput>
    </slot>
    </div>
    <div v-if="focused && !exclusive && inputHint?.(text)" class="token-set-examples">{{ inputHint(text) }}</div>
    <div v-if="error && showError" role="alert" class="token-set-error">{{ uiText(error) }}</div>
  </div>
</template>
<style scoped>
.token-set { width: 100%; min-width: 0; }
.token-set-control { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; min-height: 32px; padding: 4px 8px; box-sizing: border-box; border-radius: var(--el-border-radius-base); background: var(--el-fill-color-blank); box-shadow: 0 0 0 1px var(--el-border-color) inset; }
.token-set-control:focus-within { box-shadow: 0 0 0 1px var(--el-color-primary) inset; }
.token-set-control.is-disabled { background: var(--el-disabled-bg-color); }
.token-set-control :deep(.el-input) { flex: 1 1 100px; min-width: min(100px, 100%); max-width: 100%; }
.token-set-control :deep(.el-input__wrapper) { padding: 0; box-shadow: none !important; background: transparent; }
.token-set-control :deep(.el-tag) { max-width: 100%; }
.token-set-hint { color: var(--el-text-color-placeholder); }
.token-set-examples { color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5; margin-top: 4px; }
.token-set-error { color: var(--el-color-danger); font-size: 12px; line-height: 1.5; margin-top: 4px; }
.has-error .token-set-control { box-shadow: 0 0 0 1px var(--el-color-danger) inset; }
</style>
