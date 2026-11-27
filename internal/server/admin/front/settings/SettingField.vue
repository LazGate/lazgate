<script setup lang="ts">
import { uiText, uiLanguage } from '@shared/uiText';
import { passwordInputAttributes } from '@shared/passwordInput';
import { computed, ref, watch } from 'vue';
import { ElCheckbox, ElFormItem, ElInput, ElInputNumber, ElOption, ElSelect, type FormItemInstance } from 'element-plus';
import { get, set, fieldError, type Field, type SettingsModel } from './model';
import FieldHelp from '@shared/FieldHelp.vue';
import QuantityInput from './QuantityInput.vue';
import PortSetInput from '@shared/PortSetInput.vue';
import NumberRangeInput from '@shared/NumberRangeInput.vue';
import IPv4Input from '@shared/IPv4Input.vue';
import IPv4ListInput from '@shared/IPv4ListInput.vue';
const inputError = ref('');
const formItem = ref<FormItemInstance>();
watch(uiLanguage, () => { if (formItem.value?.validateState === 'error') void formItem.value.validate('change').catch(() => false) }, { flush: 'post' });
const props = defineProps<{ field: Field; model: SettingsModel; errors: Record<string, string> }>();
const value = computed({ get: () => get(props.model, props.field.path), set: value => set(props.model, props.field.path, value) });
const rules = computed(() => [{ validator: (_rule: unknown, _value: unknown, done: (error?: Error) => void) => { const message = inputError.value || props.errors[props.field.path] || fieldError(props.field, props.model); done(message ? new Error(uiText(message)) : undefined) }, trigger: ['blur', 'change'] }]);
</script>
<template>
  <ElFormItem ref="formItem" v-if="!field.when || field.when(model)" :error="field.type === 'ports' || field.type === 'number-range' || field.type === 'ipv4' || field.type === 'ipv4-list' ? uiText(inputError) : undefined" :label="uiText(field.label)" :prop="field.path" :required="field.required" :rules="rules" :class="{ 'settings-field-wide': field.wide || field.type === 'textarea', 'settings-checkbox': field.type === 'boolean', 'settings-quantity': field.type === 'bandwidth' || field.type === 'duration' }">
    <template #label><span class="field-label-text">{{ uiText(field.label) }}</span><FieldHelp v-if="field.description" :label="uiText(field.label)" :text="uiText(field.description)" /></template>
    <slot name="control">
    <ElCheckbox v-if="field.type === 'boolean'" v-model="value" :aria-label="uiText(field.label)" />
    <IPv4Input v-else-if="field.type === 'ipv4'" v-model="value" :label="uiText(field.label)" :required="field.required" @validation="inputError = $event" />
    <IPv4ListInput v-else-if="field.type === 'ipv4-list'" v-model="value" :label="uiText(field.label)" @validation="inputError = $event" />
    <PortSetInput v-else-if="field.type === 'ports'" v-model="value" :label="uiText(field.label)" :required="field.required" :show-error="false" @validation="inputError = $event" />
    <NumberRangeInput v-else-if="field.type === 'number-range'" v-model="value" :label="uiText(field.label)" :min="field.min ?? 0" :max="field.max ?? Number.MAX_SAFE_INTEGER" :required="field.required" :off-value="field.offValue" @validation="inputError = $event" />
    <QuantityInput v-else-if="field.type === 'bandwidth' || field.type === 'duration'" v-model="value" :kind="field.type" :label="uiText(field.label)" />
    <ElInputNumber v-else-if="field.type === 'number'" v-model="value" :min="field.min" :max="field.max" :precision="0" controls-position="right" :aria-label="uiText(field.label)" style="width: 100%" />
    <ElSelect v-else-if="field.type === 'select'" v-model="value" :aria-label="uiText(field.label)"><ElOption v-for="item in field.options" :key="item.value" :value="item.value" :label="uiText(item.label)" /></ElSelect>
    <ElInput v-else v-model="value" :type="field.type === 'textarea' ? 'textarea' : field.type === 'password' ? 'password' : 'text'" :rows="field.type === 'textarea' ? 5 : undefined" :show-password="field.type === 'password'" :aria-label="uiText(field.label)" v-bind="field.type === 'password' ? passwordInputAttributes() : { autocomplete: 'off' }" :spellcheck="false" />
    </slot>
  </ElFormItem>
</template>
