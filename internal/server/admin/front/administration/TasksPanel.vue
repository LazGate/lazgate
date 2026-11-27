<script setup lang="ts">
import { inject, onMounted, onUnmounted, ref } from 'vue';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElSkeleton, ElTableColumn } from 'element-plus';
import AppTable from '@shared/AppTable';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { formatDateTime } from '@shared/datetime';
import { adminContext } from '../context';

interface Task {
  id: string; state: 'waiting' | 'running'; started_at?: string; next_at?: string; on_work: boolean;
  last?: { started_at: string; finished_at: string; duration_ms: number; status: string; error?: string; deleted_sessions?: number; deleted_tokens?: number };
}
const names: Record<string, string> = {
  auth_cleanup: "Session and token cleanup",
  availability_monitor: "Availability checks by country",
  telemetry_aggregation: "Traffic aggregation", telemetry_cleanup: "Statistics history cleanup",
  operation_cleanup: "Operation history cleanup", transport_cleanup: "Message queue cleanup",
  event_cleanup: "Event cleanup", problem_cleanup: "Problem and notification history cleanup",
  node_monitor: "Server health monitoring", queue_worker: "Queue processing",
};
const session = inject(adminContext)!;
const { t, locale } = useI18n();
const items = ref<Task[]>([]), loaded = ref(false), loading = ref(false), error = ref('');
let controller: AbortController | undefined;
async function load() {
  controller?.abort(); controller = new AbortController(); const { signal } = controller;
  loading.value = true; error.value = '';
  try {
    const data = await session.json<{ items: Task[] }>('/system/tasks', { signal });
    if (!signal.aborted) { items.value = data.items; loaded.value = true }
  } catch (e) { if (!signal.aborted) error.value = publicError(e, t) }
  finally { if (!signal.aborted) loading.value = false }
}
const result = (status: string) => uiText(status === 'success' ? "Succeeded" : status === 'cancelled' ? "Interrupted" : "Error");
const duration = (ms: number) => uiText("{seconds} s", { seconds: new Intl.NumberFormat(locale.value, { maximumFractionDigits: 3 }).format(ms / 1000) });
defineExpose({ refresh: load });
onMounted(load); onUnmounted(() => controller?.abort());
</script>
<template>
  <ElAlert v-if="error" :title="error" type="error" show-icon :closable="false" class="form-error" />
  <ElSkeleton v-if="loading && !loaded" :rows="5" animated />
  <AppTable v-else-if="loaded" :data="items" row-key="id">
    <ElTableColumn :label="uiText('Task')" min-width="240"><template #default="{ row }">{{ uiText(names[row.id] || row.id) }}</template></ElTableColumn>
    <ElTableColumn :label="uiText('Current status')" min-width="180"><template #default="{ row }">
      {{ uiText(row.state === 'running' ? "In progress" : "Waiting") }}
      <div v-if="row.started_at" class="task-secondary">{{ formatDateTime(row.started_at, locale, 'seconds') }}</div>
    </template></ElTableColumn>
    <ElTableColumn :label="uiText('Last run')" min-width="190"><template #default="{ row }">
      <template v-if="row.last">{{ formatDateTime(row.last.started_at, locale, 'seconds') }}<div class="task-secondary">{{ duration(row.last.duration_ms) }}</div></template>
      <span v-else class="task-secondary">{{ uiText("Not run yet") }}</span>
    </template></ElTableColumn>
    <ElTableColumn :label="uiText('Last result')" min-width="220"><template #default="{ row }">
      <template v-if="row.last"><span :class="row.last.status === 'error' ? 'task-error' : ''">{{ result(row.last.status) }}</span><div v-if="row.last.error" class="task-reason">{{ row.last.error }}</div></template>
      <div v-if="row.last && row.id === 'auth_cleanup'" class="task-secondary">{{ uiText("Deleted sessions: {sessions}, tokens: {tokens}", { sessions: row.last.deleted_sessions || 0, tokens: row.last.deleted_tokens || 0 }) }}</div>
      <span v-else>—</span>
    </template></ElTableColumn>
    <ElTableColumn :label="uiText('Next run')" min-width="220"><template #default="{ row }">
      <template v-if="row.on_work">{{ uiText("When work arrives") }}<div v-if="row.next_at" class="task-secondary">{{ uiText("Queue check") }}: {{ formatDateTime(row.next_at, locale, 'seconds') }}</div></template>
      <template v-else-if="row.next_at">{{ formatDateTime(row.next_at, locale, 'seconds') }}</template>
      <template v-else>{{ uiText(row.state === 'running' ? "After the current run" : "Awaiting start") }}</template>
    </template></ElTableColumn>
  </AppTable>
</template>
<style scoped>
.task-secondary { color: var(--el-text-color-secondary); font-size: 12px; margin-top: 4px; }
.task-error { color: var(--el-color-danger); }
.task-reason { white-space: pre-wrap; overflow-wrap: anywhere; margin-top: 4px; }
</style>
