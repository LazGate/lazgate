<script setup lang="ts">
import { ElAlert, ElButton, ElDialog, ElSkeleton } from 'element-plus';
import { computed, inject, onMounted, onUnmounted, ref } from 'vue';
import { useI18n } from '@shared/i18n';
import { Copy } from '@lucide/vue';
import { publicError } from '@shared/error';
import { adminContext } from '../context';
import type { Enrollment } from '../models';
const props = defineProps<{ userID: string; enrollment?: Enrollment; nodes?: { id: string; name: string }[] }>();
const emit = defineEmits<{ close: [] }>();
const session = inject(adminContext)!;
const { t } = useI18n();
const url = ref(''), qr = ref(''), loading = ref(true), error = ref('');
const failures = computed(() => props.enrollment?.results.filter(item => item.status === 'error') || []);
const controller = new AbortController();
async function load() {
  error.value = ''; loading.value = true;
  try {
    if (!url.value) url.value = props.enrollment?.config_page || (await session.json<{ config_page: string }>('/tokens', { method: 'POST', body: { scope: 'portal', user_id: props.userID }, signal: controller.signal })).config_page;
    const image = await session.blob('/qr', { method: 'POST', body: { value: url.value }, signal: controller.signal });
    if (controller.signal.aborted) return;
    if (qr.value) URL.revokeObjectURL(qr.value);
    qr.value = URL.createObjectURL(image);
  } catch (reason) { if (!controller.signal.aborted) error.value = publicError(reason, t) }
  finally { loading.value = false }
}
async function copy() { try { await navigator.clipboard.writeText(url.value); session.notify(t("Copied")) } catch { error.value = t("Could not copy. Select and copy the link manually.") } }
onMounted(load);
onUnmounted(() => { controller.abort(); if (qr.value) URL.revokeObjectURL(qr.value) });
</script>
<template>
  <ElDialog :model-value="true" :close-on-click-modal="false" destroy-on-close class="application-dialog" :title="enrollment ? t('User created') : t('User page')" @close="emit('close')">
    <div class="modal-form">
      <p v-if="enrollment">{{ enrollment.user.display_name || enrollment.user.username }}</p>
      <ElSkeleton v-if="loading" :rows="3" animated />
      <div v-if="url" class="portal-content">
        <div class="portal-actions"><span class="token-url">{{ url }}</span><ElButton @click="copy"><Copy :size="16" aria-hidden="true" />{{ t("Copy") }}</ElButton></div>
        <img v-if="qr" class="portal-qr" :src="qr" :alt="t('User page QR')" width="288" height="288">
      </div>
      <ul v-if="failures.length" class="error-notice"><li v-for="item in failures" :key="item.node_id">{{ nodes?.find(node => node.id === item.node_id)?.name || item.node_id }}: {{ t("Could not create connection.") }} <span v-if="item.error_id">{{ t("Error ID: {id}", { id: item.error_id }) }}</span></li></ul>
      <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon />
      <div class="modal-actions"><ElButton v-if="error" @click="load">{{ t("Retry") }}</ElButton><ElButton @click="emit('close')">{{ t("Close") }}</ElButton></div>
    </div>
  </ElDialog>
</template>
