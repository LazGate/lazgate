<script setup lang="ts">
import { message } from '@shared/uiText';

import { messages } from '@shared/messages';

import { uiText } from '@shared/uiText';
import { formatRegion } from '@shared/region';
import DowntimeTimeline from '../nodes/DowntimeTimeline.vue';
import { formatDateTime } from '@shared/datetime';
import PageHeader from '../PageHeader.vue';
import { computed, defineAsyncComponent, inject, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElEmpty, ElOption, ElProgress, ElSelect, ElSkeleton, ElTableColumn, ElTabs, ElTabPane, ElTooltip } from 'element-plus';
import AppTable from '@shared/AppTable';
import { Warning } from '@element-plus/icons-vue';
import { adminContext } from '../context';
import { protocolLabel } from '../models';
import { publicError } from '@shared/error';
import { availabilityTone, formatAvailability, formatBytes, serverTone, type DashboardData } from './model';
const TrafficChart = defineAsyncComponent(() => import('@shared/TrafficChart.vue'));

const session = inject(adminContext)!;
const route = useRoute(), router = useRouter();
const { t, locale } = useI18n();
const data = ref<DashboardData>(), error = ref(''), loading = ref(false);
const hiddenStates = ref<string[]>([]);
const hiddenTraffic = ref<string[]>([]), hiddenServers = ref<string[]>([]);
const trafficTab = ref('traffic'), serversTab = ref('servers'), usersTab = ref('top');
const refreshInterval = ref(30000);
const refreshIntervals = [15000, 30000, 60000, 300000, 0];
const range = computed({ get: () => ['1h', '24h', '7d', '30d'].includes(String(route.query.range)) ? String(route.query.range) : '24h', set: value => { void router.replace({ query: { ...route.query, range: value } }) } });
let controller: AbortController | undefined, timer: ReturnType<typeof setTimeout> | undefined, debounce: ReturnType<typeof setTimeout> | undefined;
function scheduleRefresh() {
  clearTimeout(timer);
  if (refreshInterval.value > 0 && !loading.value) timer = setTimeout(load, refreshInterval.value);
}
const nodeRows = computed(() => [...(data.value?.nodes || [])].sort((a, b) => Number(a.status === 'online') - Number(b.status === 'online')));
const health = computed(() => serverTone(data.value?.summary.online_nodes || 0, data.value?.summary.total_nodes || 0));
const availability = computed(() => data.value ? availabilityTone(data.value.summary.availability_percent, data.value.summary.total_nodes, data.value.summary.offline_duration_ms) : 'neutral');
const bytes = (value: number) => formatBytes(value, locale.value);
const date = (value?: string | number | null) => formatDateTime(value, locale.value);
const nodeURL = (id: string) => `/nodes/${encodeURIComponent(id)}`;
const percent = (value: number, max: number) => max > 0 ? Math.min(100, value / max * 100) : 0;

type Group = 'traffic' | 'servers' | 'users';
const groupLoading = ref<Record<Group, boolean>>({ traffic: false, servers: false, users: false });
const loadedSections = ref(new Set<string>());
const requests: Partial<Record<Group, AbortController>> = {};
let period = { from: 0, to: 0 };
const endpoint = (group: Group) => group === 'traffic' ? (trafficTab.value === 'traffic' ? 'traffic' : 'traffic-servers') : group === 'servers' ? serversTab.value : usersTab.value;
const initialGroupLoading = (group: Group) => groupLoading.value[group] && !loadedSections.value.has(endpoint(group));
async function loadGroup(group: Group) {
  if (!data.value) return;
  requests[group]?.abort();
  const request = requests[group] = new AbortController();
  const section = endpoint(group);
  groupLoading.value[group] = true;
  try {
    const result = await session.json<Partial<DashboardData>>(`/dashboard/${section}?${new URLSearchParams({ from_ms: String(period.from), to_ms: String(period.to), limit: '10' })}`, { signal: request.signal });
    if (!request.signal.aborted) {
      data.value = { ...data.value!, ...result };
      loadedSections.value.add(section);
    }
  } catch (reason) { if (!request.signal.aborted) error.value = publicError(reason, t) }
  finally { if (!request.signal.aborted) groupLoading.value[group] = false }
}
async function load() {
  clearTimeout(timer); controller?.abort(); controller = new AbortController();
  const { signal } = controller; error.value = ''; loading.value = true;
  const to = Date.now(), from = to - ({ '1h': 3600000, '24h': 86400000, '7d': 604800000, '30d': 2592000000 }[range.value] || 86400000);
  period = { from, to };
  Object.values(requests).forEach(request => request.abort());
  groupLoading.value = { traffic: true, servers: true, users: true };
  try {
    const summary = await session.json<DashboardData>(`/dashboard/summary?${new URLSearchParams({ from_ms: String(from), to_ms: String(to) })}`, { signal });
    if (signal.aborted) return;
    // Refresh only the summary; keep mounted section content until its response arrives.
    data.value = data.value ? { ...data.value, summary: summary.summary, range: summary.range } : summary;
    await Promise.all([loadGroup('traffic'), loadGroup('servers'), loadGroup('users')]);
  } catch (reason) { if (!signal.aborted) { error.value = publicError(reason, t); groupLoading.value = { traffic: false, servers: false, users: false } } }
  finally { if (!signal.aborted) { loading.value = false; scheduleRefresh() } }
}
watch(refreshInterval, scheduleRefresh);
watch(range, () => { void load() }, { immediate: true });
watch(trafficTab, () => { void loadGroup('traffic') });
watch(serversTab, () => { void loadGroup('servers') });
watch(usersTab, () => { void loadGroup('users') });
watch(session.revision, () => { clearTimeout(debounce); debounce = setTimeout(load, 400) });
onUnmounted(() => { clearTimeout(timer); clearTimeout(debounce); controller?.abort(); Object.values(requests).forEach(request => request.abort()) });
</script>

