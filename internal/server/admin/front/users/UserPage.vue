<script setup lang="ts">
import { message } from '@shared/uiText';

import { uiText } from '@shared/uiText';
import { computed, defineAsyncComponent, inject, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElDropdown, ElDropdownItem, ElDropdownMenu, ElSkeleton, ElTabs, ElTabPane, ElTableColumn, ElTooltip } from 'element-plus';
import { Ellipsis } from '@lucide/vue';
import { adminContext } from '../context';
import PageHeader from '../PageHeader.vue';
import StatusLabel from '../StatusLabel.vue';
import AppTable from '@shared/AppTable';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import PortalDialog from './PortalDialog.vue';
import UserPoliciesDialog from './UserPoliciesDialog.vue';
import PolicyView from '../administration/PolicyView.vue';
import { currentDayPeriod, formatDateTime } from '@shared/datetime';
import { publicError } from '@shared/error';
import { formatBytes, type TrafficBucket } from '../dashboard/model';
import { protocolLabel, userLabel, type User } from '../models';

interface Overview { cascades?:{id:string;name:string;exit_id:string}[]; user: User; online: boolean; active_connections: number; last_seen_ms: number; totals: { tx_bytes: number; rx_bytes: number; total_bytes: number } }
interface UserConnection { id: string; name: string; node_id: string; node_name: string; protocol: string; access: string; pending: boolean; error_id?: string; sessions: number }
const TrafficChart = defineAsyncComponent(() => import('@shared/TrafficChart.vue'));
const session = inject(adminContext)!;
const route = useRoute(), router = useRouter();
const { t, locale } = useI18n();
const id = computed(() => String(route.params.id));
const hiddenTraffic = ref<string[]>([]);
watch(id, () => { hiddenTraffic.value = [] });
const overview = ref<Overview>(), tab = ref('traffic'), traffic = ref<TrafficBucket[]>([]), connections = ref<UserConnection[]>([]);
const loading = ref(false), tabLoading = ref(false), busy = ref(false), error = ref(''), portal = ref(false);
const confirmation = ref<{ title: string; message: string; confirm: string; action: () => Promise<void> }>();
const deleted = computed(() => overview.value?.user.status === 'deleted');
const bytes = (n: number) => formatBytes(n, locale.value);
const date = (n: string | number) => formatDateTime(n, locale.value);
let controller: AbortController | undefined, tabController: AbortController | undefined, timer: ReturnType<typeof setTimeout> | undefined;
const actions = new AbortController();
const policies=ref<{id:string;name:string}[]>([]), editPolicies=ref(false), viewingPolicy=ref('');
const path = () => `/users/${encodeURIComponent(id.value)}`;
async function loadTab() {
  if (!overview.value) return;
  tabController?.abort(); tabController = new AbortController();
  const { signal } = tabController;
  tabLoading.value = true;
  try {
    if (tab.value === 'traffic') {
      const result = await session.json<{ traffic_over_time: TrafficBucket[] }>(`${path()}/traffic?from_ms=${currentDayPeriod().from}`, { signal });
      if (!signal.aborted) traffic.value = result.traffic_over_time;
    } else {
      const result = await session.json<{ connections: UserConnection[] }>(`${path()}/connections`, { signal });
      if (!signal.aborted) connections.value = result.connections;
    }
  } catch (reason) { if (!signal.aborted) error.value = publicError(reason, t) }
  finally { if (!signal.aborted) tabLoading.value = false }
}
async function load() {
  controller?.abort(); tabController?.abort(); controller = new AbortController();
  const { signal } = controller;
  loading.value = true; error.value = '';
  try {
    const [result, assigned] = await Promise.all([session.json<Overview>(`${path()}/overview?from_ms=${currentDayPeriod().from}`, { signal }),session.json<{items:typeof policies.value}>(`${path()}/policies`,{signal})]);
    if (signal.aborted) return;
    overview.value = result;
    policies.value = assigned.items;
    await loadTab();
  } catch (reason) { if (!signal.aborted) error.value = publicError(reason, t) }
  finally { if (!signal.aborted) loading.value = false }
}
function command(value: string) {
	if(value.startsWith('cascade:')){void router.push(`/cascades/${value.slice(8)}`);return}
  if (value === 'connections') { void router.push(`/user/${encodeURIComponent(id.value)}/connections`); return }
  if (deleted.value || busy.value) return;
  if(value==='policies'&&session.can('users:write')){editPolicies.value=true;return}
  if (value === 'portal' && session.can('tokens:write')) { portal.value = true; return }
  if (!session.can('users:write') || !['hold', 'resume', 'delete'].includes(value)) return;
  confirmation.value = {
    title: value === 'delete' ? t("Delete user?") : `${t(value === 'hold' ? 'Block' : 'Unblock')}?`,
    confirm: t(value === 'delete' ? 'Delete' : value === 'hold' ? 'Block' : 'Unblock'),
    message: value === 'delete' ? t("The user and all its connections will be deleted.") : t("The access change will be applied to all user connections."),
    action: async () => {
      busy.value = true;
      try {
        const result = await session.json<{ results?: { status: string; error_id?: string }[] }>(`${path()}/${value}`, { method: 'POST', signal: actions.signal });
        await load();
        const failures = result.results?.filter(item => item.status === 'error') || [];
        if (failures.length) throw new Error(t("Could not create connection.") + ' ' + failures.map(item => item.error_id).filter(Boolean).join(', '));
        session.notify(t("Changes saved. They may take a little time to apply."));
      } finally { busy.value = false }
    },
  };
}
watch(id, () => { overview.value = undefined; policies.value=[];editPolicies.value=false;viewingPolicy.value='';traffic.value = []; connections.value = []; tab.value = 'traffic'; portal.value = false; confirmation.value = undefined; void load() }, { immediate: true });
watch(tab, () => { void loadTab() });
watch(session.revision, () => { clearTimeout(timer); timer = setTimeout(load, 400) });
onUnmounted(() => { controller?.abort(); tabController?.abort(); actions.abort(); clearTimeout(timer) });
</script>

