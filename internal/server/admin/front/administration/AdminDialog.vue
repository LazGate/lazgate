<script setup lang="ts">
import { message } from '@shared/uiText';
import { messages } from '@shared/messages';

import { passwordInputAttributes } from '@shared/passwordInput';
import { CopyDocument } from '@element-plus/icons-vue';
import { computed, inject, onUnmounted, reactive, ref } from 'vue';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElOption, ElSelect, type FormInstance, type FormRules } from 'element-plus';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import { publicError } from '@shared/error';
import { validPassword } from '../auth/service';
import { adminContext } from '../context';
import { isSelf, roles, type Administrator } from './model';

const props = defineProps<{ admin: Administrator; mode: 'edit' | 'password'; lastOwner: boolean }>();
const emit = defineEmits<{ close: []; saved: [] }>();
const session = inject(adminContext)!;
const { t } = useI18n();
const self = computed(() => isSelf(props.admin, session.principal.value));
const values = reactive({ display_name: props.admin.display_name, role: props.admin.role, status: props.admin.status, current_password: '', password: '', confirm: '' });
const form = ref<FormInstance>(), pending = ref(false), error = ref(''), confirming = ref(false);
const temporaryPassword = ref('');
const title = computed(() => t(props.mode === 'edit' ? 'Edit {login}' : self.value ? 'Change password' : 'Reset password for {login}', { login: props.admin.login }));
const rules = computed<FormRules>(() => ({
  current_password: [{ required: props.mode === 'password' && self.value, message: t("Enter {field}", { field: t("Current password") }), trigger: 'blur' }],
  password: [{ validator: (_rule, value, done) => done(validPassword(value) ? undefined : new Error(t("Password requires at least 6 characters, a letter, a number and a symbol"))), trigger: ['blur', 'change'] }],
  confirm: [{ validator: (_rule, value, done) => done(value === values.password ? undefined : new Error(t("Passwords do not match"))), trigger: ['blur', 'change'] }],
}));
const controller = new AbortController();
async function save() {
  if (pending.value) return;
  pending.value = true; error.value = '';
  try {
    if (props.mode === 'edit') await session.json(`/admins/${encodeURIComponent(props.admin.id)}`, { method: 'PATCH', body: { display_name: values.display_name.trim(), role: values.role, status: values.status }, signal: controller.signal });
    else if (!self.value) {
      const result = await session.json<{ temporary_password: string }>(`/admins/${encodeURIComponent(props.admin.id)}/reset-password`, { method: 'POST', body: {}, signal: controller.signal });
      if (!result.temporary_password) throw new Error('Missing temporary password');
      if (!controller.signal.aborted) { temporaryPassword.value = result.temporary_password; confirming.value = false; emit('saved') }
      return;
    } else await session.json(`/admins/${encodeURIComponent(props.admin.id)}/reset-password`, { method: 'POST', body: { current_password: values.current_password, new_password: values.password }, signal: controller.signal });
    if (!controller.signal.aborted) { session.notify(t("Administrator changes saved")); emit('saved'); emit('close') }
  } catch (reason) { if (!controller.signal.aborted) { error.value = publicError(reason, t); throw reason } }
  finally { pending.value = false }
}
async function submit() {
  if (pending.value || !await form.value?.validate().catch(() => false)) return;
  const destructiveEdit = props.mode === 'edit' && ((props.admin.role === 'owner' && values.role !== 'owner') || (props.admin.status === 'active' && values.status !== 'active'));
  if (destructiveEdit || props.mode === 'password' && !self.value) confirming.value = true;
  else await save().catch(() => {});
}
async function copyPassword() {
  try { await navigator.clipboard.writeText(temporaryPassword.value); session.notify(t("Copied")) }
  catch { error.value = t("Could not copy. Select and copy the password manually.") }
}
onUnmounted(() => { controller.abort(); temporaryPassword.value = ''; values.password = ''; values.current_password = ''; values.confirm = '' });
</script>
<template>
  <ElDialog :model-value="true" destroy-on-close class="application-dialog" :title="title" :close-on-click-modal="false" :show-close="!pending" :close-on-press-escape="!pending" @close="emit('close')">
    <ElAlert v-if="error && !confirming" :title="error" type="error" :closable="false" show-icon class="form-error" />
    <ElAlert v-if="mode === 'edit' && lastOwner" :title="t('The last active owner cannot be demoted or disabled.')" type="warning" :closable="false" show-icon class="form-notice" />
    <template v-if="temporaryPassword">
      <ElAlert :title="t('Password reset and all sessions revoked. Give the temporary password to the administrator; they must change it at the next sign-in. You cannot view this password again after closing this dialog.')" type="success" :closable="false" show-icon class="form-notice" />
      <ElFormItem :label="t('New temporary password')"><code class="temporary-password">{{ temporaryPassword }}</code></ElFormItem>
      <div class="modal-actions"><ElButton :icon="CopyDocument" @click="copyPassword">{{ t("Copy") }}</ElButton><ElButton type="primary" @click="emit('close')">{{ t("Close") }}</ElButton></div>
    </template>
    <ElAlert v-if="mode === 'password' && !self && !temporaryPassword" :title="t('A temporary password will be generated. The administrator must change it at the next sign-in. All their sessions will be terminated.')" type="warning" :closable="false" show-icon class="form-notice" />
    <ElForm v-if="!temporaryPassword" autocomplete="off" ref="form" :model="values" :rules="rules" :disabled="pending" label-position="top" @submit.prevent="submit">
      <template v-if="mode === 'edit'">
        <ElFormItem :label="t('Display name')"><ElInput v-model="values.display_name" name="display_name" autocomplete="off" /></ElFormItem>
        <ElFormItem :label="t('Role')"><ElSelect v-model="values.role" :disabled="lastOwner"><ElOption v-for="role in roles" :key="role" :value="role" :label="t(messages[`role_${role}`] ?? (`role_${role}`))" /></ElSelect></ElFormItem>
        <ElFormItem :label="t('Status')"><ElSelect v-model="values.status" :disabled="lastOwner"><ElOption value="active" :label="t(message('Active', 'record'))" /><ElOption value="deleted" :label="t('Disabled')" /></ElSelect></ElFormItem>
      </template>
      <template v-else-if="self">
        <ElFormItem v-if="self" :label="t('Current password')" prop="current_password"><ElInput v-model="values.current_password" name="current_password" type="password" show-password v-bind="passwordInputAttributes()" /></ElFormItem>
        <ElFormItem :label="t(self ? 'New password' : 'New temporary password')" prop="password"><ElInput v-model="values.password" name="password" type="password" show-password v-bind="passwordInputAttributes()" /></ElFormItem>
        <ElFormItem :label="t('Confirm password')" prop="confirm"><ElInput v-model="values.confirm" name="confirm" type="password" show-password v-bind="passwordInputAttributes()" /></ElFormItem>
      </template>
      <div class="modal-actions"><ElButton :disabled="pending" @click="emit('close')">{{ t("Cancel") }}</ElButton><ElButton native-type="submit" type="primary" :loading="pending">{{ t(mode === 'edit' ? 'Save' : self ? 'Change password' : 'Reset password') }}</ElButton></div>
    </ElForm>
  </ElDialog>
  <ConfirmDialog v-if="confirming" :title="t('Confirm access change?')" :message="t(mode === 'edit' ? 'Administrator permissions will change. Their active sessions will be terminated.' : 'A temporary password will be generated. The administrator must change it at the next sign-in. All their sessions will be terminated.')" :confirm="t('Confirm')" :action="save" @close="confirming = false" />
</template>
<style scoped>
.temporary-password { overflow-wrap: anywhere; user-select: all; }
</style>