<template>
  <PageHeader :title="t('Overview')" refresh :loading="loading" @refresh="load">
    <template #actions><div class="dashboard-controls"><ElSelect v-model="refreshInterval" :aria-label="t('Auto-refresh')" :title="t('Auto-refresh')" placement="bottom-end" class="refresh-select"><ElOption v-for="value in refreshIntervals" :key="value" :label="t(messages[`autoRefresh_${value}`] ?? (`autoRefresh_${value}`))" :value="value" /></ElSelect><ElSelect v-model="range" :aria-label="t('Period')" :disabled="loading" placement="bottom-end" class="range-select"><ElOption v-for="value in ['1h', '24h', '7d', '30d']" :key="value" :label="t(messages[`range_${value}`] ?? (`range_${value}`))" :value="value" /></ElSelect></div></template>
  </PageHeader>
  <ElAlert v-if="error" type="error" :title="error" :closable="false" show-icon class="form-error"><ElButton @click="load">{{ t("Retry") }}</ElButton></ElAlert>
  <ElSkeleton v-if="!data && loading" :rows="10" animated />
  <template v-if="data">
    <section class="metric-strip" :aria-label="t('Summary')">
      <div class="metric" :class="`tone-${health}`"><span>{{ t("Servers online") }}</span><strong>{{ data.summary.online_nodes }} / {{ data.summary.total_nodes }}</strong><span v-if="health === 'warning' || health === 'danger'" class="metric-detail"><Warning class="inline-icon" />{{ health === 'danger' ? t("All servers are unavailable") : t("Servers unavailable: {count}", { count: data.summary.total_nodes - data.summary.online_nodes }) }}</span><span v-else-if="!data.summary.total_nodes" class="metric-detail">{{ t("No servers added") }}</span></div>
      <div class="metric"><span>{{ t("Connections online") }}</span><strong>{{ data.summary.online_users }}</strong></div>
      <div class="metric"><span>{{ t("Total traffic") }}</span><strong>{{ bytes(data.summary.total_traffic_bytes) }}</strong></div>
      <div class="metric" :class="`tone-${availability}`"><span>{{ t("Availability") }}</span><strong>{{ data.summary.total_nodes ? formatAvailability(data.summary.availability_percent, data.summary.offline_duration_ms, locale) : '—' }}</strong><span v-if="availability === 'warning' || availability === 'danger'" class="metric-detail">{{ t("Downtime recorded") }}</span></div>
    </section>
    <section class="dashboard-section dashboard-traffic-tabs">
      <span class="bucket-label subline">{{ t(messages[`bucket_${data.range.bucket}`] ?? (`bucket_${data.range.bucket}`)) }}</span>
      <ElTabs v-model="trafficTab" :aria-busy="groupLoading.traffic" :class="{ 'group-loading': initialGroupLoading('traffic') }">
        <ElTabPane name="traffic" :label="t('Traffic')"><TrafficChart v-model:hidden="hiddenTraffic" v-if="trafficTab === 'traffic'" :buckets="data.traffic_over_time || []" :bucket="data.range.bucket" :servers="[{node_id:'users',name:uiText('User traffic'),buckets:data.traffic_over_time||[]},{node_id:'transit',name:uiText('Transit traffic'),buckets:data.transit_over_time||[]}]" /></ElTabPane>
        <ElTabPane name="servers" :label="t('Traffic by server')"><TrafficChart v-model:hidden="hiddenServers" v-if="trafficTab === 'servers'" :buckets="data.node_traffic_series?.[0]?.buckets || []" :bucket="data.range.bucket" :servers="data.node_traffic_series || []" /></ElTabPane>
      </ElTabs>
      <ElSkeleton v-if="initialGroupLoading('traffic')" :rows="4" animated />
    </section>
    <section class="dashboard-section"><ElTabs v-model="serversTab" :aria-busy="groupLoading.servers" :class="{ 'group-loading': initialGroupLoading('servers') }"><ElTabPane name="servers" :label="t('Servers')">
      <AppTable :data="nodeRows" row-key="node_id" :empty-text="t('No servers added')" class="dashboard-table">
        <ElTableColumn :label="t('Server')" min-width="135"><template #default="{ row }"><RouterLink :to="nodeURL(row.node_id)">{{ row.name }}</RouterLink></template></ElTableColumn>
        <ElTableColumn :label="t('Protocol')" min-width="110"><template #default="{ row }">{{ protocolLabel(row.type === 'native_hysteria' ? 'hysteria2' : 'amneziawg') }}</template></ElTableColumn>
        <ElTableColumn :label="t('Region')" min-width="80"><template #default="{ row }">{{ formatRegion(row.region, locale) }}</template></ElTableColumn>
        <ElTableColumn :label="t('VPN status')" min-width="125"><template #default="{ row }"><span class="node-state" :class="row.status === 'online' ? 'healthy-text' : 'warning-text'">{{ t(row.status === 'online' ? message('Active', 'vpn') : row.status === 'degraded' ? 'Needs attention' : 'No contact') }}</span></template></ElTableColumn>
        <ElTableColumn :label="t('Availability')" min-width="105"><template #default="{ row }"><span :class="`tone-${availabilityTone(row.availability_percent, 1, row.offline_duration_ms)}`">{{ formatAvailability(row.availability_percent, row.offline_duration_ms, locale) }}</span></template></ElTableColumn>
        <ElTableColumn :label="t('Traffic')" min-width="85" align="right"><template #default="{ row }">{{ bytes(row.traffic_bytes) }}</template></ElTableColumn>
      </AppTable>
    </ElTabPane><ElTabPane name="downtime" :label="t('Downtime history')" lazy>
      <DowntimeTimeline v-model:hidden="hiddenStates" v-if="data.downtime?.length" :window="data.downtime[0]!.window" :rows="data.downtime" :loading="loading" :navigation="false"><template #heading /></DowntimeTimeline>
      <ElEmpty v-else :description="t('No data')" :image-size="48" />
    </ElTabPane></ElTabs><ElSkeleton v-if="initialGroupLoading('servers')" :rows="4" animated /></section>
    <section class="dashboard-section"><ElTabs v-model="usersTab" :aria-busy="groupLoading.users" :class="{ 'group-loading': initialGroupLoading('users') }">
      <ElTabPane name="top" :label="t('Top users by traffic')">
        <ElEmpty v-if="!data.top_users_by_traffic?.length" :description="t('No data')" :image-size="48" />
        <div v-else class="ranking-list"><div v-for="item in data.top_users_by_traffic" :key="item.user_id" class="ranking-row">
          <span class="rank-user"><ElTooltip :content="t(item.online ? 'Has active connections' : 'No active connections')"><span class="user-online-dot" :class="{ online: item.online }" tabindex="0" role="img" :aria-label="t(item.online ? 'Has active connections' : 'No active connections')" /></ElTooltip><RouterLink :to="`/user/${item.user_id}`">{{ item.display_name }}</RouterLink></span>
          <ElProgress :percentage="percent(item.traffic_bytes, data.top_users_by_traffic[0]?.traffic_bytes || 0)" :show-text="false" :stroke-width="6" /><span>{{ bytes(item.traffic_bytes) }}</span>
        </div></div>
      </ElTabPane>
      <ElTabPane name="online" :label="t('Active connections')" lazy>
      <AppTable :data="data.online_users || []">
        <ElTableColumn prop="display_name" :label="t('Connection')" min-width="180" />
        <ElTableColumn :label="t('Servers')" min-width="140"><template #default="{ row }">{{ row.nodes.join(', ') }}</template></ElTableColumn>
        <ElTableColumn :label="t('Last activity')" min-width="190"><template #default="{ row }">{{ date(row.last_seen_ms) }}</template></ElTableColumn>
      </AppTable>
      </ElTabPane>
    </ElTabs><ElSkeleton v-if="initialGroupLoading('users')" :rows="4" animated /></section>
  </template>
