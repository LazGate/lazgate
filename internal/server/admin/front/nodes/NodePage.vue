<script setup lang="ts">
import { message } from '@shared/uiText';
import { messages } from '@shared/messages';

import { uiText } from '@shared/uiText';
import SSHTrustDialog from './SSHTrustDialog.vue';
import AddressChangeDialog from './AddressChangeDialog.vue';
import { formatRegion } from '@shared/region';
import { ElTooltip } from 'element-plus';
import { currentDayPeriod, formatDateTime } from '@shared/datetime';
import { computed, defineAsyncComponent, inject, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElDialog, ElDropdown, ElDropdownItem, ElDropdownMenu, ElSkeleton, ElTabPane, ElTabs, ElTableColumn } from 'element-plus';
import { Ellipsis } from '@lucide/vue';
import AppTable from '@shared/AppTable';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import IPAddressInput from '@shared/IPAddressInput.vue';
import serverDiagnostics from '@shared/locales/serverDiagnostics.json';
import { publicError } from '@shared/error';
import { APIError } from '@shared/api';
import { formatBytes } from '../dashboard/model';
import { adminContext } from '../context';
import { nodeProtocolLabel } from '../models';
import DowntimeTimeline from './DowntimeTimeline.vue';
import NodeSummary from './NodeSummary.vue';
import PageHeader from '../PageHeader.vue';
import { commandLabels, localDowntimeDay, publicIPs, runtimeActions, type NodeDetails } from './model';

