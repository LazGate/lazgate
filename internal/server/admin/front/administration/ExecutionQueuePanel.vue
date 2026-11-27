<script setup lang="ts">
import { inject, onMounted, onUnmounted, ref } from 'vue';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElSkeleton, ElTableColumn } from 'element-plus';
import { ArrowLeft, ArrowRight } from '@lucide/vue';
import AppTable from '@shared/AppTable';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { formatDateTime } from '@shared/datetime';
import { adminContext } from '../context';
import { stepName } from '../nodes/operationProgress';

interface Entry {
  id: string; type: string; node_id: string | null; node_name: string; operation_id: string | null;
  state: 'waiting' | 'running' | 'retry'; wait_reason: string; created_at_ms: number;
  next_attempt_ms?: number; attempts: number; last_error?: string;
}
const reasons: Record<string, string> = {
  worker: "Waiting for queue processing", schedule: "Scheduled for the specified time",
  retry: "Retrying after an error", confirmation: "Waiting for confirmation or the next check",
  sync: "Waiting for connection synchronization confirmation", lease_expired: "Waiting to be reassigned for execution",
  executing: "Task assigned for execution",
};
const stateName = (state: string) => uiText(state === 'running' ? "In progress" : state === 'retry' ? "Waiting to retry" : "Waiting");
const name = (type: string) => type === 'node.auth.refresh' ? uiText("Connection synchronization") : stepName(type);
const session = inject(adminContext)!;
const { t, locale } = useI18n();
const items = ref<Entry[]>([]), loaded = ref(false), loading = ref(false), error = ref(''), offset = ref(0), more = ref(false);
let controller: AbortController | undefined;
async function load() {
  controller?.abort(); controller = new AbortController(); const { signal } = controller;
  loading.value = true; error.value = '';
  try {
    const data = await session.json<{ items: Entry[]; has_more: boolean }>(`/system/queue?offset=${offset.value}`, { signal });
    if (!signal.aborted) { items.value = data.items; more.value = data.has_more; loaded.value = true }
  } catch (e) { if (!signal.aborted) error.value = publicError(e, t) }
  finally { if (!signal.aborted) loading.value = false }
}
function move(n: number) { offset.value += n * 50; void load() }
defineExpose({ refresh: load });
onMounted(load); onUnmounted(() => controller?.abort());
</script>
<template>
  <ElAlert v-if="error" :title="error" type="error" show-icon :closable="false" class="form-error" />
  <ElSkeleton v-if="loading && !loaded" :rows="4" animated />
  <AppTable v-else-if="loaded" :data="items" row-key="id">
    <ElTableColumn :label="uiText('Task')" min-width="220"><template #default="{ row }">
      {{ name(row.type) }}
      <div v-if="row.operation_id" class="queue-detail"><RouterLink :to="`/nodes/operations/${row.operation_id}`">{{ uiText("Open operation") }}</RouterLink></div>
    </template></ElTableColumn>
    <ElTableColumn :label="t('Server')" min-width="160"><template #default="{ row }">
      <RouterLink v-if="row.node_id" :to="`/nodes/${row.node_id}`">{{ row.node_name || uiText("Server") }}</RouterLink>
      <span v-else>{{ row.node_name || uiText("Server unavailable") }}</span>
    </template></ElTableColumn>
    <ElTableColumn :label="uiText('State')" min-width="220"><template #default="{ row }">
      {{ stateName(row.state) }}<div class="queue-detail queue-muted">{{ uiText(reasons[row.wait_reason] || row.wait_reason) }}</div>
    </template></ElTableColumn>
    <ElTableColumn :label="uiText('Queued since')" min-width="160"><template #default="{ row }">{{ formatDateTime(row.created_at_ms, locale) }}</template></ElTableColumn>
    <ElTableColumn :label="uiText('Next attempt')" min-width="170"><template #default="{ row }">{{ row.next_attempt_ms ? formatDateTime(row.next_attempt_ms, locale) : '—' }}</template></ElTableColumn>
    <ElTableColumn :label="uiText('Attempts')" prop="attempts" width="100" />
    <ElTableColumn :label="uiText('Last issue')" min-width="220"><template #default="{ row }"><span class="queue-reason">{{ row.last_error === '<redacted>' ? uiText("Details are hidden because they may contain secrets.") : row.last_error || '—' }}</span></template></ElTableColumn>
  </AppTable>
  <div v-if="more || offset" class="queue-pagination">
    <ElButton :icon="ArrowLeft" :disabled="loading || !offset" :aria-label="uiText('Back')" :title="uiText('Back')" @click="move(-1)" />
    <span>{{ Math.floor(offset / 50) + 1 }}</span>
    <ElButton :icon="ArrowRight" :disabled="loading || !more" :aria-label="uiText('Next')" :title="uiText('Next')" @click="move(1)" />
  </div>
</template>
<style scoped>
.queue-detail { font-size: 12px; margin-top: 4px; }
.queue-muted { color: var(--el-text-color-secondary); }
.queue-reason { white-space: pre-wrap; overflow-wrap: anywhere; }
.queue-pagination { display: flex; justify-content: flex-end; align-items: center; gap: 12px; margin-top: 16px; }
</style>
