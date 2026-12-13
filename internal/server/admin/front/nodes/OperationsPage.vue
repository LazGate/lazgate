<script setup lang="ts">
import ConfigurationView from '../settings/ConfigurationView.vue';
import AddressChangeDialog from './AddressChangeDialog.vue';
import { uiText } from '@shared/uiText';
import { formatDateTime } from '@shared/datetime';
import { computed, inject, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import { useI18n } from '@shared/i18n';
import { FileText } from '@lucide/vue';
import { ElDialog, ElAlert, ElButton, ElSkeleton, ElTableColumn } from 'element-plus';
import AppTable from '@shared/AppTable';
import { publicError } from '@shared/error';
import OperationProgress from './OperationProgress.vue';
import { operationState as state, operationKind, operationTarget, type Operation } from './operationProgress';
import { adminContext } from '../context';
import PageHeader from '../PageHeader.vue';

const session = inject(adminContext)!;
const route = useRoute(), router = useRouter();
const cleanupConfirmation = ref(false);
const reinstallConfirmation = ref<{ id: string; kind: string }>();
const { t, locale } = useI18n();
const operation = ref<Operation>(), rows = ref<Operation[]>([]), error = ref(''), loaded = ref(false);
const retrying = ref(false);
const canReinstall = computed(() => {
  const op = operation.value;
  return op?.reinstallation?.available && ['failed', 'expired', 'cancelled'].includes(op.state) && session.can('nodes:write');
});
watch(canReinstall, available => {
  if (!available) reinstallConfirmation.value = undefined;
});
const selectedAttempt = ref('');
const attemptView=computed(()=>operation.value?.attempts?.find(a=>a.id===(selectedAttempt.value||operation.value?.attempt_id)));
const removal=computed(()=>['vpn.cleanup','hysteria2.uninstall','vpn.cleanup.adopt'].includes(operation.value?.kind ?? ''));
const pendingConfirmations=computed(()=>{
 const attempt=attemptView.value, request=attempt?.configuration?.requested;
 if(!request)return [];
 const facts=attempt?.confirmed ?? {}, pending:string[]=[];
 if(request.outgoing_ipv6==='auto' && !('outgoing_ipv6' in facts))pending.push(uiText('Allow outbound IPv6'));
 const dns=request.network?.ddns ?? request.ddns;
 if(dns && !facts.ddns)pending.push('DNS');
 if(Array.isArray(request.components))for(const item of request.components){
  if(!facts['version.'+item.component])pending.push(item.component);
 }
 return pending;
});
const confirmedGroups = computed(() => {
 const attempt=attemptView.value;
 const groups=new Map<number,Record<string,unknown>>();
 for (const [field,value] of Object.entries(attempt?.confirmed ?? {})){
   const number=attempt?.confirmed_by?.[field] ?? attempt?.number ?? 1;
   if(!groups.has(number))groups.set(number,{});
   groups.get(number)![field]=value;
 }
 return [...groups].sort(([a],[b])=>a-b);
});
const visibleOperation = computed(() => {
 const op = operation.value; if (!op) return undefined;
 if (!selectedAttempt.value && op.actions?.some(a => a.kind === 'cleanup_stage')) return op;
 const attempt = selectedAttempt.value || op.attempt_id;
 if (!attempt) return op;
 const first = op.attempts?.[0]?.id === attempt;
 const steps = op.steps?.filter(s => s.attempt_id === attempt || first && !s.attempt_id);
 const historical = attempt !== op.attempt_id;
 return {...op, actions: op.actions?.filter(a => a.attempt_id === attempt || first && !a.attempt_id), steps,
   ...(historical ? {state: attemptView.value?.outcome || 'unknown', current_step: steps?.at(-1)?.type || op.attempts?.find(a => a.id === attempt)?.step || op.current_step} : {})};
});
const actionSubject = computed(() => {
 const kind = operation.value?.kind || '';
 if (kind.endsWith('.install') || kind.endsWith('.reinstall')) return 'установку';
 if (kind === 'vpn.cleanup' || kind.endsWith('.uninstall')) return 'очистку';
 if (kind.endsWith('.restart')) return 'перезапуск';
 if (kind.startsWith('release.') || kind.endsWith('.update')) return 'обновление';
 return 'операцию';
});
const settingsLabel = computed(() => ({установку: 'Настройки установки', обновление: 'Настройки обновления', очистку: 'Настройки очистки', перезапуск: 'Настройки перезапуска', операцию: 'Настройки операции'}[actionSubject.value]));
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
  selectedAttempt.value = ''; cleanupConfirmation.value = false; reinstallConfirmation.value = undefined; request?.abort(); request = undefined; loaded.value = false; operation.value = undefined; rows.value = []; error.value = ''; void load();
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
async function controlInstallation(action: 'continue' | 'cancel-install') {
 if (!operation.value || retrying.value) return;
 retrying.value=true;
 try { await session.json('/nodes/operations/'+encodeURIComponent(operation.value.id)+'/'+action,{method:'POST', body: action === 'continue' ? {attempt_id: operation.value.attempt_id || null} : undefined}); await load() }
 catch(cause){ error.value=publicError(cause,t) } finally { retrying.value=false }
}
async function reinstallOperation() {
 const target = reinstallConfirmation.value;
 if (!canReinstall.value || !target || route.params.operationId !== target.id) return;
 const result = await session.json<{operation_id: string}>('/nodes/operations/'+encodeURIComponent(target.id)+'/reinstall', {method:'POST'});
 await router.push('/nodes/operations/'+encodeURIComponent(result.operation_id));
}
async function cleanupInstallation() {
 if (!operation.value) return;
 const result = await session.json<{operation_id: string}>('/nodes/operations/'+encodeURIComponent(operation.value.id)+'/cleanup-vps', {method:'POST'});
 await router.push('/nodes/operations/'+encodeURIComponent(result.operation_id));
}
onUnmounted(() => { reloadPending = false; const current = request; request = undefined; current?.abort() });
const configurationOpen = ref(false);
watch(() => operation.value?.id, () => { configurationOpen.value=false });
const editingAddresses = ref(false);
</script>

<template>
  <PageHeader :title="operation ? `${operationKind(operation.kind)} · ${operationTarget(operation)}` : route.params.operationId ? uiText('Operation') : uiText('Operation log')" :back="route.params.operationId ? journal : filterNode ? `/nodes/${encodeURIComponent(filterNode)}` : '/nodes'" refresh :loading="loading" @refresh="load">
    <template #beforeRefresh><ElButton v-if="attemptView?.configuration" text :icon="FileText" :title="uiText('Configuration')" :aria-label="uiText('Configuration')" @click="configurationOpen=true" /></template>
  </PageHeader>
  <ElAlert v-if="error" :title="error" type="error" :closable="false" />
  <ElSkeleton v-else-if="!loaded" :rows="5" animated />
  <section v-else-if="operation">
    <OperationProgress v-if="visibleOperation" :operation="visibleOperation" />
    <ElAlert v-if="operation.cleanup_operation_id" :closable="false" type="info" :title="uiText('Cleanup was requested. This installation cannot be resumed; start a new installation after cleanup.')" />
    <RouterLink v-if="operation.cleanup_operation_id" :to="`/nodes/operations/${encodeURIComponent(operation.cleanup_operation_id)}`"><ElButton>{{ uiText('View cleanup operation') }}</ElButton></RouterLink>
    <div class="operation-controls">
    <template v-if="session.can('nodes:write') && (!operation.kind.startsWith('release.') || session.can('settings:write'))">
      <ElButton v-if="operation.continuation?.available" :loading="retrying" aria-describedby="operation-continue-note" @click="controlInstallation('continue')">Продолжить {{ actionSubject }} *</ElButton>
      <ElAlert v-if="!operation.cleanup_operation_id && !operation.continuation?.available && ['failed','expired','cancelled'].includes(operation.state) && operation.continuation?.reason" :title="operation.continuation.reason" type="info" :closable="false" />
    </template>
    <ElButton v-if="canReinstall" @click="reinstallConfirmation = { id: operation.id, kind: operation.kind }">Очистить и установить заново</ElButton>
    <RouterLink v-if="operation.input_settings_url && session.can('nodes:write')" :to="operation.input_settings_url"><ElButton>{{ settingsLabel }}</ElButton></RouterLink>
    <ElButton v-if="operation.kind.includes('.addresses.') && ['settings.check','settings.network','settings.dns'].includes(operation.current_step) && operation.continuation?.available && session.can('nodes:write')" @click="editingAddresses=true">{{ settingsLabel }}</ElButton>
    <AddressChangeDialog v-if="editingAddresses" :node-id="operation.node_id" :continuation="operation.id" @close="editingAddresses=false"/>
    <RouterLink v-if="!operation.kind.includes('.addresses.') && operation.current_step.startsWith('settings.') && operation.continuation?.available && session.can('nodes:write')" :to="{path: `/nodes/${encodeURIComponent(operation.node_id)}/settings`, query: {continuation: operation.id}}"><ElButton>{{ settingsLabel }}</ElButton></RouterLink>

    <template v-if="(operation.kind.endsWith('.install') || operation.kind.endsWith('.reinstall')) && session.can('nodes:write')">
      <ElButton v-if="operation.kind !== 'cascade.reinstall' && !operation.cleanup_operation_id && ['failed','expired','cancelled'].includes(operation.state)" :disabled="retrying" type="danger" plain @click="cleanupConfirmation = true">Отменить установку</ElButton>
      <ElButton v-if="['running','waiting'].includes(operation.state)" :disabled="operation.cancel_requested" :loading="retrying" @click="controlInstallation('cancel-install')">Остановить установку</ElButton>
      <ElAlert v-if="operation.cancel_requested && ['running','waiting'].includes(operation.state)" :closable="false" type="info" :title="uiText('Cancellation requested. Waiting for the current action to finish safely.')" />
    </template>
    </div>
    <p id="operation-continue-note" v-if="operation.continuation?.available && session.can('nodes:write') && (!operation.kind.startsWith('release.') || session.can('settings:write'))">* Продолжение начнётся с остановившегося этапа. Изменения настроек завершённых этапов не применятся повторно.</p>
    <details class="operation-attempts" v-if="operation.attempts?.length"><summary>Попытки операции</summary><ElButton v-if="selectedAttempt && operation.actions?.some(a => a.kind === 'cleanup_stage')" @click="selectedAttempt = ''">Все запуски этапов</ElButton><p v-for="attempt in operation.attempts" :key="attempt.id"><ElButton @click="selectedAttempt = attempt.id">{{ uiText('Attempt') }} {{ attempt.number }} · {{ date(attempt.started_at_ms) }}<template v-if="attempt.outcome || attempt.id === operation.attempt_id"> · {{ state(attempt.outcome || operation.state) }}</template></ElButton></p></details>
    <ElDialog v-if="attemptView?.configuration" :key="attemptView.id" v-model="configurationOpen" destroy-on-close class="application-dialog" width="min(900px, 95vw)" :title="uiText('Configuration')">
      <p>{{ state(attemptView.outcome || (attemptView.id === operation.attempt_id ? operation.state : 'unknown')) }}</p>
      <RouterLink v-if="attemptView.source_operation_id" :to="'/nodes/operations/'+attemptView.source_operation_id">{{ uiText('Original operation') }}</RouterLink>
      <ConfigurationView v-if="attemptView.configuration.cleanup" result heading="Cleanup plan" :view="{...attemptView.configuration,before:undefined,defaults:undefined,requested:attemptView.configuration.cleanup}"/>
      <ConfigurationView v-if="removal && attemptView.configuration.before" heading="Configuration before cleanup" :view="{...attemptView.configuration,before:undefined,requested:attemptView.configuration.before}"/>
      <ConfigurationView :heading="removal ? 'Cleanup plan' : undefined" :view="removal ? {...attemptView.configuration,before:undefined} : attemptView.configuration"/>
      <h3 v-if="!attemptView.confirmed">{{ uiText('Confirmed results') }}</h3>
      <ConfigurationView v-for="[number,confirmed] in confirmedGroups" :key="number" result :heading="uiText('Confirmed results')+' · '+uiText('Attempt')+' '+number" :view="{...attemptView.configuration, before:undefined,defaults:undefined,requested:confirmed}"/>
      <p v-if="!attemptView.confirmed">{{ uiText('Awaiting confirmation') }}</p>
      <p v-for="field in pendingConfirmations" :key="field">{{ field }} — {{ uiText('Pending discovery') }}</p>
    </ElDialog>
    <RouterLink v-if="operation.state === 'done' && operation.kind !== 'vpn.cleanup' && !/\.uninstall$/.test(operation.kind)" :to="operation.kind==='cascade.update' ? (operation.cascade_id?`/cascades/${operation.cascade_id}`:'/cascades') : `/nodes/${encodeURIComponent(operation.node_id)}`"><ElButton>{{ uiText(operation.kind==='cascade.update'?"Cascades":"Go to server") }}</ElButton></RouterLink>
    <RouterLink v-if="(!operation.kind.includes('.addresses.') || !operation.continuation?.available) && (operation.state === 'restored' || ['failed', 'expired'].includes(operation.state) && ['settings.check','settings.cascade_prepare'].includes(operation.current_step) || ['failed','expired'].includes(operation.state) && (operation.kind.includes('.addresses.') || operation.kind==='cascade.update')) && session.can('nodes:write')" :to="operation.kind==='cascade.update' ? {path:operation.cascade_id?`/cascades/${operation.cascade_id}/edit`:'/cascades/new',query:{retry:operation.id,node_id:operation.node_id}} : operation.kind.includes('.addresses.') ? {path:`/nodes/${encodeURIComponent(operation.node_id)}`,query:{addresses:operation.id}} : { path: `/nodes/${encodeURIComponent(operation.node_id)}/settings`, query: { retry: operation.id } }"><ElButton type="primary">{{ uiText("Fix and retry") }}</ElButton></RouterLink>
    <ElButton v-if="operation.state === 'restore_failed' && session.can('nodes:write')" :loading="retrying" @click="retryRollback">{{ uiText(['cascade.cleanup','settings.cascade_cleanup'].includes(operation.current_step) ? "Retry finalization" : "Retry restore") }}</ElButton>
  </section>
  <AppTable v-else :data="rows" row-key="id" scrollbar-always-on>
    <ElTableColumn :label="uiText('Server')" min-width="150"><template #default="{ row }"><RouterLink :to="{ path: `/nodes/operations/${encodeURIComponent(row.id)}`, query: filterNode ? { node: filterNode } : {} }">{{ operationTarget(row as Operation) }}</RouterLink></template></ElTableColumn>
    <ElTableColumn :label="uiText('Operation')" min-width="150"><template #default="{ row }">{{ operationKind(row.kind) }}</template></ElTableColumn>
    <ElTableColumn :label="uiText('Status')" min-width="135"><template #default="{ row }">{{ state(row.state) }}</template></ElTableColumn>
    <ElTableColumn :label="uiText('Start time')" min-width="160"><template #default="{ row }">{{ date(row.started_at_ms) }}</template></ElTableColumn>
  </AppTable>
  <ConfirmDialog v-if="reinstallConfirmation" title="Очистить и установить заново?" :message="reinstallConfirmation.kind.startsWith('cascade.') ? 'Каскад будет очищен и настроен заново с сохранением карточек и связей. Прежнюю операцию продолжить будет нельзя.' : 'Очистка сохранит управляющий SSH-доступ, карточку и связи. Затем установка начнётся сначала с новой идентичностью агента. Прежнюю операцию продолжить будет нельзя.'" confirm="Очистить и установить заново" :action="reinstallOperation" @close="reinstallConfirmation = undefined" />
  <ConfirmDialog v-if="cleanupConfirmation" title="Отменить установку?" message="Установка будет отменена. Созданные ею компоненты будут удалены с сервера. Установленные системные пакеты сохранятся. SSH-доступ сохранится. История операции и регистрация сервера сохранятся." confirm="Отменить установку" :action="cleanupInstallation" @close="cleanupConfirmation = false" />
</template>

<style scoped>
.operation-controls { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 16px; }
.operation-controls :deep(.el-button + .el-button) { margin-left: 0; }
.operation-attempts { margin-top: 24px; margin-bottom: 16px; }
</style>