const session = inject(adminContext)!;
const sshTrust = ref<InstanceType<typeof SSHTrustDialog>>();
const route = useRoute(), router = useRouter();
const { t, locale } = useI18n();
const id = computed(() => String(route.params.id));
const hiddenStates = ref<string[]>([]);
const hiddenTraffic = ref<string[]>([]);
watch(id, () => { hiddenTraffic.value = []; hiddenStates.value = [] });
const activeTab = ref('traffic');
const TrafficChart = defineAsyncComponent(() => import('@shared/TrafficChart.vue'));
const details = ref<NodeDetails>(), loading = ref(false), busy = ref(false), error = ref('');
const subtitle = computed(() => {
  const node = details.value?.node;
  if (!node) return undefined;
  return [nodeProtocolLabel(node) || t('Unknown'), formatRegion(node.region, locale.value), node.endpoint_host, publicIPs(node)]
    .filter(Boolean).join(' · ');
});
const downtimeDaysBack = ref(0);
let requestedDowntimeDaysBack = 0;
const diagnostic = ref<{ title: string; pending: boolean; output?: string; error?: string }>();
const restartOperation = ref('');
const addressDialog = ref(false);
const resumeDialog = ref(false), resumeIP = ref('');
function closeAddresses(){ addressDialog.value=false; if(route.query.addresses)void router.replace({query:{...route.query,addresses:undefined}}) }
let diagnosticRequest: AbortController | undefined;
const confirmation = ref<{ title: string; message: string; confirm: string; action: () => Promise<void> }>();
const canWrite = computed(() => session.can('nodes:write') && details.value?.node.status !== 'deleted');
const commands = computed(() => runtimeActions(details.value?.node.type || ''));
const native = computed(() => ['native_hysteria', 'native_amneziawg', 'native_masque', 'native_shoes'].includes(details.value?.node.type || ''));
const cleanupAfterRelease = computed(() => details.value?.operation?.kind === 'release.vps' && details.value?.operation?.state === 'failed');
const commandsBlocked = computed(() => busy.value || !!details.value?.operation);
const maintenance = computed(() => details.value?.node.status === 'maintenance');
const runtimeBlocked = computed(() => commandsBlocked.value || details.value?.node.status !== 'active');
function lifecycleError(cause: unknown) {
  return cause instanceof APIError && Object.hasOwn(serverDiagnostics.maintenance, cause.detail) ? uiText(cause.detail) : publicError(cause, t);
}
async function changeLifecycle(resume: boolean) {
  busy.value = true;
  try {
    const result = await session.json<{operation_id?: string}>(`/nodes/${encodeURIComponent(id.value)}/${resume ? 'resume' : 'maintenance'}`, {method:'POST', ...(resume ? {body:{ssh_ip:resumeIP.value}} : {})});
    if (result.operation_id) await router.push(`/nodes/operations/${encodeURIComponent(result.operation_id)}`);
    else await load();
  } finally { busy.value = false }
}
const bytes = (value: number) => formatBytes(value, locale.value);
const date = (value?: string | number | null) => formatDateTime(value, locale.value);
const label = (type: string) => t(messages[commandLabels[type] || type] ?? (commandLabels[type] || type));
let controller: AbortController | undefined, debounce: ReturnType<typeof setTimeout> | undefined;
const actionController = new AbortController();
async function load(refreshSummary = true) {
  controller?.abort(); controller = new AbortController(); const { signal } = controller;
  loading.value = true; error.value = '';
  const daysBack = requestedDowntimeDaysBack;
  const { from, to } = localDowntimeDay(daysBack);
  const traffic = currentDayPeriod();
  const section = activeTab.value === 'usage' ? 'active-users' : activeTab.value;
  const query = section === 'downtime' ? `?downtime_from_ms=${from}&downtime_to_ms=${to}` : ['traffic', 'active-users'].includes(section) ? `?traffic_from_ms=${traffic.from}` : '';
  const base = `/nodes/${encodeURIComponent(id.value)}`;
  try {
    if (refreshSummary || !details.value) {
      const summary = await session.json<NodeDetails>(`${base}/summary?traffic_from_ms=${traffic.from}`, { signal });
      if (signal.aborted) return;
      details.value = summary;
    }
    const value = await session.json<Partial<NodeDetails>>(`${base}/${section}${query}`, { signal });
    if (!signal.aborted) { details.value = { ...details.value!, ...value }; downtimeDaysBack.value = daysBack }
  }
  catch (reason) { if (!signal.aborted) error.value = publicError(reason, t) }
  finally { if (!signal.aborted) loading.value = false }
}
function moveDowntime(daysBack: number) {
  if (!details.value?.downtime || loading.value) return;
  requestedDowntimeDaysBack = daysBack;
  void load(false);
}
async function restart(type: string) {
  if (busy.value) return;
  busy.value = true; error.value = '';
  try {
    const result = await session.json<{ operation_id: string }>(`/nodes/${encodeURIComponent(id.value)}/commands`, { method: 'POST', body: { type }, signal: actionController.signal });
    restartOperation.value = result.operation_id;
    await load();
  }
  finally { busy.value = false }
}
function closeDiagnostic() {
  diagnosticRequest?.abort();
  diagnostic.value = undefined;
}
async function requestDiagnostic(type: string) {
  closeDiagnostic();
  const { signal } = diagnosticRequest = new AbortController();
  const title = type === commands.value.logs ? "VPN logs" : "Stream snapshot";
  diagnostic.value = { title, pending: true };
  const endpoint = `/nodes/${encodeURIComponent(id.value)}/commands`;
  try {
    const result = await session.json<{ result: string }>(endpoint, { method: 'POST', body: { type }, signal });
    if (!signal.aborted) diagnostic.value = { title, pending: false, output: result.result };
  } catch (cause) {
    if (signal.aborted) return;
    const status = cause instanceof APIError ? cause.status : undefined;
    const error = status === 503 ? "Agent is offline" : status === 504 ? "Agent did not respond in time" : status === 502 ? "Agent could not retrieve data" : publicError(cause, t);
    diagnostic.value = { title, pending: false, error };
  }
}
function run(type: string) {
  if (type === commands.value.restart) {
    confirmation.value = { title: `${label(type)}?`, message: t("Current VPN sessions may be interrupted."), confirm: label(type), action: () => restart(type) };
  } else void requestDiagnostic(type);
}
function selectAction(action: string) {
  if (action === 'shoes.release') {
    confirmation.value={title:t('Update Shoes'),message:t('Install the configured fork release and check its health. Current sessions may be interrupted.'),confirm:t('Update Shoes'),action:async()=>{
      try{await restart(action);if(restartOperation.value)await router.push('/nodes/operations/'+encodeURIComponent(restartOperation.value))}
      catch(cause){error.value=publicError(cause,t)}
    }};
    return
  }
  if (action === 'updates') { void router.push({path:'/administration/updates', query:{node_id:id.value}}); return }
  if (action === 'resume' && canWrite.value && !commandsBlocked.value) {
    busy.value = true;
    void session.json<{ssh_ip:string}>(`/nodes/${encodeURIComponent(id.value)}/resume`).then(value=>{resumeIP.value=value.ssh_ip;resumeDialog.value=true}).catch(cause=>{error.value=publicError(cause,t)}).finally(()=>{busy.value=false});
    return;
  }
  if (action === 'ssh-key' && canWrite.value && !busy.value) {
    busy.value = true; error.value = '';
    void sshTrust.value!.ensure({ node_id: id.value }, true).catch(cause => { error.value = publicError(cause, t) }).finally(() => { busy.value = false });
    return;
  }
  if (action === 'journal') {
    void router.push({ path: '/nodes/operations', query: { node: id.value } });
    return;
  }
  if (!canWrite.value || (commandsBlocked.value && !(action === 'cleanup-vps' && cleanupAfterRelease.value && !busy.value))) return;
  if (action === 'maintenance' || action === 'resume') {
    const resume = action === 'resume';
    confirmation.value = {title:uiText(resume ? "Return to service" : "Enter maintenance mode"), confirm:uiText(resume ? "Return to service" : "Enter maintenance mode"), message:uiText(resume ? "All saved settings will be applied. The VPN may start temporarily. If a step fails, the server will remain in maintenance." : "The server will stop its VPN after receiving the status. Until it reconnects, the VPN may continue running. Settings can be saved without applying them to the server."), action:()=>changeLifecycle(resume)};
    return;
  }
  if (action === 'cleanup-vps' || action === 'adopt-uninstall') {
    const adopt = action === 'adopt-uninstall';
    confirmation.value = { title: uiText(adopt ? "Prepare legacy cleanup?" : "Remove VPN and unregister this server?"),
      message: uiText(adopt ? "Verify installer ownership and save removal procedures. No services will be removed." : "VPN services will be removed and all connections on this server revoked. The server will leave its cascade. Shared tunnels and operation history will be kept.") + (!adopt && details.value?.node.type==='native_shoes'?' '+uiText('ACME keys and certificates remain in /var/lib/shoes/acme. Current Linux network settings stay in effect until reboot.'):'') ,
      confirm: uiText(adopt ? "Prepare legacy cleanup" : "Remove VPN and server"), action: async () => {
        busy.value = true;
        try {
          const result = await session.json<{operation_id: string}>(`/nodes/${encodeURIComponent(id.value)}/${adopt ? 'adopt-uninstall' : 'remove-vpn'}`, {method: 'POST'});
          await router.push(`/nodes/operations/${encodeURIComponent(result.operation_id)}`);
        } finally { busy.value = false }
      }};
    return;
  }
  if (action === 'edit') void router.push(`/nodes/${encodeURIComponent(id.value)}/settings`);
  else if (action === 'addresses' && !runtimeBlocked.value) addressDialog.value = true;
  else if ([commands.value.logs, commands.value.dump, commands.value.restart].includes(action)) run(action);
}
watch(id, () => { details.value = undefined; activeTab.value = 'traffic'; downtimeDaysBack.value = requestedDowntimeDaysBack = 0; closeDiagnostic(); restartOperation.value = ''; confirmation.value = undefined; void load() }, { immediate: true });
watch(session.revision, () => { clearTimeout(debounce); debounce = setTimeout(load, 400) });
watch(activeTab, () => { void load(false) });
watch(()=>[route.query.addresses,canWrite.value,runtimeBlocked.value],()=>{if(route.query.addresses&&canWrite.value&&!runtimeBlocked.value)addressDialog.value=true},{immediate:true});
onUnmounted(() => { controller?.abort(); actionController.abort(); diagnosticRequest?.abort(); clearTimeout(debounce) });
</script>

