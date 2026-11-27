<script setup lang="ts">
import { messages } from '@shared/messages';

import PreferenceControls from '@shared/PreferenceControls.vue';
import { browserPreferences, saveBrowserPreferences, type UserPreferences } from '@shared/preferences';
import { passwordInputAttributes } from '@shared/passwordInput';
import { computed, inject, onMounted, onUnmounted, reactive, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElDialog, ElForm, ElFormItem, ElInput, type FormInstance, type FormRules } from 'element-plus';
import { APIError } from '@shared/api';
import { authContext } from './context';
import { validPassword, type Session } from './service';

const context = inject(authContext)!;
const route = useRoute();
const { t, locale } = useI18n();
async function saveLocalPreferences(preferences: UserPreferences) { saveBrowserPreferences(preferences) }
const invitation = computed(() => route.name === 'invite');
const fields = reactive({ login: '', password: '', confirmation: '', code: '', displayName: '' });
const change = reactive({ password: '', confirmation: '' });
const form = ref<FormInstance>(), changeForm = ref<FormInstance>();
const changeToken = ref(''), pending = ref(false), changePending = ref(false), error = ref(''), modalError = ref('');
let controller = new AbortController();

const required = (field: string) => ({ required: true, whitespace: true, message: t("Enter {field}", { field: t(messages[field] ?? (field)) }), trigger: 'blur' });
const rules = computed<FormRules>(() => ({
  login: [required('login')],
  code: invitation.value ? [required('inviteCode')] : [],
  password: [required('password'), ...(invitation.value ? [{ validator: (_: unknown, value: string, done: (error?: Error) => void) => done(validPassword(value) ? undefined : new Error(t("Password requires at least 6 characters, a letter, a number and a symbol"))), trigger: 'blur' }] : [])],
  confirmation: invitation.value ? [{ validator: (_: unknown, value: string, done: (error?: Error) => void) => done(value === fields.password && Boolean(value) ? undefined : new Error(t("Passwords do not match"))), trigger: 'blur' }] : [],
}));
const changeRules = computed<FormRules>(() => ({
  password: [{ validator: (_: unknown, value: string, done: (error?: Error) => void) => done(validPassword(value) ? undefined : new Error(t("Password requires at least 6 characters, a letter, a number and a symbol"))), trigger: 'blur' }],
  confirmation: [{ validator: (_: unknown, value: string, done: (error?: Error) => void) => done(value === change.password && Boolean(value) ? undefined : new Error(t("Passwords do not match"))), trigger: 'blur' }],
}));

function message(reason: unknown, kind: 'login' | 'invite' | 'change') {
  if (!(reason instanceof APIError)) return t("The request failed. Please try again.");
  const text = reason.status === 429 ? t("Too many attempts. Please try again later.") : reason.status >= 500 ? t("The request failed. Please try again.")
    : t(kind === 'invite' ? 'The invitation is invalid or expired' : kind === 'change' ? 'Could not change the password. Sign in again and retry.' : 'Invalid login or password');
  return reason.errorID ? `${text} ${t("Error ID: {id}", { id: reason.errorID })}` : text;
}

function closeChange() {
  changeToken.value = ''; change.password = ''; change.confirmation = ''; modalError.value = '';
  context.service.clear();
}
watch(() => route.fullPath, () => {
  controller.abort(); controller = new AbortController();
  Object.assign(fields, { login: '', password: '', confirmation: '', code: '', displayName: '' });
  closeChange(); error.value = ''; pending.value = false; changePending.value = false;
  form.value?.clearValidate();
});
onUnmounted(() => { controller.abort(); fields.password = ''; change.password = '' });
onMounted(() => document.title = context.name);

async function submit() {
  if (pending.value || !await form.value?.validate().catch(() => false)) return;
  pending.value = true; error.value = '';
  const { signal } = controller;
  try {
    const result = invitation.value
      ? await context.service.enroll({ invite_token: String(route.params.token), invite_code: fields.code.trim(), login: fields.login.trim(), display_name: fields.displayName.trim(), password: fields.password }, signal)
      : await context.service.login(fields.login.trim(), fields.password, signal);
    if (signal.aborted) return;
    fields.password = ''; fields.confirmation = '';
    if ('must_change_password' in result && result.must_change_password) {
      context.service.clear(); changeToken.value = result.password_change_token;
    } else { context.service.save(result as Session); context.enter() }
  } catch (reason) { if (!signal.aborted) error.value = message(reason, invitation.value ? 'invite' : 'login') }
  finally { if (!signal.aborted) pending.value = false }
}

