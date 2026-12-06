<script setup lang="ts">
import { message } from '@shared/uiText';

import { computed, inject, onMounted, onUnmounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElDropdown, ElDropdownItem, ElDropdownMenu, ElSkeleton, ElTabs, ElTabPane } from 'element-plus';
import { Ellipsis } from '@lucide/vue';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { formatDateTime } from '@shared/datetime';
import { serviceName } from '@shared/serviceName';
import { adminContext } from '../context';
import PageHeader from '../PageHeader.vue';
import { formatBytes } from '../dashboard/model';
import ProblemsPanel from './ProblemsPanel.vue';
import TasksPanel from './TasksPanel.vue';
import ExecutionQueuePanel from './ExecutionQueuePanel.vue';
import AvailabilitySummary from './AvailabilitySummary.vue';

interface Summary {
  name: string; version: string; started_at: string; uptime_seconds: number; timezone: string;
  backend: string; public_url: string;
  databases: { role: string; size_bytes: number | null; wal_bytes?: number; free_bytes?: number }[];
}
const session = inject(adminContext)!;
const route = useRoute(), router = useRouter();
const { t, locale } = useI18n();
const summary = ref<Summary>(), loading = ref(false), error = ref('');
const problemPanel = ref<InstanceType<typeof ProblemsPanel>>();
const tasksPanel = ref<InstanceType<typeof TasksPanel>>();
const queuePanel = ref<InstanceType<typeof ExecutionQueuePanel>>();
const availabilitySummary = ref<InstanceType<typeof AvailabilitySummary>>();
function refresh() { void load(); void availabilitySummary.value?.refresh(); if (tab.value === 'errors') void problemPanel.value?.refresh(); if (tab.value === 'tasks') void tasksPanel.value?.refresh(); if (tab.value === 'queue') void queuePanel.value?.refresh() }
const controller = new AbortController();
const tabs = computed(() => [
  { name: 'errors', label: uiText("Errors"), message: '' },
  { name: 'tasks', label: uiText("Background tasks"), message: '' },
  { name: 'queue', label: uiText("Execution queue"), message: '' },
]);
const tab = computed({
  get: () => tabs.value.some(item => item.name === route.query.tab) ? String(route.query.tab) : 'errors',
  set: value => { void router.replace({ query: { ...route.query, tab: value === 'errors' ? undefined : value } }) },
});
const actions = computed(() => [
  { path: '/administration/updates', label: uiText('Updates'), visible: session.can('settings:write') && session.can('nodes:write') },
  { path: '/administration/settings', label: uiText("{serviceName} settings", { serviceName: serviceName.value }), visible: session.can('settings:write') },
  { path: '/administration/policies', label: uiText("Access policies"), visible: session.can('users:write') },
  { path: '/administration/invites', label: t("Invitations"), visible: session.principal.value?.role === 'owner' },
  { path: '/administration/admins', label: t("Administrators"), visible: session.principal.value?.role === 'owner' },
  { path: '/administration/audit', label: uiText("Audit log"), visible: session.can('audit:read') },
].filter(action => action.visible));
const roles = computed<Record<string, string>>(() => ({ main: uiText("Application data"), auth: uiText("Access and sessions"), transport: uiText("Message delivery") }));
const bytes = (value: number | undefined | null) => value == null ? uiText(message("Unavailable", "availability")) : formatBytes(value, locale.value);
const uptime = computed(() => {
  const seconds = summary.value?.uptime_seconds ?? 0;
  return uiText("{days}d {hours}h {minutes}m", { days: Math.floor(seconds / 86400), hours: Math.floor(seconds / 3600) % 24, minutes: Math.floor(seconds / 60) % 60 });
});
async function load() {
  if (loading.value) return;
  loading.value = true; error.value = '';
  try { summary.value = await session.json<Summary>('/system/summary', { signal: controller.signal }) }
  catch (e) { if (!controller.signal.aborted) error.value = publicError(e, t) }
  finally { loading.value = false }
}
onMounted(load);
onUnmounted(() => controller.abort());
</script>

