<script setup lang="ts">
import { uiText, uiLanguage } from '@shared/uiText';
import { computed, onUnmounted, ref, watch } from 'vue';
import { ElAlert } from 'element-plus';
import { Check, Clock, LoaderCircle, X, Minus } from '@lucide/vue';
import OperationAction from './OperationAction.vue';
import DDNSRecovery from './DDNSRecovery.vue';
import { formatDateTime } from '@shared/datetime';
import { journalActions, elapsedTime, inProgress, operationReason, operationTarget, operationState, progressSteps, stepDescription, stepName, stepGroup, type Operation, type ProgressStep } from './operationProgress';

const props = defineProps<{ operation: Operation }>();
const rows = computed(() => progressSteps(props.operation));
const actionsByStep = computed(() => new Map(rows.value.map(row=>[row.type,journalActions(props.operation,row)])));
const groups = computed(() => {
  const grouped = ['cascade.update','cascade.reinstall'].includes(props.operation.kind) || rows.value.some(row => ['settings.tunnel_apply','settings.routing_apply'].includes(row.type));
  const result: { title: string; rows: ProgressStep[] }[] = [];
  const byType = new Map(rows.value.map(row => [row.type,row]));
  for (const row of rows.value) {
    const parent = row.parentType && byType.get(row.parentType);
    if (parent && !rowOpen(parent)) continue;
    const title = grouped ? stepGroup(row.type) : '';
    let group = result.at(-1);
    if (!group || group.title !== title) { group = {title, rows: []}; result.push(group) }
    group.rows.push(row);
  }
  return result;
});
const active = computed(() => inProgress(props.operation.state));
const phases = computed(() => [...new Map(rows.value.filter(row => !row.launcher && row.status!=='skipped').map(row => [row.phase || row.type, row])).values()]);
const completed = computed(() => phases.value.filter(row => row.status === 'success' || row.status === 'deferred').length);
const expanded = ref<Record<string, boolean>>({});
const latestFailure = computed(() => phases.value.filter(r=>r.status==='error').at(-1));
function rowOpen(row:ProgressStep):boolean {
  const manual = expanded.value[row.type];
  if (manual !== undefined) return manual;
  if (row.status === 'active') return true;
  if (row.launcher) return row.status === 'error' || latestFailure.value?.parentType === row.type;
  return row === latestFailure.value;
}
watch(() => props.operation.id, () => { expanded.value = {} });
watch(rows, (current, previous) => {
  const prior = new Map(previous.map(row => [row.type, row.status]));
  for (const row of current) {
    if (row.status === 'error' && prior.has(row.type) && prior.get(row.type) !== 'error') {
      delete expanded.value[row.type];
    }
  }
});
const now = ref(Date.now());
let timer: ReturnType<typeof setInterval> | undefined;
watch(active, value => {
  clearInterval(timer); now.value = Date.now();
  if (value) timer = setInterval(() => { now.value = Date.now() }, 1000);
}, { immediate: true });
onUnmounted(() => clearInterval(timer));
const finished = computed(() => props.operation.finished_at_ms || Math.max(props.operation.started_at_ms, ...(props.operation.steps || []).map(s => s.completed_at_ms)));
const duration = computed(() => elapsedTime(props.operation.started_at_ms, active.value ? now.value : finished.value));
const overallTone = computed(() => active.value ? 'active' : props.operation.state === 'done' ? 'success' : 'error');
const statuses = { unknown: 'Result unknown', success: "Done", active: "In progress", error: "Error", pending: "Waiting", skipped: "Not run", deferred: "Deferred" };
</script>

