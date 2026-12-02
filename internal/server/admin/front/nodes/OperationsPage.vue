<script setup lang="ts">
import { uiText } from '@shared/uiText';
import { formatDateTime } from '@shared/datetime';
import { computed, inject, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElSkeleton, ElTableColumn } from 'element-plus';
import AppTable from '@shared/AppTable';
import { publicError } from '@shared/error';
import OperationProgress from './OperationProgress.vue';
import { operationState as state, operationKind, type Operation } from './operationProgress';
import { adminContext } from '../context';
import PageHeader from '../PageHeader.vue';

const session = inject(adminContext)!;
const route = useRoute(), router = useRouter();
const cleanupConfirmation = ref(false);
const { t, locale } = useI18n();
const operation = ref<Operation>(), rows = ref<Operation[]>([]), error = ref(''), loaded = ref(false);
const retrying = ref(false);
const loading = ref(false);
let request: AbortController | undefined;
let reloadPending = false;
const date = (value?: string | number | null) => formatDateTime(value, locale.value);
const filterNode = computed(() => typeof route.query.node === 'string' ? route.query.node : '');
const journal = computed(() => ({ path: '/nodes/operations', query: filterNode.value ? { node: filterNode.value } : {} }));
async function load() {
  if (request) { reloadPending = true; return }
  const id = route.params.operationId;
  const filter = typeof route.query.node === 'string' ? '?node_id=' + encodeURIComponent(route.query.node) : '';
  const current = request = new AbortController();
  loading.value = true;
  try {
    if (typeof id === 'string' && id !== '') {
      const data = await session.json<Operation>('/nodes/operations/' + encodeURIComponent(id), { signal: current.signal });
      if (!current.signal.aborted) operation.value = data;
    } else {
      const data = await session.json<Operation[]>('/nodes/operations' + filter, { signal: current.signal });
      if (!current.signal.aborted) rows.value = data;
    }
    if (!current.signal.aborted) { loaded.value = true; error.value = '' }
  } catch (cause) { if (!current.signal.aborted) error.value = publicError(cause, t) }
  finally { if (request === current) { request = undefined; loading.value = false; if (reloadPending) { reloadPending = false; void load() } } }
}
watch(() => route.fullPath, () => {
  cleanupConfirmation.value = false; request?.abort(); request = undefined; loaded.value = false; operation.value = undefined; rows.value = []; error.value = ''; void load();
}, { immediate: true });
watch(session.operationsRevision, load);
async function retryRollback() {
  if (!operation.value || retrying.value) return;
  retrying.value = true;
  try {
    await session.json('/nodes/operations/' + encodeURIComponent(operation.value.id) + '/rollback', { method: 'POST' });
    await load();
  } catch (cause) { error.value = publicError(cause, t) }
  finally { retrying.value = false }
}
async function controlInstallation(action: 'retry-install' | 'cancel-install') {
 if (!operation.value || retrying.value) return;
 retrying.value=true;
 try { await session.json('/nodes/operations/'+encodeURIComponent(operation.value.id)+'/'+action,{method:'POST'}); await load() }
 catch(cause){ error.value=publicError(cause,t) } finally { retrying.value=false }
}
async function cleanupInstallation() {
 if (!operation.value) return;
 const result = await session.json<{operation_id: string}>('/nodes/operations/'+encodeURIComponent(operation.value.id)+'/cleanup-vps', {method:'POST'});
 await router.push('/nodes/operations/'+encodeURIComponent(result.operation_id));
}
onUnmounted(() => { reloadPending = false; const current = request; request = undefined; current?.abort() });
</script>

