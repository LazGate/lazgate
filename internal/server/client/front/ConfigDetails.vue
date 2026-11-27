<script setup lang="ts">
import { uiText } from '@shared/uiText';
import { computed, inject, onMounted, onUnmounted, ref } from 'vue';
import { ElAlert, ElButton, ElMessage, ElSkeleton } from 'element-plus';
import { CopyDocument, Download, Link } from '@element-plus/icons-vue';
import { useI18n } from '@shared/i18n';
import { ClientUIError, useClientError } from './localization';
import { clientContext } from './context';
import type { ClientConfig } from './model';
const props = defineProps<{ config?: ClientConfig; profile?: string; connectionID: string }>();
const session = inject(clientContext)!; const { t } = useI18n();
const { error, errorText } = useClientError(t);
const url = ref(''), images = ref<string[]>([]), loading = ref(false);
const copyFailed = ref(false);
const urls: string[] = []; const controller = new AbortController();
const fileType = computed(() => props.config?.kind === 'apple_relay' ? { extension: 'mobileconfig', mime: 'application/x-apple-aspen-config' } : props.config?.kind === 'masque_json' ? { extension: 'json', mime: 'application/json' } : props.config?.kind === 'amnezia_conf' ? { extension: 'conf', mime: 'text/plain;charset=utf-8' } : undefined);
async function load() {
  loading.value = true; error.value = ''; copyFailed.value = false;
  try {
    if (props.config && ['apple_relay', 'masque_json'].includes(props.config.kind)) return;
    const base = session.strong.value ? '/session' : '';
    let reference: { kind: string; id: string };
    if (props.config) { const importURL = props.config.import_url || ''; if (importURL && !importURL.startsWith('vpn://')) throw new ClientUIError("Invalid import URL"); url.value = importURL; reference = { kind: 'config', id: props.config.id } }
    else { const data = await session.json<{ url: string; id: string }>(`${base}/hp-link`, { method: 'POST', body: { ...(!base ? { token: session.token } : {}), connection_id: props.connectionID, profile: props.profile }, signal: controller.signal }); if (!data.url?.startsWith('happ://')) throw new ClientUIError("Invalid subscription URL"); url.value = data.url; reference = { kind: 'hp_link', id: data.id } }
    const response = await session.response(`${base}/qr`, { method: 'POST', body: { ...(!base ? { token: session.token } : {}), ...reference }, signal: controller.signal });
    if (response.headers.get('Content-Type')?.includes('application/json')) { const data = await response.json(); if (!Array.isArray(data.items) || data.items.some((s: unknown) => typeof s !== 'string' || !/^data:image\/png;base64,[A-Za-z0-9+/=]+$/.test(s))) throw new ClientUIError("Invalid QR code"); images.value = data.items }
    else { if (!response.headers.get('Content-Type')?.startsWith('image/png')) throw new ClientUIError("Invalid QR code"); const blob = await response.blob(); if (controller.signal.aborted) return; const objectURL = URL.createObjectURL(blob); urls.push(objectURL); images.value = [objectURL] }
  } catch (reason) { if (!controller.signal.aborted) error.value = reason }
  finally { loading.value = false }
}
async function copy() { copyFailed.value = false; try { await navigator.clipboard.writeText(url.value || props.config?.config || ''); ElMessage.info(t("Copied")) } catch { error.value = ''; copyFailed.value = true } }
function download() {
  if (!props.config || !fileType.value) return;
  if (props.config.kind === 'apple_relay') {
    const a = document.createElement('a');
    a.href = `/client/v1${session.strong.value ? '/session' : ''}/configs/${encodeURIComponent(props.config.id)}/download`;
    a.click();
    return;
  }
  const objectURL = URL.createObjectURL(new Blob([props.config.config], { type: fileType.value.mime }));
  const a = document.createElement('a'); a.href = objectURL;
  a.download = `${props.config.name.replace(/[^a-zA-Z0-9_.-]+/g, '-') || 'vpn'}.${fileType.value.extension}`;
  a.click(); setTimeout(() => URL.revokeObjectURL(objectURL), 1000);
}
onMounted(load); onUnmounted(() => { controller.abort(); urls.forEach(url => URL.revokeObjectURL(url)); url.value = ''; images.value = [] });
</script>
<template>
  <ElAlert v-if="error || copyFailed" :title="copyFailed ? t('Could not copy. Select and copy the link manually.') : errorText" type="error" :closable="false" show-icon class="form-error" />
  <ElSkeleton v-if="loading" :rows="3" animated />
  <div v-else class="client-config-details"><div class="client-config-actions"><ElButton v-if="url" tag="a" :href="url" :icon="Link">{{ uiText("Open") }}</ElButton><ElButton :icon="CopyDocument" :disabled="!url && !config" @click="copy">{{ config?.import_url ? uiText("Copy vpn://") : uiText("Copy") }}</ElButton><ElButton v-if="fileType" :icon="Download" @click="download">{{ fileType.extension === 'conf' ? uiText("Download .conf") : `${uiText("Download")} .${fileType.extension}` }}</ElButton><ElButton v-if="error" @click="load">{{ uiText("Retry") }}</ElButton></div><div class="client-qr-series"><img v-for="(image, index) in images" :key="image" :src="image" class="client-qr" :alt="`QR ${index + 1}`" width="348" height="348"></div></div>
</template>
