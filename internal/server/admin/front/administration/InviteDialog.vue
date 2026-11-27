<script setup lang="ts">
import { messages } from '@shared/messages';

import { computed, inject, onUnmounted, reactive, ref } from 'vue';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElDialog, ElForm, ElFormItem, ElInput, ElOption, ElSelect, type FormInstance, type FormRules } from 'element-plus';
import { CopyDocument } from '@element-plus/icons-vue';
import { adminContext } from '../context';
import { publicError } from '@shared/error';
import { roles, type InviteResult } from './model';

const emit = defineEmits<{ close: []; created: [] }>();
const session = inject(adminContext)!;
const { t } = useI18n();
const values = reactive({ role: 'admin', ttl: '24h', note: '' });
const form = ref<FormInstance>(), result = ref<InviteResult>(), pending = ref(false), error = ref('');
const rules = computed<FormRules>(() => ({ role: [{ required: true, message: t("Enter {field}", { field: t("Role") }) }], ttl: [{ required: true, message: t("Enter {field}", { field: t("Valid for") }) }] }));
const controller = new AbortController();
async function submit() {
  if (pending.value) return;
  pending.value = true; error.value = '';
  try {
    if (!await form.value?.validate().catch(() => false)) return;
    const response = await session.json<InviteResult>('/admin-invites', { method: 'POST', body: { ...values, note: values.note.trim() }, signal: controller.signal });
    if (!controller.signal.aborted) { result.value = response; emit('created') }
  } catch (reason) { if (!controller.signal.aborted) error.value = publicError(reason, t) }
  finally { pending.value = false }
}
async function copy(value: string) { try { await navigator.clipboard.writeText(value); session.notify(t("Copied")) } catch { error.value = t("Could not copy. Select and copy the link manually.") } }
onUnmounted(() => { controller.abort(); result.value = undefined });
</script>
<template>
  <ElDialog :model-value="true" destroy-on-close class="application-dialog" :title="t(result ? 'Invitation created' : 'Create invitation')" :close-on-click-modal="false" :show-close="!pending" :close-on-press-escape="!pending" @close="emit('close')">
    <ElAlert v-if="error" type="error" :title="error" :closable="false" show-icon class="form-error" />
    <ElForm v-if="!result" ref="form" :model="values" :rules="rules" :disabled="pending" label-position="top" @submit.prevent="submit">
      <ElFormItem :label="t('Role')" prop="role"><ElSelect v-model="values.role"><ElOption v-for="role in roles" :key="role" :value="role" :label="t(messages[`role_${role}`] ?? (`role_${role}`))" /></ElSelect></ElFormItem>
      <ElFormItem :label="t('Valid for')" prop="ttl"><ElSelect v-model="values.ttl"><ElOption v-for="ttl in ['24h', '72h', '168h']" :key="ttl" :value="ttl" :label="t(messages[`ttl_${ttl}`] ?? (`ttl_${ttl}`))" /></ElSelect></ElFormItem>
      <ElFormItem :label="t('Note')"><ElInput v-model="values.note" name="note" autocomplete="off" /></ElFormItem>
      <div class="modal-actions"><ElButton :disabled="pending" @click="emit('close')">{{ t("Cancel") }}</ElButton><ElButton native-type="submit" type="primary" :loading="pending">{{ t("Create invitation") }}</ElButton></div>
    </ElForm>
    <template v-else><ElAlert type="warning" :title="t('The link and code are shown only once. Share them with the invited administrator.')" :closable="false" show-icon class="form-notice" /><ElForm label-position="top">
      <ElFormItem :label="t('Registration link')"><ElInput :model-value="result.invite_url" readonly autocomplete="off" /><ElButton :icon="CopyDocument" class="copy-field-button" @click="copy(result.invite_url)">{{ t("Copy") }}</ElButton></ElFormItem>
      <ElFormItem :label="t('Invitation code')"><ElInput :model-value="result.invite_code" readonly autocomplete="off" /><ElButton :icon="CopyDocument" class="copy-field-button" @click="copy(result.invite_code)">{{ t("Copy") }}</ElButton></ElFormItem>
    </ElForm><div class="modal-actions"><ElButton @click="emit('close')">{{ t("Close") }}</ElButton></div></template>
  </ElDialog>
</template>