<template>
  <div class="operation-progress">
    <div class="operation-summary">
      <div><span class="muted">{{ uiText("Server") }}</span><strong>{{ operationTarget(operation) || uiText("New server") }}</strong></div>
      <div><span class="muted">{{ uiText("Start time") }}</span><span>{{ formatDateTime(operation.started_at_ms, uiLanguage) }}</span></div>
      <div class="operation-state" :class="overallTone" role="status"><LoaderCircle v-if="active" class="spin" aria-hidden="true" /><Check v-else-if="overallTone === 'success'" aria-hidden="true" /><X v-else aria-hidden="true" />{{ operationState(operation.state) }}</div>
    </div>
    <div class="progress-heading">
      <div><h2>{{ uiText("Progress") }}</h2><p class="muted">{{ uiText("Completed {completed} of {total} steps", { completed, total: phases.length }) }}</p></div>
      <span class="elapsed"><Clock aria-hidden="true" />{{ active ? uiText("Elapsed") : uiText("Duration") }} {{ duration }}</span>
    </div>
    <ElAlert v-if="active && operation.wait_reason && !(operation.wait_reason.startsWith('Запуск этапа «') && rows.some(r=>r.type.startsWith('provision.') && r.status==='active')) && !rows.some(row=>row.summaryOnly && row.status==='active' && row.reason)" :title="operationReason(operation.wait_reason)" type="info" :closable="false" />
    <ElAlert v-if="!active && operation.actions?.some(action => action.state === 'running')" title="Наблюдение за операцией остановлено. Результат незавершённых действий на сервере неизвестен; он будет уточнён при продолжении." type="warning" :closable="false" />
    <p v-if="active && operation.retry_at_ms && operation.retry_at_ms > now" class="muted">{{uiText('Next attempt')}}: {{formatDateTime(operation.retry_at_ms, uiLanguage)}}</p>
    <section v-for="(group, index) in groups" :key="index" class="operation-group">
    <h3 v-if="group.title">{{ group.title }}</h3>
    <ol class="operation-steps" :aria-label="group.title || uiText('Operation steps')">
      <li v-for="row in group.rows" :key="row.type" :class="[row.status, {nested:!!row.parentType}]" :aria-current="row.status === 'active' ? 'step' : undefined">
        <span class="step-marker"><Check v-if="row.status === 'success'" aria-hidden="true" /><Clock v-else-if="row.status === 'deferred'" aria-hidden="true" /><LoaderCircle v-else-if="row.status === 'active'" class="spin" aria-hidden="true" /><X v-else-if="row.status === 'error'" aria-hidden="true" /><Minus v-else-if="row.status === 'skipped'" aria-hidden="true" /><span v-else class="pending-ring" /></span>
        <details class="step-content" :open="rowOpen(row)"><summary @click.prevent="expanded[row.type] = !rowOpen(row)"><strong>{{ row.title || stepName(row.type) }}</strong></summary><p v-if="row.reason && !actionsByStep.get(row.type)?.main.some(a=>a.output===row.reason)" class="step-reason">{{ operationReason(row.reason) }}</p><p v-else-if="row.status === 'active' && stepDescription(row.type)" class="muted">{{ stepDescription(row.type) }}</p>
          <template v-for="section in (['main','service'] as const)" :key="section">
            <component v-if="actionsByStep.get(row.type)?.[section].length" :is="section==='service' ? 'details' : 'div'">
              <summary v-if="section==='service'">{{ uiText('Service actions') }} ({{ actionsByStep.get(row.type)?.service.length }})</summary>
              <ul class="execution-actions">
                <li v-for="action in actionsByStep.get(row.type)?.[section]" :key="action.history?.[0]?.id ?? action.id">
                  <OperationAction :operation-kind="operation.kind" :operation-id="operation.id" :action="action" :current="active && (action.step === operation.current_step || row.status === 'active')" />
                </li>
              </ul>
            </component>
          </template>
        </details>
        <div class="step-meta"><span>{{ row.state === 'not_applicable' ? uiText('Not applicable') : row.state === 'expired' ? uiText("Timed out") : row.status === 'active' && !row.launcher && !row.type.startsWith('provision.') && operation.state === 'waiting' ? uiText("Awaiting confirmation") : uiText(statuses[row.status]) }}</span><span v-if="row.started_at_ms">{{ uiText("Start time") }} · {{formatDateTime(row.started_at_ms, uiLanguage)}}</span><span v-if="row.summaryOnly && row.started_at_ms">{{ uiText('Duration') }} · {{ elapsedTime(row.started_at_ms, row.completed_at_ms || now) }}</span><time v-if="row.completed_at_ms" class="muted" :datetime="new Date(row.completed_at_ms).toISOString()">{{ formatDateTime(row.completed_at_ms, uiLanguage) }}</time></div>
      </li>
    </ol>
    </section>
    <DDNSRecovery :operation="operation" />
    <p v-if="operation.actions?.length" class="muted">{{ uiText('Commands without a recorded result may still be running or may have been interrupted. Commands and output are filtered before saving.') }}</p>
    <ElAlert v-if="active" :title="uiText('You can close this page. The operation will continue on the server, and its progress and result will be saved in the operation log.')" type="info" :closable="false" show-icon />
    <ElAlert v-else-if="operation.state === 'restored'" :title="uiText('Changes were not applied. Previous settings were restored; the reason for the failure is shown in the corresponding step.')" type="warning" :closable="false" show-icon />
  </div>