async function changePassword() {
  if (changePending.value || !await changeForm.value?.validate().catch(() => false)) return;
  changePending.value = true; modalError.value = '';
  const { signal } = controller;
  try {
    const result = await context.service.changePassword(changeToken.value, change.password, signal);
    if (signal.aborted) return;
    context.service.save(result); changeToken.value = ''; change.password = ''; change.confirmation = '';
    context.enter();
  } catch (reason) { if (!signal.aborted) modalError.value = message(reason, 'change') }
  finally { if (!signal.aborted) changePending.value = false }
}
</script>

<template>
  <main class="auth-shell">
    <div class="auth-preferences"><PreferenceControls :preferences="browserPreferences" :save="saveLocalPreferences" /></div>
    <div class="auth-panel">
      <h1>{{ invitation ? t("Administrator registration") : context.name }}</h1>
      <ElForm :autocomplete="invitation ? 'off' : 'on'" ref="form" :model="fields" :rules="rules" label-position="top" size="large" :disabled="pending" :validate-on-rule-change="false" scroll-to-error :aria-busy="pending" @submit.prevent="submit">
        <ElFormItem v-if="invitation" :label="t('Invitation code')" prop="code" for="invite-code"><ElInput id="invite-code" v-model="fields.code" name="invite_code" autocomplete="one-time-code" placeholder="XXXX-XXXX-XXXX" autofocus /></ElFormItem>
        <ElFormItem :label="t('Login')" prop="login" for="admin-login"><ElInput id="admin-login" v-model="fields.login" name="login" :autocomplete="invitation ? 'off' : 'username'" :autofocus="!invitation" /></ElFormItem>
        <ElFormItem v-if="invitation" :label="t('Display name')" prop="displayName" for="display-name"><ElInput id="display-name" v-model="fields.displayName" name="display_name" autocomplete="name" /></ElFormItem>
        <ElFormItem :label="t('Password')" prop="password" for="admin-password"><ElInput id="admin-password" v-model="fields.password" name="password" type="password" show-password v-bind="passwordInputAttributes(!invitation)" /></ElFormItem>
        <ElFormItem v-if="invitation" :label="t('Confirm password')" prop="confirmation" for="confirm-password"><ElInput id="confirm-password" v-model="fields.confirmation" name="confirm_password" type="password" show-password v-bind="passwordInputAttributes()" /></ElFormItem>
        <p v-if="invitation" class="helper auth-help">{{ t("At least 6 characters: a letter, a number and a symbol.") }}</p>
        <ElAlert v-if="error" type="error" :title="error" :closable="false" show-icon class="form-error" />
        <ElButton native-type="submit" type="primary" :loading="pending" class="auth-submit">{{ invitation ? t("Register") : t("Sign in") }}</ElButton>
      </ElForm>
    </div>
    <ElDialog v-if="changeToken" :model-value="true" :title="t('Change administrator password')" :show-close="!changePending" :close-on-press-escape="!changePending" :close-on-click-modal="false" destroy-on-close class="application-dialog" @close="closeChange">
      <ElForm autocomplete="off" ref="changeForm" :model="change" :rules="changeRules" label-position="top" :disabled="changePending" scroll-to-error :aria-busy="changePending" @submit.prevent="changePassword">
        <ElAlert type="info" :title="t('Change your password before entering the admin panel.')" :closable="false" class="form-notice" />
        <ElFormItem :label="t('New password')" prop="password" for="new-password"><ElInput id="new-password" v-model="change.password" name="new_password" type="password" show-password v-bind="passwordInputAttributes()" autofocus /></ElFormItem>
        <ElFormItem :label="t('Confirm password')" prop="confirmation" for="new-confirmation"><ElInput id="new-confirmation" v-model="change.confirmation" name="confirm_password" type="password" show-password v-bind="passwordInputAttributes()" /></ElFormItem>
        <p class="helper auth-help">{{ t("At least 6 characters: a letter, a number and a symbol.") }}</p>
        <ElAlert v-if="modalError" type="error" :title="modalError" :closable="false" show-icon class="form-error" />
        <div class="modal-actions"><ElButton :disabled="changePending" @click="closeChange">{{ t("Cancel") }}</ElButton><ElButton native-type="submit" type="primary" :loading="changePending">{{ t("Change password and sign in") }}</ElButton></div>
      </ElForm>
    </ElDialog>
  </main>
</template>

<style scoped>
.auth-preferences { position: absolute; top: 16px; right: 16px; left: 16px; display: flex; justify-content: flex-end; }
.auth-shell { padding-top: 96px; }
</style>