<template>
  <SSHTrustDialog ref="sshTrust" />
  <AddressChangeDialog v-if="addressDialog" :node-id="id" :retry="typeof route.query.addresses==='string'?route.query.addresses:undefined" @close="closeAddresses"/>
  <PageHeader :title="details?.node.name || t('Server')" back="/nodes" :subtitle="subtitle" refresh :loading="loading" @refresh="load()">
    <template #actions>
      <ElDropdown v-if="details" trigger="click" @command="selectAction">
        <ElButton text class="node-header-button" :icon="Ellipsis" :title="t('Actions')" :aria-label="t('Actions')" />
        <template #dropdown>
          <ElDropdownMenu>
            <ElDropdownItem v-if="canWrite && commands.logs" :command="commands.logs" :disabled="runtimeBlocked">{{ uiText("VPN logs") }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && session.can('settings:write')" command="updates">{{ uiText('Server updates') }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && session.can('settings:write') && details.node.type==='native_shoes'" command="shoes.release" :disabled="runtimeBlocked">{{uiText('Update Shoes')}}</ElDropdownItem>
            <ElDropdownItem command="journal">{{ uiText("Operation log") }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && native" command="ssh-key" :disabled="busy">{{ uiText("Server SSH key") }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && commands.dump" :command="commands.dump" :disabled="runtimeBlocked">{{ uiText("Stream snapshot") }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && commands.restart" divided :command="commands.restart" :disabled="runtimeBlocked">{{ uiText("Restart VPN") }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && native" divided command="edit" :disabled="commandsBlocked">{{ uiText("Edit settings") }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && native && details.node.type !== 'native_masque'" command="addresses" :disabled="runtimeBlocked">{{ uiText("Update IP addresses") }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && native" divided :command="maintenance ? 'resume' : 'maintenance'" :disabled="commandsBlocked || details.node.status === 'resuming'">{{ uiText(maintenance ? "Return to service" : "Enter maintenance mode") }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && native" divided command="adopt-uninstall" :disabled="commandsBlocked">{{ uiText("Prepare legacy cleanup") }}</ElDropdownItem>
            <ElDropdownItem v-if="canWrite && native" divided command="cleanup-vps" :disabled="commandsBlocked && !cleanupAfterRelease">{{ uiText("Remove VPN and server") }}</ElDropdownItem>
          </ElDropdownMenu>
        </template>
      </ElDropdown>
    </template>
  </PageHeader>
  <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon class="form-error"><ElButton @click="load()">{{ t("Retry") }}</ElButton></ElAlert>
  <ElSkeleton v-if="!details && loading" :rows="8" animated />
  <template v-if="details">
    <ElAlert v-if="maintenance || details.node.status === 'resuming'" class="form-error" type="warning" :closable="false" show-icon :title="uiText(maintenance ? 'In maintenance' : message('Returning to service', 'server-state'))" :description="uiText(maintenance ? 'The VPN will stop after the server receives the status. Without a connection, shutdown is not confirmed. Saved changes will be applied when the server returns to service.' : 'Saved settings are being applied. The VPN may run temporarily. If a step fails, the server will return to maintenance.')" />
    <p v-if="details.operation" class="subline">
      {{ details.operation.state === 'restore_failed' ? uiText("Restore failed") : details.operation.state === 'restoring' ? uiText("Restoring") : details.operation.kind.endsWith('.restart') ? uiText("Restarting VPN") : details.operation.kind.endsWith('.update') ? uiText("Updating") : uiText("Operation in progress") }}
      <RouterLink :to="`/nodes/operations/${encodeURIComponent(details.operation.id)}`">{{ uiText("Operation progress") }}</RouterLink>
    </p>
    <p v-else-if="restartOperation" class="subline"><RouterLink :to="`/nodes/operations/${encodeURIComponent(restartOperation)}`">{{ uiText("Restart result") }}</RouterLink></p>
    <NodeSummary :details="details" />
    <div class="node-tabs-area">
    <span class="node-tabs-period helper">{{ activeTab === 'online' ? t("Now") : activeTab === 'downtime' && downtimeDaysBack > 0 && details.downtime ? formatDateTime(details.downtime.from_ms, locale, true) : t("today") }}</span>
    <ElTabs v-model="activeTab" class="node-detail-tabs" :class="{ 'is-loading': loading }">
    <ElTabPane name="traffic" :label="t('Traffic')" lazy>
      <TrafficChart v-model:hidden="hiddenTraffic" v-if="activeTab === 'traffic'" :buckets="details.traffic_over_time || []" bucket="hour" />
    </ElTabPane>
    <ElTabPane name="usage" :label="t('Active users')" lazy>
    <AppTable :data="details.usage_users || []" row-key="user_id">
      <ElTableColumn :label="t('User')" min-width="140"><template #default="{ row }"><RouterLink :to="`/user/${encodeURIComponent(row.user_id)}`">{{ row.user_name || t("Unknown user") }}</RouterLink></template></ElTableColumn>
      <ElTableColumn :label="t('Connections')" min-width="170"><template #default="{ row }"><span v-for="(connection, index) in row.connections" :key="connection.id" :title="connection.id">{{ index ? ', ' : '' }}{{ connection.name || connection.id }}</span></template></ElTableColumn>
      <ElTableColumn label="TX" min-width="110" align="right"><template #header><ElTooltip :content="t('Sent by server')"><span tabindex="0">TX</span></ElTooltip></template><template #default="{ row }">{{ bytes(row.tx_bytes) }}</template></ElTableColumn>
      <ElTableColumn label="RX" min-width="110" align="right"><template #header><ElTooltip :content="t('Received by server')"><span tabindex="0">RX</span></ElTooltip></template><template #default="{ row }">{{ bytes(row.rx_bytes) }}</template></ElTableColumn>
      <ElTableColumn label="Total" min-width="110" align="right"><template #default="{ row }">{{ bytes(row.total_bytes) }}</template></ElTableColumn>
    </AppTable>
    </ElTabPane>
    <ElTabPane name="online" :label="t('Active connections')" lazy>
    <AppTable :data="details.online || []" :row-key="(row: NodeDetails['online'][number]) => row.connection_id || row.native_auth_id || ''">
      <ElTableColumn prop="display_name" :label="t('Connection')" min-width="180"><template #default="{ row }">{{ row.display_name || row.connection_id || row.native_auth_id || '—' }}</template></ElTableColumn>
      <ElTableColumn prop="count" :label="t('Sessions')" min-width="135" />
      <ElTableColumn :label="t('First seen')" min-width="165"><template #default="{ row }">{{ date(row.first_seen_at) }}</template></ElTableColumn>
      <ElTableColumn :label="t('Last activity')" min-width="165"><template #default="{ row }">{{ date(row.last_seen_at) }}</template></ElTableColumn>
    </AppTable>
    </ElTabPane>
    <ElTabPane v-if="native" name="downtime" :label="t('Downtime history')" lazy>
      <DowntimeTimeline v-model:hidden="hiddenStates" v-if="details.downtime" :window="details.downtime" :name="details.node.name" :days-back="downtimeDaysBack" :loading="loading" @move="moveDowntime" />
    </ElTabPane>
    </ElTabs>
    <ElSkeleton v-if="loading" :rows="4" animated />
    </div>
  </template>
  <ElDialog v-if="diagnostic" :model-value="true" destroy-on-close class="command-result-dialog" :title="uiText(diagnostic.title)" @close="closeDiagnostic">
    <p v-if="diagnostic.pending" role="status">{{ uiText("Requesting data from the agent…") }}</p>
    <ElAlert v-else-if="diagnostic.error" :title="uiText(diagnostic.error)" type="error" :closable="false" show-icon />
    <pre v-else-if="diagnostic.output" class="command-output">{{ diagnostic.output }}</pre>
    <p v-else>{{ uiText("No data") }}</p>
    <template #footer><ElButton @click="closeDiagnostic">{{ t("Close") }}</ElButton></template>
  </ElDialog>
  <ConfirmDialog v-if="confirmation" :title="confirmation.title" :message="confirmation.message" :confirm="confirmation.confirm" :action="confirmation.action" :format-error="lifecycleError" @close="confirmation = undefined" />
  <ConfirmDialog v-if="resumeDialog" :title="uiText('Return to service')" :confirm="uiText('Return to service')" :message="uiText('All saved settings will be applied. The VPN may start temporarily. If a step fails, the server will remain in maintenance.')" :action="()=>changeLifecycle(true)" :format-error="lifecycleError" @close="resumeDialog=false">
    <label>{{ uiText("SSH IP address") }}</label>
    <IPAddressInput v-model="resumeIP" family="any" :allow-auto="false" :label="uiText('SSH IP address')" />
    <p class="helper">{{ uiText("This address is used only for this operation. Saved server addresses and DNS records are not changed.") }}</p>
  </ConfirmDialog>
</template>

<style scoped>
.node-detail-tabs { min-width: 0; }
.node-detail-tabs.is-loading :deep(.el-tabs__content) { display: none; }
.node-tabs-area { position: relative; min-width: 0; }
.node-tabs-period { position: absolute; right: 0; top: 10px; white-space: nowrap; }
.node-detail-tabs :deep(.el-tabs__header) { padding-right: 110px; }
.node-detail-tabs :deep(.el-tabs__content) { overflow: visible; }
</style>