</template>

<style scoped>
.operation-steps > li.nested { margin-inline-start: 1.5rem; }
.operation-progress { margin-bottom: 24px; }
.operation-group h3 { font-size: 15px; font-weight: 600; margin: 20px 12px 8px; }
.muted { color: var(--el-text-color-secondary); }
.operation-summary { display: flex; flex-wrap: wrap; align-items: center; gap: 20px 48px; padding-bottom: 24px; }
.operation-summary > div:not(.operation-state) { display: grid; gap: 4px; }
.operation-summary strong { font-weight: 600; overflow-wrap: anywhere; }
.operation-state { display: flex; align-items: center; gap: 8px; margin-left: auto; }
svg { width: 18px; height: 18px; flex-shrink: 0; }
.progress-heading { display: flex; justify-content: space-between; align-items: center; gap: 12px; margin-bottom: 16px; }
.progress-heading h2 { font-size: 18px; margin: 0; }
.progress-heading p { margin: 4px 0 0; font-size: 13px; }
.elapsed { display: flex; align-items: center; gap: 8px; color: var(--el-text-color-secondary); font-size: 13px; white-space: nowrap; }
.operation-steps { padding: 0; margin: 0 0 24px; list-style: none; }
.operation-steps > li { position: relative; display: grid; grid-template-columns: 32px minmax(0,1fr) minmax(100px,auto); gap: 16px; padding: 14px 12px; min-height: 60px; }
.operation-steps > li:not(:last-child)::before { content: ''; position: absolute; left: 27px; top: 40px; bottom: -12px; width: 2px; background: var(--el-border-color); }
.operation-steps > li.success:not(:last-child)::before { background: var(--el-color-success); opacity: .45; }
.step-marker { position: relative; display: flex; justify-content: center; align-items: center; width: 32px; height: 28px; }
.step-marker svg { width: 22px; height: 22px; }
.pending-ring { width: 15px; height: 15px; border: 1.5px solid var(--el-text-color-placeholder); border-radius: 50%; }
.success .step-marker, .operation-state.success { color: var(--el-color-success); }
.active .step-marker, .operation-state.active { color: var(--el-color-primary); }
.error .step-marker, .error .step-meta, .error .step-reason, .operation-state.error { color: var(--el-color-danger); }
.skipped .step-marker, .pending .step-meta { color: var(--el-text-color-placeholder); }
.execution-actions { padding: 8px 0 0; list-style: none; }
.execution-actions > li { display: block; min-width: 0; padding: 0; }
.operation-steps .execution-actions li::before { display: none; }
.step-meta { color: var(--el-text-color-secondary); }
.operation-steps > li.active { background: color-mix(in srgb, var(--el-color-primary) 8%, transparent); border-radius: 4px; }
.step-content summary { cursor: pointer; }
.step-content strong { display: inline; font-weight: 500; line-height: 26px; overflow-wrap: anywhere; }
.step-content p { margin: 3px 0 0; font-size: 13px; line-height: 1.5; white-space: pre-wrap; overflow-wrap: anywhere; }
.step-meta { display: grid; align-content: start; gap: 4px; text-align: right; font-size: 13px; line-height: 26px; }
.step-meta time { font-size: 12px; line-height: 16px; }
.active .step-meta { color: var(--el-color-primary); }
.spin { animation: operation-spin 1.2s linear infinite; }
@keyframes operation-spin { to { transform: rotate(360deg); } }
@media(prefers-reduced-motion: reduce) { .spin { animation: none; } }
@media(max-width:600px) {
  .operation-summary { gap: 16px 24px; }
  .operation-state { margin-left: 0; width: 100%; }
  .progress-heading { flex-wrap: wrap; }
  .operation-steps > li { grid-template-columns: 28px minmax(0,1fr); gap: 2px 10px; padding: 12px 8px; }
  .operation-steps > li:not(:last-child)::before { left: 21px; }
  .step-marker { width: 28px; grid-row: 1 / 3; }
  .step-meta { grid-column: 2; text-align: left; display: flex; flex-wrap: wrap; gap: 0 12px; align-items: baseline; }
}
</style>
