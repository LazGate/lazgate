<script setup lang="ts">
import { uiText, uiLanguage } from '@shared/uiText';
import { inject, onUnmounted, ref } from 'vue';
import { ElAlert, ElButton, ElTableColumn } from 'element-plus';
import { Delete, Upload } from '@element-plus/icons-vue';
import AppTable from '@shared/AppTable';
import { publicError } from '@shared/error';
import { useI18n } from '@shared/i18n';
import { adminContext } from '../context';
import type { SettingsModel } from './model';
const props = defineProps<{ model: SettingsModel; disabled: boolean; validation?: string; install?: boolean }>();
const emit = defineEmits<{ busy: [value: boolean] }>();
const session = inject(adminContext)!; const { t } = useI18n();
const files = ref<HTMLInputElement>(), archive = ref<HTMLInputElement>(), busy = ref(false), error = ref(''), changed = ref(false);
const controller = new AbortController();
async function request(body: unknown) {
  if (busy.value) return;
  busy.value = true; emit('busy', true); error.value = '';
  try { const result = await session.json<SettingsModel>('/nodes/hysteria-files', { method: 'POST', body, signal: controller.signal }); if (!controller.signal.aborted) { props.model.file_set = result; props.model.file_set_id = result.id; props.model.settings.masquerade.dir = result.id ? `/var/lib/lazgate-hysteria-files/${result.id}` : ''; changed.value = true } }
  catch (reason) { if (!controller.signal.aborted) error.value = publicError(reason, t) }
  finally { busy.value = false; emit('busy', false) }
}
async function upload(event: Event, zip: boolean) {
  const input = event.target as HTMLInputElement, list = [...input.files || []]; if (!list.length) return;
  input.value = '';
  if (list.length > 128 || list.reduce((n, f) => n + f.size, 0) > 8388608 || list.some(f => f.size > (zip ? 2097152 : 4194304))) { error.value = "Up to 128 files, 4 MiB per file, 8 MiB total and 2 MiB per ZIP."; return }
  const body = new FormData(); for (const file of list) body.append(zip ? 'archive' : 'files', file);
  await request(body);
}
onUnmounted(() => controller.abort());
</script>
<template>
  <div class="settings-special-panel">
    <h2>{{ uiText("Masquerade files") }}</h2>
    <ElAlert :title="uiText('Files will be publicly accessible. Do not upload passwords, keys or other secrets.')" type="warning" :closable="false" show-icon class="form-notice" />
    <div class="action-bar"><ElButton :icon="Upload" :disabled="disabled || busy" @click="files?.click()">{{ uiText("Upload files") }}</ElButton><ElButton :icon="Upload" :disabled="disabled || busy" @click="archive?.click()">{{ uiText("Upload ZIP") }}</ElButton></div>
    <input ref="files" type="file" multiple hidden @change="upload($event, false)"><input ref="archive" type="file" accept=".zip,application/zip" hidden @change="upload($event, true)">
    <p class="helper">{{ uiText("The file set must contain index.html at its root. Up to 128 files, 4 MiB per file, 8 MiB total and 2 MiB per ZIP. Each upload replaces the set.") }}</p>
    <ElAlert v-if="error || validation" :title="uiText(error || validation || '')" type="error" :closable="false" show-icon class="form-error" />
    <p v-if="model.settings.masquerade.dir && !model.file_set_id" class="helper">{{ uiText("Current directory:") }} {{ model.settings.masquerade.dir }}</p>
    <AppTable :data="model.file_set?.files || []" :empty-text="uiText('No files uploaded')" row-key="path"><ElTableColumn prop="path" :label="uiText('File')" min-width="180" /><ElTableColumn :label="uiText('Size')" min-width="100"><template #default="{ row }">{{ row.size }} {{ uiText("B") }}</template></ElTableColumn><ElTableColumn :label="uiText('Actions')" width="90"><template #default="{ row }"><ElButton :icon="Delete" :disabled="disabled || busy" :aria-label="uiText('Delete {path}', { path: row.path })" @click="request({ source_id: model.file_set_id, remove_paths: [row.path] })" /></template></ElTableColumn></AppTable>
    <p v-if="changed" class="helper">{{ install ? uiText("Files are ready and will be published after installation.") : uiText("File draft updated. To publish, click \"Save and apply\".") }}</p>
  </div>
</template>