<template>
  <PageHeader :title="t('Administration')" back="/" refresh :loading="loading" @refresh="refresh">
    <template v-if="actions.length" #actions>
      <ElDropdown trigger="click" @command="path => router.push(path)">
        <ElButton text :icon="Ellipsis" :title="uiText('Actions')" :aria-label="uiText('Actions')" />
        <template #dropdown><ElDropdownMenu>
          <ElDropdownItem v-for="action in actions" :key="action.path" :command="action.path">{{ action.label }}</ElDropdownItem>
        </ElDropdownMenu></template>
      </ElDropdown>
    </template>
  </PageHeader>
  <ElAlert v-if="error" :title="error" type="error" show-icon :closable="false" class="form-error" />
  <ElSkeleton v-if="loading && !summary" :rows="6" animated />
  <div v-if="summary" class="system-summary">
    <section>
      <h2>{{ uiText("General information") }}</h2>
      <dl>
        <div><dt>{{ uiText("Service name") }}</dt><dd>{{ summary.name }}</dd></div>
        <div><dt>{{ uiText("Version") }}</dt><dd>{{ summary.version || uiText(message("Unavailable", "availability")) }}</dd></div>
        <div><dt>{{ uiText("Time zone") }}</dt><dd>{{ summary.timezone }}</dd></div>
        <div><dt>{{ uiText("Started") }}</dt><dd>{{ formatDateTime(summary.started_at, locale) }}</dd></div>
        <div><dt>{{ uiText("Uptime") }}</dt><dd>{{ uptime }}</dd></div>
      </dl>
    </section>
    <section>
      <h2>{{ uiText("Storage") }}</h2>
      <dl><div><dt>{{ uiText("Database") }}</dt><dd>{{ summary.backend === 'sqlite' ? 'SQLite' : 'PostgreSQL' }}</dd></div></dl>
      <div v-for="db in summary.databases" :key="db.role" class="database">
        <div class="database-size"><span>{{ roles[db.role] }}</span><strong>{{ bytes(db.size_bytes) }}</strong></div>
        <p v-if="summary.backend === 'sqlite'">{{ uiText("Write-ahead log (WAL)") }}: {{ bytes(db.wal_bytes) }}<br>{{ uiText("Free disk space") }}: {{ bytes(db.free_bytes) }}</p>
      </div>
      <p v-if="summary.backend !== 'sqlite'" class="helper">{{ uiText("The size of the entire PostgreSQL database. Sections sharing a database show the same size. Free disk space on the remote server is not checked.") }}</p>
    </section>
    <section>
      <h2>HTTPS</h2>
      <dl>
        <div><dt>{{ uiText("Public address") }}</dt><dd class="public-url">{{ summary.public_url || uiText(message("Not set", "value-masculine")) }}</dd></div>
        <div><dt>{{ uiText("Availability") }}</dt><dd><AvailabilitySummary ref="availabilitySummary" /></dd></div>
      </dl>
    </section>
  </div>
  <ElTabs v-model="tab" class="system-tabs">
    <ElTabPane name="errors" :label="uiText('Errors')" lazy><ProblemsPanel v-if="tab === 'errors'" ref="problemPanel" /></ElTabPane>
    <ElTabPane name="tasks" :label="uiText('Background tasks')" lazy><TasksPanel v-if="tab === 'tasks'" ref="tasksPanel" /></ElTabPane>
    <ElTabPane name="queue" :label="uiText('Execution queue')" lazy><ExecutionQueuePanel v-if="tab === 'queue'" ref="queuePanel" /></ElTabPane>
  </ElTabs>
</template>

<style scoped>
.system-summary { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 32px; padding: 0 0 28px; }
section { min-width: 0; }
h2 { font-size: 15px; margin: 0 0 16px; }
dl { margin: 0; display: grid; gap: 10px; font-size: 14px; }
dl > div { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 4px 16px; }
dt, .helper, .database p { color: var(--el-text-color-secondary); }
dd { margin: 0; overflow-wrap: anywhere; }
.database { margin-top: 14px; font-size: 14px; }
.database-size { display: flex; justify-content: space-between; gap: 12px; }
.database-size strong { font-weight: 500; white-space: nowrap; }
.database p { margin: 4px 0 0; font-size: 12px; line-height: 1.6; }
.helper { font-size: 13px; line-height: 1.5; }
.system-tabs { min-width: 0; }
@media (max-width: 1050px) { .system-summary { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 600px) { .system-summary { grid-template-columns: minmax(0, 1fr); gap: 24px; } }
</style>
