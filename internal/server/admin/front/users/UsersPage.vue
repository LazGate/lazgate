<script setup lang="ts">
import { message } from '@shared/uiText';

import { uiText } from '@shared/uiText';
import { currentDayPeriod, formatDateTime } from '@shared/datetime';
import { formatBytes } from '../dashboard/model';
import { ElAlert, ElButton, ElInput, ElPagination, ElSkeleton, ElTableColumn, ElTabs, ElTabPane } from 'element-plus';
import { Search } from '@element-plus/icons-vue';
import AppTable from '@shared/AppTable';
import { computed, inject, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { Plus, Trash2, Lock, LockOpen } from '@lucide/vue';
import PageHeader from '../PageHeader.vue';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import { publicError } from '@shared/error';
import { APIError } from '@shared/api';
import { adminContext } from '../context';
import { userLabel, pendingConnection, visibleConnections, protocolLabel, type User, type ConnectionRow, type Enrollment, type Node, type Summary } from '../models';
import StatusLabel from '../StatusLabel.vue';
import UserDialog from './UserDialog.vue';
import PortalDialog from './PortalDialog.vue';

const session = inject(adminContext)!;
const route = useRoute(), router = useRouter();
const { t, locale } = useI18n();
const id = computed(() => typeof route.params.id === 'string' ? route.params.id : '');
const deletedList = computed(() => route.path === '/users/deleted');
const deletedConnections = computed(() => route.path.endsWith('/deleted-connections'));
interface UserListItem { system?:boolean; id: string; name: string; access: string; created_at: string; connection_names: string[]; connection_count: number; traffic_today_bytes: number; traffic_all_time_bytes: number }
const users = ref<UserListItem[]>([]), summary = ref<Summary>(), nodes = ref<Node[]>([]);
const rows = ref<ConnectionRow[]>([]), loading = ref(false), busy = ref(false), error = ref('');
const loaded = ref(false);
const search = ref('');
const page = ref(1), total = ref(0), pageSize = 50;
const createUser = ref(false), connectionUser = ref<Summary>(), portal = ref<{ userID: string; enrollment?: Enrollment }>();
const confirmation = ref<{ title: string; message: string; action: () => Promise<void> }>();
let controller: AbortController | undefined, reloadTimer: ReturnType<typeof setTimeout> | undefined;
const canUsers = computed(() => session.can('users:write'));
const canConnections = computed(() => session.can('connection:write'));
const canProvision = computed(() => session.can('provision:write'));
const deletedUser = computed(() => summary.value?.user.status === 'deleted');
const date = (value?: string | number | null) => formatDateTime(value, locale.value);
const bytes = (value: number) => formatBytes(value, locale.value);
const nodePath = (node: Node) => `/nodes/${encodeURIComponent(node.id)}`;
const title = computed(() => id.value ? t("Manage connections") : t("Users"));
const back = computed(() => id.value ? `/user/${id.value}` : '/');
const listTab = computed({
  get: () => deletedList.value || deletedConnections.value ? 'deleted' : 'current',
  set: value => { void router.push(id.value ? `/user/${encodeURIComponent(id.value)}/${value === 'deleted' ? 'deleted-connections' : 'connections'}` : value === 'deleted' ? '/users/deleted' : '/users') },
});

async function load() {
  controller?.abort(); controller = new AbortController();
  const { signal } = controller; loading.value = true; error.value = '';
  try {
    const path = id.value ? `/users/${encodeURIComponent(id.value)}/${deletedConnections.value ? 'deleted-connections' : 'summary'}` : `/users?include=list&from_ms=${currentDayPeriod().from}&limit=${pageSize}&offset=${(page.value - 1) * pageSize}&search=${encodeURIComponent(search.value)}${deletedList.value ? '&status=deleted' : ''}`;
    const payload = await session.json<unknown>(path, { signal });
    if (signal.aborted) return;
    if (id.value) {
      if (deletedConnections.value) {
        const result = payload as { user: User; items: ConnectionRow[] };
        summary.value = { user: result.user, connections: result.items }; rows.value = result.items;
      } else {
        const result = payload as Summary;
        summary.value = result; rows.value = visibleConnections(result.connections || []);
      }
    } else {
      const result = payload as { items: UserListItem[]; total: number };
      users.value = result.items || [];
      total.value = result.total ?? users.value.length;
    }
    loaded.value = true;
  } catch (reason) { if (!signal.aborted) error.value = publicError(reason, t) }
  finally { if (!signal.aborted) loading.value = false }
}

watch(id, () => { search.value = '' });
watch(() => route.fullPath, () => { page.value = 1; loaded.value = false; summary.value = undefined; rows.value = []; users.value = []; createUser.value = false; connectionUser.value = undefined; portal.value = undefined; confirmation.value = undefined; void load() }, { immediate: true });
watch(search, () => { if (!id.value) { page.value = 1; controller?.abort(); clearTimeout(reloadTimer); reloadTimer = setTimeout(load, 250) } });
watch(session.revision, () => { clearTimeout(reloadTimer); reloadTimer = setTimeout(load, 400) });
onUnmounted(() => { controller?.abort(); clearTimeout(reloadTimer) });

async function act(path: string) {
  if (busy.value) return;
  busy.value = true; error.value = '';
  try {
    const result = await session.json<{ results?: { status: string; error_id?: string }[] }>(path, { method: 'POST' });
    await load();
    const failures = result.results?.filter(item => item.status === 'error') || [];
    if (failures.length) throw new APIError(207, failures.map(item => item.error_id).filter(Boolean).join(', '));
    session.notify(t("Changes saved. They may take a little time to apply."));
  }
  finally { busy.value = false }
}
async function change(path: string) { try { await act(path) } catch (reason) { error.value = publicError(reason, t) } }
function remove(kind: 'user' | 'connection', entityID: string) {
  confirmation.value = { title: t(kind === 'user' ? 'Delete user?' : 'Delete connection?'), message: t(kind === 'user' ? 'The user and all its connections will be deleted.' : 'The connection will be deleted on the server.'), action: () => act(`/${kind === 'user' ? 'users' : 'connections'}/${encodeURIComponent(entityID)}/delete`) };
}
async function created(result?: Enrollment) {
  void load();
  if (result) { createUser.value = false; portal.value = { userID: result.user.id, enrollment: result } }
}
async function openCreate(connection = false) {
  if (busy.value) return;
  busy.value = true; error.value = '';
  try {
    const result = await session.json<{ items: Node[] }>('/nodes');
    nodes.value = result.items || [];
    if (connection) connectionUser.value = summary.value;
    else createUser.value = true;
  } catch (reason) { error.value = publicError(reason, t) }
  finally { busy.value = false }
}
</script>

<template>
  <PageHeader :title="title" :back="back" refresh :loading="loading" :subtitle="summary ? userLabel(summary.user) : undefined" @refresh="load" />
  <ElTabs v-model="listTab">
    <ElTabPane name="current" :label="t('Current')" :disabled="busy" />
    <ElTabPane name="deleted" :label="t(message('Deleted', 'filter'))" :disabled="busy" />
  </ElTabs>
  <div v-if="id && summary && !deletedConnections && !deletedUser" class="action-bar">
    <ElButton v-if="canProvision" :disabled="busy" :icon="Plus" @click="openCreate(true)">{{ t("Add connection") }}</ElButton>
  </div>
  <div v-if="!id && !deletedList" class="action-bar">
    <ElButton v-if="canUsers && canProvision" :disabled="busy" @click="openCreate()"><Plus :size="16" aria-hidden="true" />{{ t("Add user") }}</ElButton>
  </div>
  <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon class="form-error"><ElButton @click="load">{{ t("Retry") }}</ElButton></ElAlert>
  <ElSkeleton v-if="loading && !loaded" :rows="5" animated />
  <p v-if="busy" role="status" class="request-status">{{ t("Request in progress") }}</p>

  <div v-if="!id" class="table-toolbar"><ElInput v-model="search" :prefix-icon="Search" :placeholder="t('Search users')" :aria-label="t('Search users')" clearable class="table-search" /><span class="helper">{{ t("Records: {count}", { count: total }) }}</span></div>
  <AppTable v-if="!id && loaded" :data="users" row-key="id">
    <ElTableColumn :label="t(message('Name', 'user'))" min-width="160"><template #default="{ row: item }"><RouterLink :to="`/user/${encodeURIComponent(item.id)}`">{{ item.name }}</RouterLink><span v-if="item.system" class="subline">{{ uiText("System user") }}</span></template></ElTableColumn>
    <ElTableColumn :label="t('Connections')" min-width="180"><template #default="{ row: item }">{{ item.connection_names.join(', ') || t("No connections.") }}<span v-if="item.connection_count > 3"> … ({{ item.connection_count }})</span></template></ElTableColumn>
    <ElTableColumn :label="t('Access')" min-width="110"><template #default="{ row: item }"><StatusLabel access :status="item.access" /></template></ElTableColumn>
    <ElTableColumn :label="t('Traffic today')" min-width="155"><template #default="{ row: item }">{{ bytes(item.traffic_today_bytes) }}</template></ElTableColumn>
    <ElTableColumn :label="t('All time')" min-width="155"><template #default="{ row: item }">{{ bytes(item.traffic_all_time_bytes) }}</template></ElTableColumn>
    <ElTableColumn :label="t(message('Created', 'user'))" min-width="165"><template #default="{ row: item }">{{ date(item.created_at) }}</template></ElTableColumn>
  </AppTable>
  <ElPagination v-if="!id && total > pageSize" v-model:current-page="page" :page-size="pageSize" :total="total" :pager-count="5" layout="prev, pager, next" :disabled="loading" @current-change="load" />
  <AppTable v-if="id && summary" :data="rows" :row-key="(row: ConnectionRow) => row.connection.id">
    <ElTableColumn :label="t('Connection')" min-width="190"><template #default="{ row }">{{ row.connection.name }}<span class="subline mono">{{ row.connection.id }}</span></template></ElTableColumn>
    <ElTableColumn :label="t('Server')" min-width="140"><template #default="{ row }"><RouterLink :to="nodePath(row.node)">{{ row.node.name || row.connection.node_id }}</RouterLink></template></ElTableColumn>
    <ElTableColumn :label="t('Protocol')" min-width="110"><template #default="{ row }">{{ protocolLabel(row.connection.protocol) }}</template></ElTableColumn>
    <ElTableColumn :label="t('Access')" min-width="130"><template #default="{ row }"><StatusLabel access :status="row.connection.desired_status" :pending="pendingConnection(row.connection)" :error-i-d="row.connection.last_error_id" /></template></ElTableColumn>
    <ElTableColumn :label="t(message('Created', 'record'))" min-width="165"><template #default="{ row }">{{ date(row.connection.created_at) }}</template></ElTableColumn>
    <ElTableColumn v-if="deletedConnections || deletedUser" :label="t(message('Deleted', 'record'))" min-width="165"><template #default="{ row }">{{ row.connection.desired_status === 'deleted' ? date(row.connection.updated_at) : '—' }}</template></ElTableColumn>
    <ElTableColumn v-if="!deletedConnections" :label="t('Actions')" min-width="110"><template #default="{ row }"><div v-if="canConnections && row.connection.desired_status !== 'deleted'" class="inline-actions">
        <ElButton v-if="!deletedUser" :disabled="busy" :title="t(row.connection.desired_status === 'held' ? 'Unblock' : 'Block')" :aria-label="t(row.connection.desired_status === 'held' ? 'Unblock' : 'Block')" @click="change(`/connections/${row.connection.id}/${row.connection.desired_status === 'held' ? 'resume' : 'hold'}`)"><component :is="row.connection.desired_status === 'held' ? LockOpen : Lock" :size="16" aria-hidden="true" /></ElButton>
        <ElButton class="danger" :disabled="busy" :title="t('Delete connection')" :aria-label="t('Delete connection')" @click="remove('connection', row.connection.id)"><Trash2 :size="16" aria-hidden="true" /></ElButton>
      </div></template></ElTableColumn>
  </AppTable>
  <UserDialog v-if="createUser || connectionUser" :key="connectionUser?.user.id || 'new'" :nodes="nodes" :summary="connectionUser" @close="createUser = false; connectionUser = undefined" @created="created" />
  <PortalDialog v-if="portal" :key="portal.userID" :user-i-d="portal.userID" :enrollment="portal.enrollment" :nodes="nodes" @close="portal = undefined" />
  <ConfirmDialog v-if="confirmation" :title="confirmation.title" :message="confirmation.message" :confirm="t('Delete')" :action="confirmation.action" @close="confirmation = undefined" />
</template>

