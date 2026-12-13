<script setup lang="ts">
import { APIError } from '@shared/api';
import { uiText } from '@shared/uiText';
import { computed, inject, onMounted, onUnmounted, ref } from 'vue';
import { ElAlert, ElButton, ElMessage, ElSkeleton } from 'element-plus';
import { CopyDocument, Download, Link } from '@element-plus/icons-vue';
import { useI18n } from '@shared/i18n';
import { ClientUIError, useClientError } from './localization';
import { clientContext } from './context';
import type { ClientRepresentation, RepresentationExport } from './model';
const props = defineProps<{ representation: ClientRepresentation; profile?: string; connectionID: string; groupID?: string; protocol?: string }>();
const session = inject(clientContext)!; const { t } = useI18n();
const { error, errorText } = useClientError(t);
const result = ref<RepresentationExport>(), images = ref<string[]>([]), loading = ref(false), copyFailed = ref(false);
const urls: string[] = []; const controller = new AbortController();
const extension = computed(() => props.representation.kind === 'amnezia_vpn' ? 'vpn' : props.representation.kind === 'apple_relay' ? 'mobileconfig' : ['masque_json', 'singbox_json', 'xray_json'].includes(props.representation.kind) ? 'json' : props.representation.kind === 'mihomo_yaml' ? 'yaml' : props.representation.kind === 'hy2_uri' ? 'txt' : 'conf');
const value = computed(() => (props.representation.subscription ? result.value?.subscription_url : result.value?.body) || '');
function revokeImages() { urls.splice(0).forEach(url => URL.revokeObjectURL(url)); images.value = [] }
async function load() {
  loading.value = true; error.value = ''; copyFailed.value = false; result.value = undefined; revokeImages();
  try {
    const path = `${session.strong.value ? '/session' : ''}/representation`;
    const body = { ...(props.groupID ? { group_id: props.groupID, protocol: props.protocol } : { connection_id: props.connectionID }), representation: props.representation.id, ...(props.representation.routing ? { profile: props.profile } : {}) };
    const data = await session.json<RepresentationExport>(path, { method: 'POST', body, signal: controller.signal });
    if (controller.signal.aborted) return;
    if (!(props.groupID ? data.subscription_url : data.body)?.trim()) throw new ClientUIError('Configuration is empty');
    const scheme = props.representation.import_scheme;
    if (data.import_url && (!scheme || !data.import_url.startsWith(`${scheme}://`))) throw new ClientUIError('Invalid import URL');
    result.value = data;
    if (!props.representation.qr) return;
    const response = await session.response(`${path}/qr`, { method: 'POST', body, signal: controller.signal });
    if (response.headers.get('Content-Type')?.includes('application/json')) {
      const data = await response.json();
      if (controller.signal.aborted) return;
      if (!Array.isArray(data.items) || data.items.some((s: unknown) => typeof s !== 'string' || !/^data:image\/png;base64,[A-Za-z0-9+/=]+$/.test(s))) throw new ClientUIError('Invalid QR code');
      images.value = data.items;
    } else {
      if (!response.headers.get('Content-Type')?.startsWith('image/png')) throw new ClientUIError('Invalid QR code');
      const blob = await response.blob(); if (controller.signal.aborted) return;
      const url = URL.createObjectURL(blob); urls.push(url); images.value = [url];
    }
  } catch (reason) {
    if (!controller.signal.aborted) {
      result.value = undefined;
      revokeImages();
      error.value = reason instanceof APIError && reason.status === 400 && reason.detail ? new ClientUIError(reason.detail) : reason;
    }
  }
  finally { loading.value = false }
}
async function copy() { copyFailed.value = false; try { await navigator.clipboard.writeText(value.value); ElMessage.info(t('Copied')) } catch { copyFailed.value = true } }
function download() {
  if (!result.value) return;
  if (props.representation.kind === 'apple_relay') {
    const query = props.representation.routing && props.profile ? `?${new URLSearchParams({ profile: props.profile })}` : '';
    const a = document.createElement('a'); a.href = `/client/v1${session.strong.value ? '/session' : ''}/representations/${encodeURIComponent(props.connectionID)}/${encodeURIComponent(props.representation.id)}/download${query}`; a.click(); return;
  }
  const url = URL.createObjectURL(new Blob([result.value.body], { type: result.value.content_type }));
  const a = document.createElement('a'); a.href = url; a.download = `vpn.${extension.value}`; a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
onMounted(load); onUnmounted(() => { controller.abort(); revokeImages(); result.value = undefined });
</script>
<template>
  <ElAlert v-if="error || copyFailed" :title="copyFailed ? t('Could not copy. Select and copy the text manually.') : errorText" type="error" :closable="false" show-icon class="form-error" />
  <ElSkeleton v-if="loading" :rows="3" />
  <div v-else class="client-config-details">
    <ElAlert v-if="groupID && result?.notice" :title="uiText(result.notice)" type="info" :closable="false" class="form-notice" />
    <div class="client-config-actions">
      <ElButton v-if="result?.import_url" tag="a" :href="result.import_url" :icon="Link">{{ uiText('Open') }}</ElButton>
      <ElButton :icon="CopyDocument" :disabled="!value" @click="copy">{{ uiText('Copy') }}</ElButton>
      <ElButton v-if="representation.download && !representation.subscription && !groupID" :disabled="!result" :icon="Download" @click="download">{{ uiText('Download') }} .{{ extension }}</ElButton>
      <ElButton v-if="error" @click="load">{{ uiText('Retry') }}</ElButton>
    </div>
    <pre v-if="copyFailed" class="manual-copy" tabindex="0">{{ value }}</pre>
    <p v-if="images.length > 1">{{ uiText('Scan all {count} QR codes in order.', { count: images.length }) }}</p>
    <div class="client-qr-series">
      <figure v-for="(image, index) in images" :key="image">
        <img :src="image" class="client-qr" :alt="uiText('QR code {part} of {count}', { part: index + 1, count: images.length })" width="348" height="348">
        <figcaption v-if="images.length > 1">{{ uiText('QR code {part} of {count}', { part: index + 1, count: images.length }) }}</figcaption>
      </figure>
    </div>
  </div>
</template>
<style scoped>figure { margin: 0; max-width: 100%; }
.manual-copy { white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }</style>
