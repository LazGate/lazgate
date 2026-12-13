<script setup lang="ts">
import { uiText, uiLanguage } from '@shared/uiText';
import { passwordInputAttributes } from '@shared/passwordInput';
import { computed, inject, onUnmounted, reactive, ref, watch, nextTick } from 'vue';
import { ElAlert, ElButton, ElCheckbox, ElCheckboxGroup, ElDialog, ElForm, ElFormItem, ElInput, ElOption, ElSelect, type FormInstance, type FormRules } from 'element-plus';
import { useI18n } from '@shared/i18n';
import { useClientError } from './localization';
import { APIError } from '@shared/api';
import { isValidName } from '@shared/names';
import { clientContext } from './context';
import { validClientPassword } from './model';
export type ClientDialogMode = 'setup' | 'login' | 'recover' | 'create' | 'delete';
const props = defineProps<{ mode: ClientDialogMode; connectionID?: string }>();
const emit = defineEmits<{ close: []; mode: [value: ClientDialogMode]; recovery: [value: string] }>();
const session = inject(clientContext)!; const { t } = useI18n();
const { error, errorText } = useClientError(t);
const model = reactive({ password: '', confirm: '', recovery: '', name: `Connection-${(session.summary.value?.connections.length || 0) + 1}`, nodes: [] as string[], connection: props.connectionID || '' });
const form = ref<FormInstance>(), pending = ref(false), partial = ref(false);
const failedServers = ref<{ id: string; name: string }[]>([]);
const titles = { setup: "Set password", login: "Full access", recover: "Access recovery", create: "Create connection", delete: "Delete connection" };
const title = computed(() => uiText(titles[props.mode]));
const available = computed(() => {
  const summary = session.summary.value;
  if (!summary) return [];
  const failed = new Set(failedServers.value.map(node => node.id));
  const existing = new Set(summary.connections.filter(item => item.connection.name === model.name.trim()).map(item => item.connection.node_id));
  return summary.nodes.filter(node => node.status === 'active' && summary.policy.allowed_node_ids.includes(node.id) &&
    (failed.has(node.id) || !existing.has(node.id)));
});
model.nodes = available.value.map(n => n.id);
const groups = computed(() => session.summary.value?.connection_groups || []);
const chosenGroup = computed(() => groups.value.find(group => group.name === model.name.trim()));
const rules = computed<FormRules>(() => ({
  password: [{ validator: (_r, value, done) => done(props.mode === 'login' ? value ? undefined : new Error(uiText("Enter a password")) : validClientPassword(value) ? undefined : new Error(uiText("At least 6 characters: a letter, a number and a symbol."))), trigger: ['blur', 'change'] }],
  confirm: [{ validator: (_r, value, done) => done(value === model.password ? undefined : new Error(uiText("Passwords do not match"))), trigger: ['blur', 'change'] }],
  recovery: [{ required: true, message: uiText("Enter your recovery code"), trigger: 'blur' }],
  name: [{ validator: (_r, value, done) => done(isValidName(value) ? undefined : new Error(t("Use only Latin letters, digits, hyphen (-), dot (.) and underscore (_)."))), trigger: ['blur', 'change'] }],
  nodes: [{ type: 'array', required: true, min: 1, message: uiText("Select at least one server"), trigger: 'change' }],
  connection: [{ required: true, message: uiText("Select a connection"), trigger: 'change' }],
}));
watch(uiLanguage, async () => {
  const invalid = form.value?.fields.filter(field => field.validateState === 'error').map(field => field.prop).filter((prop): prop is string => typeof prop === 'string') || [];
  await nextTick();
  if (invalid.length) await form.value?.validateField(invalid).catch(() => {});
});
const controller = new AbortController();
async function submit() {
  if (pending.value) return; pending.value = true; error.value = '';
  try {
    if (!await form.value?.validate().catch(() => false)) return;
    if (props.mode === 'create') {
      const ids = model.nodes.filter(id => available.value.some(n => n.id === id));
      if (!ids.length) { error.value = "Select an available server"; return }
      const response = await session.json<{ partial?: boolean; connections: { node: { id: string; name: string }; status: string }[] }>('/session/connections', { method: 'POST', body: { group_id: chosenGroup.value?.id, connection_name: model.name.trim(), node_ids: ids }, signal: controller.signal }, 'strong');
      if (response.partial) {
        partial.value = true;
        failedServers.value = response.connections.filter(item => item.status === 'error').map(item => item.node);
        const failed = new Set(failedServers.value.map(node => node.id));
        model.nodes = model.nodes.filter(id => failed.has(id));
      }
      await session.loadSummary();
      if (response.partial) {
        model.nodes = model.nodes.filter(id => available.value.some(n => n.id === id));
        error.value = "Some connections could not be created. Successfully created connections have been saved. Retry for the remaining servers.";
        return;
      }
    } else if (props.mode === 'delete') {
      await session.json('/session/connections', { method: 'DELETE', body: { connection_id: model.connection }, signal: controller.signal }, 'strong'); await session.loadSummary();
    } else {
      const code = await session.authorize(props.mode, model.password, model.recovery);
      if (code) emit('recovery', code);
    }
    emit('close');
  } catch (reason) { if (!controller.signal.aborted) error.value = reason instanceof APIError && reason.status === 401 ? "Invalid sign-in or recovery credentials." : reason }
  finally { pending.value = false }
}
onUnmounted(() => { controller.abort(); model.password = ''; model.confirm = ''; model.recovery = '' });
</script>
<template>
  <ElDialog :model-value="true" destroy-on-close class="application-dialog" :title="title" :close-on-click-modal="false" :show-close="!pending" :close-on-press-escape="!pending" @close="emit('close')">
    <ElAlert v-if="error" :title="errorText" type="error" :closable="false" show-icon class="form-error">
      <ul v-if="failedServers.length"><li v-for="node in failedServers" :key="node.id">{{ node.name }}</li></ul>
    </ElAlert>
    <ElForm :autocomplete="mode === 'login' ? 'on' : 'off'" ref="form" :model="model" :rules="rules" :validate-on-rule-change="false" :disabled="pending" label-position="top" @submit.prevent="submit">
      <template v-if="['setup', 'login', 'recover'].includes(mode)">
        <ElFormItem v-if="mode === 'recover'" :label="uiText('Recovery code')" prop="recovery"><ElInput v-model="model.recovery" name="recovery_code" autocomplete="one-time-code" autocapitalize="none" :spellcheck="false" autofocus /></ElFormItem>
        <ElFormItem :label="mode === 'recover' ? uiText('New password') : uiText('Password')" prop="password"><ElInput v-model="model.password" name="password" type="password" show-password v-bind="passwordInputAttributes(mode === 'login')" :autofocus="mode !== 'recover'" /></ElFormItem>
        <ElFormItem v-if="mode !== 'login'" :label="uiText('Confirm password')" prop="confirm"><ElInput v-model="model.confirm" name="confirm" type="password" show-password v-bind="passwordInputAttributes()" /></ElFormItem>
      </template>
      <template v-else-if="mode === 'create'"><ElFormItem :label="uiText('Connection name')" prop="name"><ElSelect v-model="model.name" class="connection-name-select" filterable allow-create default-first-option :reserve-keyword="false" :disabled="partial">
          <ElOption v-for="group in groups" :key="group.id" :value="group.name" :label="group.name" />
        </ElSelect></ElFormItem><ElFormItem :label="uiText('Servers')" prop="nodes"><ElCheckboxGroup v-model="model.nodes" class="node-option-list"><ElCheckbox v-for="node in available" :key="node.id" :value="node.id">{{ node.name }}</ElCheckbox></ElCheckboxGroup></ElFormItem></template>
      <template v-else><ElFormItem :label="uiText('Connection')" prop="connection"><ElSelect v-model="model.connection" :disabled="!!connectionID"><ElOption v-for="item in session.summary.value?.connections || []" :key="item.connection.id" :value="item.connection.id" :label="`${item.connection.name} · ${item.node.name}`" /></ElSelect></ElFormItem><p class="helper">{{ uiText("The connection will be deleted. The change may take some time to apply on the server.") }}</p></template>
      <div class="modal-actions"><ElButton v-if="mode === 'login'" @click="emit('mode', 'recover')">{{ uiText("Recover access") }}</ElButton><ElButton v-else-if="mode === 'recover'" @click="emit('mode', 'login')">{{ uiText("Back") }}</ElButton><ElButton v-else :disabled="pending" @click="emit('close')">{{ uiText("Cancel") }}</ElButton><ElButton native-type="submit" type="primary" :loading="pending">{{ mode === 'login' ? uiText("Sign in") : mode === 'recover' ? uiText("Reset password") : mode === 'delete' ? uiText("Delete") : mode === 'create' ? uiText("Create") : uiText("Set password") }}</ElButton></div>
    </ElForm>
  </ElDialog>
</template>