<template>
  <PageHeader :title="operation ? `${operationKind(operation.kind)} · ${operation.node_name}` : route.params.operationId ? uiText('Operation') : uiText('Operation log')" :back="route.params.operationId ? journal : filterNode ? `/nodes/${encodeURIComponent(filterNode)}` : '/nodes'" refresh :loading="loading" @refresh="load" />
  <ElAlert v-if="error" :title="error" type="error" :closable="false" />
  <ElSkeleton v-else-if="!loaded" :rows="5" animated />
  <section v-else-if="operation">
    <OperationProgress :operation="operation" />
    <ElAlert v-if="operation.cleanup_operation_id" :closable="false" type="info" :title="uiText('Cleanup was requested. This installation cannot be resumed; start a new installation after cleanup.')" />
    <RouterLink v-if="operation.cleanup_operation_id" :to="`/nodes/operations/${encodeURIComponent(operation.cleanup_operation_id)}`"><ElButton>{{ uiText('View cleanup operation') }}</ElButton></RouterLink>
    <template v-if="operation.kind.endsWith('.install') && session.can('nodes:write')">
      <ElButton v-if="!operation.cleanup_operation_id && ['failed','expired','cancelled'].includes(operation.state)" :loading="retrying" @click="controlInstallation('retry-install')">{{ uiText('Retry installation step') }}</ElButton>
      <ElButton v-if="['failed','expired','cancelled'].includes(operation.state)" :disabled="retrying" @click="cleanupConfirmation = true">{{ uiText('Clean VPS') }}</ElButton>
      <ElButton v-if="['running','waiting'].includes(operation.state)" :disabled="operation.cancel_requested" :loading="retrying" @click="controlInstallation('cancel-install')">{{ uiText('Cancel installation') }}</ElButton>
      <ElAlert v-if="operation.cancel_requested && ['running','waiting'].includes(operation.state)" :closable="false" type="info" :title="uiText('Cancellation requested. Waiting for the current action to finish safely.')" />
    </template>
    <RouterLink v-if="operation.state === 'done' && operation.kind !== 'vpn.cleanup' && !/\.uninstall$/.test(operation.kind)" :to="operation.kind==='cascade.update' ? (operation.cascade_id?`/cascades/${operation.cascade_id}`:'/cascades') : `/nodes/${encodeURIComponent(operation.node_id)}`"><ElButton>{{ uiText(operation.kind==='cascade.update'?"Cascades":"Go to server") }}</ElButton></RouterLink>
    <RouterLink v-if="(operation.state === 'restored' || ['failed', 'expired'].includes(operation.state) && ['settings.check','settings.cascade_prepare'].includes(operation.current_step) || ['failed','expired'].includes(operation.state) && (operation.kind.includes('.addresses.') || operation.kind==='cascade.update')) && session.can('nodes:write')" :to="operation.kind==='cascade.update' ? {path:operation.cascade_id?`/cascades/${operation.cascade_id}/edit`:'/cascades/new',query:{retry:operation.id,node_id:operation.node_id}} : operation.kind.includes('.addresses.') ? {path:`/nodes/${encodeURIComponent(operation.node_id)}`,query:{addresses:operation.id}} : { path: `/nodes/${encodeURIComponent(operation.node_id)}/settings`, query: { retry: operation.id } }"><ElButton type="primary">{{ uiText("Fix and retry") }}</ElButton></RouterLink>
    <ElButton v-if="operation.state === 'restore_failed' && session.can('nodes:write')" :loading="retrying" @click="retryRollback">{{ uiText(['cascade.cleanup','settings.cascade_cleanup'].includes(operation.current_step) ? "Retry finalization" : "Retry restore") }}</ElButton>
  </section>
  <AppTable v-else :data="rows" row-key="id" scrollbar-always-on>
    <ElTableColumn :label="uiText('Server')" min-width="150"><template #default="{ row }"><RouterLink :to="{ path: `/nodes/operations/${encodeURIComponent(row.id)}`, query: filterNode ? { node: filterNode } : {} }">{{ row.node_name }}</RouterLink></template></ElTableColumn>
    <ElTableColumn :label="uiText('Operation')" min-width="150"><template #default="{ row }">{{ operationKind(row.kind) }}</template></ElTableColumn>
    <ElTableColumn :label="uiText('Status')" min-width="135"><template #default="{ row }">{{ state(row.state) }}</template></ElTableColumn>
    <ElTableColumn :label="uiText('Start time')" min-width="160"><template #default="{ row }">{{ date(row.started_at_ms) }}</template></ElTableColumn>
  </AppTable>
  <ConfirmDialog v-if="cleanupConfirmation" :title="uiText('Clean VPN installation from VPS?')" :message="uiText('Remove resources left by this installation using its saved SSH access. The operation history and any node registration will be kept.')" :confirm="uiText('Clean VPS')" :action="cleanupInstallation" @close="cleanupConfirmation = false" />
</template>