<template>
  <PageHeader :title="overview ? userLabel(overview.user) : t('User')" :back="deleted ? '/users/deleted' : '/users'" :subtitle="overview?.user.system ? uiText('System user') : overview?.user.username" refresh :loading="loading" @refresh="load">
    <template #actions><ElDropdown v-if="overview" trigger="click" @command="command"><ElButton text :icon="Ellipsis" :title="t('Management')" :aria-label="t('Management')" :disabled="busy" /><template #dropdown><ElDropdownMenu>
      <ElDropdownItem v-if="!overview.user.system && !deleted && session.can('tokens:write')" command="portal">{{ t("User page") }}</ElDropdownItem>
      <ElDropdownItem v-for="source in overview.cascades||[]" :key="source.id" :command="`cascade:${source.id}`">{{ uiText("Cascade routing") }}: {{ source.name }}</ElDropdownItem><ElDropdownItem v-if="!overview.user.system" command="connections">{{ t("Manage connections") }}</ElDropdownItem>
      <ElDropdownItem v-if="!overview.user.system && !deleted && session.can('users:write')" command="policies">{{ uiText("Edit access policies") }}</ElDropdownItem>
      <ElDropdownItem v-if="!overview.user.system && !deleted && session.can('users:write')" divided :command="overview.user.status === 'held' ? 'resume' : 'hold'">{{ t(overview.user.status === 'held' ? 'Unblock' : 'Block') }}</ElDropdownItem>
      <ElDropdownItem v-if="!overview.user.system && !deleted && session.can('users:write')" divided command="delete"><span class="tone-danger">{{ t("Delete") }}</span></ElDropdownItem>
    </ElDropdownMenu></template></ElDropdown></template>
  </PageHeader>
  <ElAlert v-if="error" :title="uiText(error)" type="error" :closable="false" show-icon class="form-error"><ElButton @click="load">{{ t("Retry") }}</ElButton></ElAlert>
  <ElSkeleton v-if="!overview && loading" :rows="6" animated />
  <template v-if="overview">
    <div class="user-overview">
      <section><h2>{{ t("User state") }}</h2><dl>
        <div><dt>{{ t("Status") }}</dt><dd :class="overview.online ? 'tone-good' : ''">{{ t(overview.online ? message('Online', 'user') : 'Offline') }}<template v-if="!overview.online"> ({{ overview.last_seen_ms ? t("Last seen {date}", { date: date(overview.last_seen_ms) }) : t("No activity recorded") }})</template></dd></div>
        <div><dt>{{ t(message("Created", "record")) }}</dt><dd>{{ date(overview.user.created_at) }}</dd></div>
        <div><dt>{{ t("Access") }}</dt><dd :class="overview.user.status === 'active' ? 'tone-good' : 'tone-danger'">{{ t(deleted ? message('Deleted', 'record') : overview.user.status === 'held' ? message('Blocked', 'access') : 'Allowed') }}</dd></div>
        <div><dt>{{ t("Active connections") }}</dt><dd>{{ overview.active_connections }}</dd></div>
        <div><dt>{{ uiText("Access policies") }}</dt><dd class="user-policies"><ElButton v-for="policy in policies" :key="policy.id" link @click="viewingPolicy=policy.id">{{policy.name}}</ElButton><span v-if="!policies.length">{{ uiText(message("Not assigned", "policies")) }}</span></dd></div>
      </dl></section>
      <section><h2>{{ t("Traffic today") }}</h2><ElTooltip :content="t('TX: sent by the server to clients. RX: received by the server from clients. Total: TX plus RX.')"><div class="user-traffic-total" tabindex="0">{{ bytes(overview.totals.total_bytes) }}</div></ElTooltip>
        <div class="user-traffic-directions"><ElTooltip :content="t('Sent by server')"><span tabindex="0">TX {{ bytes(overview.totals.tx_bytes) }}</span></ElTooltip><ElTooltip :content="t('Received by server')"><span tabindex="0">RX {{ bytes(overview.totals.rx_bytes) }}</span></ElTooltip></div>
      </section>
    </div>
    <ElTabs v-model="tab" :class="{ 'tab-loading': tabLoading }">
      <ElTabPane name="traffic" :label="t('Traffic')"><TrafficChart v-model:hidden="hiddenTraffic" v-if="tab === 'traffic'" :buckets="traffic" bucket="hour" /></ElTabPane>
      <ElTabPane name="connections" :label="t('Connections')" lazy>
        <AppTable :data="connections" row-key="id">
          <ElTableColumn prop="name" :label="t('Connection')" min-width="160" />
          <ElTableColumn :label="t('Server')" min-width="140"><template #default="{ row }"><RouterLink :to="`/nodes/${row.node_id}`">{{ row.node_name }}</RouterLink></template></ElTableColumn>
          <ElTableColumn :label="t('Protocol')" min-width="110"><template #default="{ row }">{{ protocolLabel(row.protocol) }}</template></ElTableColumn>
          <ElTableColumn :label="t('Access')" min-width="140"><template #default="{ row }"><StatusLabel access :status="row.access" :pending="row.pending" :error-i-d="row.error_id" /></template></ElTableColumn>
          <ElTableColumn :label="t('Status')" min-width="100"><template #default="{ row }"><span :class="row.sessions ? 'tone-good' : ''">{{ t(row.sessions ? message('Online', 'user') : 'Offline') }}</span></template></ElTableColumn>
          <ElTableColumn prop="sessions" :label="t('Sessions')" min-width="120" />
        </AppTable>
      </ElTabPane>
    </ElTabs>
    <ElSkeleton v-if="tabLoading" :rows="4" animated />
  </template>
  <PortalDialog v-if="portal" :user-i-d="id" @close="portal = false" />
  <UserPoliciesDialog v-if="editPolicies" :user-i-d="id" :selected="policies.map(p=>p.id)" @close="editPolicies=false" @saved="load" />
  <PolicyView v-if="viewingPolicy" :id="viewingPolicy" @close="viewingPolicy=''" />
  <ConfirmDialog v-if="confirmation" :title="confirmation.title" :message="confirmation.message" :confirm="confirmation.confirm" :action="confirmation.action" @close="confirmation = undefined" />
</template>

<style scoped>
.user-overview { display: grid; grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr); gap: 48px; margin-bottom: 32px; }
.user-overview h2 { font-size: 15px; margin: 0; }
.user-overview dl { margin-top: 14px; }
.user-overview dl > div { display: flex; flex-wrap: wrap; gap: 3px 12px; padding-block: 9px; }
.user-overview dt { color: var(--el-text-color-secondary); min-width: calc((100% - 12px) / 2); }
.user-overview dd { margin: 0; overflow-wrap: anywhere; }
.user-policies{display:flex;flex-wrap:wrap;gap:6px 12px;min-width:0}.user-policies :deep(.el-button){margin:0;white-space:normal;text-align:left;height:auto}
.user-traffic-total { font-size: 30px; margin: 18px 0 16px; overflow-wrap: anywhere; }
.user-traffic-directions { display: flex; flex-wrap: wrap; gap: 12px 24px; }
.tab-loading :deep(.el-tabs__content) { display: none; }
@media (max-width: 760px) {
  .user-overview { grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); gap: 16px; }
  .user-overview h2 { font-size: 14px; }
  .user-overview dt { font-size: 12px; }
  .user-traffic-total { font-size: 26px; }
}
</style>