</template>

<style scoped>
.dashboard-controls { display: flex; flex-wrap: wrap; gap: 8px; max-width: 100%; }
.refresh-select { width: 175px; }
.range-select { width: 220px; }
@media (max-width: 520px) {
  :deep(.el-page-header__header) { flex-wrap: wrap; row-gap: 12px; }
  :deep(.el-page-header__left) { flex-basis: 100%; }
  :deep(.el-page-header__extra) { width: 100%; }
  :deep(.app-page-actions) { align-items: flex-start; width: 100%; }
  .dashboard-controls { width: 100%; }
  .refresh-select, .range-select { width: 100%; }
}
.group-loading :deep(.el-tabs__content) { display: none; }
.dashboard-section { border-bottom: 0; }
.dashboard-traffic-tabs { position: relative; }
.bucket-label { position: absolute; right: 0; top: 10px; }
.dashboard-traffic-tabs :deep(.el-tabs__header) { padding-right: 95px; }
.ranking-row > .rank-user { display: flex; align-items: center; gap: 8px; text-align: left; white-space: normal; min-width: 0; }
.user-online-dot { width: 7px; height: 7px; flex: 0 0 7px; border-radius: 50%; background: var(--el-color-danger); }
.user-online-dot.online { background: var(--el-color-success); }
</style>
