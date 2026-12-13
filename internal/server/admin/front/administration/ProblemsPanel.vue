<script setup lang="ts">
import { computed, inject, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElDrawer, ElOption, ElSelect, ElTableColumn, ElSkeleton } from 'element-plus';
import { ArrowLeft, ArrowRight, Check, ChevronRight } from '@lucide/vue';
import AppTable from '@shared/AppTable';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import { formatDateTime } from '@shared/datetime';
import { publicError } from '@shared/error';
import { uiText } from '@shared/uiText';
import { adminContext } from '../context';
import { problemAdvice, problemDetail, problemResolution, problemState, problemSubject, problemTitle, type Problem } from './problems';
const session = inject(adminContext)!;
const route=useRoute(),router=useRouter();
const { t, locale } = useI18n();
const items = ref<Problem[]>([]), state = ref('active'), offset = ref(0), more = ref(false), loaded = ref(false), loading = ref(false), error = ref('');
const selected = ref<Problem>(), closing = ref<Problem>();
const detailController = new AbortController();
let detailRequest=0;
async function openLinkedProblem(){
 const request=++detailRequest;const id=route.query.problem;if(typeof id!=='string')return;
 try{const p=await session.json<Problem>(`/system/problems/${encodeURIComponent(id)}`,{signal:detailController.signal});if(request===detailRequest&&!detailController.signal.aborted)selected.value=p}catch(e){if(!detailController.signal.aborted)error.value=publicError(e,t)}
}
function closeDetails(){selected.value=undefined;detailRequest++;if(route.query.problem){const query={...route.query};delete query.problem;void router.replace({query})}}
watch(()=>route.query.problem,openLinkedProblem);
const writable = computed(() => ['owner', 'admin'].includes(session.principal.value?.role || ''));
let controller: AbortController | undefined;
async function load() {
  controller?.abort(); controller = new AbortController(); const { signal } = controller;
  loading.value = true; error.value = '';
  try {
    const data = await session.json<{items: Problem[]; has_more: boolean}>(`/system/problems?state=${state.value}&offset=${offset.value}`, { signal });
    if (!signal.aborted) { items.value = data.items; more.value = data.has_more; loaded.value = true }
  } catch (e) { if (!signal.aborted) error.value = publicError(e, t) }
  finally { if (!signal.aborted) loading.value = false }
}
function filter() { offset.value = 0; void load() }
function move(n: number) { offset.value += n * 50; void load() }
async function close() {
  if (!closing.value) return;
  await session.json(`/system/problems/${closing.value.id}/close`, { method: 'POST', body: {} });
  selected.value = undefined; await load();
}
defineExpose({ refresh: load });
onMounted(()=>{void load();void openLinkedProblem()}); onUnmounted(() => {controller?.abort();detailController.abort()});
</script>
<template>
  <div class="problem-filter">
    <label for="problem-state">{{ uiText("State") }}</label>
    <ElSelect id="problem-state" v-model="state" :disabled="loading" @change="filter">
      <ElOption :label="uiText('All')" value="" />
      <ElOption v-for="value in ['active', 'resolved', 'closed']" :key="value" :label="problemState(value)" :value="value" />
    </ElSelect>
  </div>
  <ElAlert v-if="error" :title="error" type="error" show-icon :closable="false" class="form-error" />
  <ElSkeleton v-if="loading && !loaded" :rows="4" animated />
  <AppTable v-else-if="loaded" :data="items" row-key="id" @row-click="(row: Problem) => selected = row">
    <ElTableColumn :label="uiText('Problem')" min-width="240"><template #default="{ row }"><ElButton link class="problem-title" @click.stop="selected = row as Problem">{{ problemTitle(row.kind) }}</ElButton></template></ElTableColumn>
    <ElTableColumn :label="uiText('Entity')" min-width="180"><template #default="{ row }">{{ problemSubject(row as Problem) }}</template></ElTableColumn>
    <ElTableColumn :label="uiText('First / Last seen')" min-width="180"><template #default="{ row }">{{ formatDateTime(row.first_ms, locale) }}<br>{{ formatDateTime(row.last_ms, locale) }}</template></ElTableColumn>
    <ElTableColumn prop="count" :label="uiText('Occurrences')" width="100" />
    <ElTableColumn :label="uiText('State')" min-width="190"><template #default="{ row }"><span :class="row.state === 'active' ? 'danger-text' : row.state === 'resolved' ? 'success-text' : ''">{{ problemState(row.state) }}</span></template></ElTableColumn>
    <ElTableColumn width="130"><template #default="{ row }"><ElButton link type="primary" class="problem-open" @click.stop="selected = row as Problem">{{ uiText("Details") }}<ChevronRight :size="16" aria-hidden="true" /></ElButton></template></ElTableColumn>
  </AppTable>
  <div v-if="more || offset" class="problem-pagination">
    <ElButton :icon="ArrowLeft" :disabled="loading || !offset" :aria-label="uiText('Back')" :title="uiText('Back')" @click="move(-1)" />
    <span>{{ Math.floor(offset / 50) + 1 }}</span>
    <ElButton :icon="ArrowRight" :disabled="loading || !more" :aria-label="uiText('Next')" :title="uiText('Next')" @click="move(1)" />
  </div>
  <ElDrawer :model-value="!!selected" :title="selected ? problemTitle(selected.kind) : ''" size="min(640px, 100vw)" @close="closeDetails">
    <template v-if="selected">
      <dl class="problem-details">
        <dt>{{ uiText("Entity") }}</dt><dd>{{ problemSubject(selected) }}</dd>
        <dt>{{ uiText("State") }}</dt><dd>{{ problemState(selected.state) }}</dd>
        <dt>{{ uiText("First / Last seen") }}</dt><dd>{{ formatDateTime(selected.first_ms, locale) }} / {{ formatDateTime(selected.last_ms, locale) }}</dd>
        <dt>{{ uiText("Occurrences") }}</dt><dd>{{ selected.count }}</dd>
        <template v-if="selected.closed_ms"><dt>{{ uiText("Closed") }}</dt><dd>{{ formatDateTime(selected.closed_ms, locale) }}<span v-if="selected.closed_by"> · {{ selected.closed_by }}</span></dd></template>
      </dl>
      <p v-if="selected.resolution">{{ problemResolution(selected.resolution) }}</p>
      <h3>{{ uiText("Cause") }}</h3><pre class="problem-reason">{{ selected.detail === '<redacted>' ? uiText("Details are hidden because they may contain secrets.") : problemDetail(selected) || uiText("No additional data") }}</pre>
      <p>{{ problemAdvice(selected.kind, selected.subject, selected.detail) }}</p>
      <div class="problem-links">
        <RouterLink v-if="selected.operation_id" :to="`/nodes/operations/${selected.operation_id}`">{{ uiText("Open operation") }}</RouterLink>
        <RouterLink v-if="selected.node_id" :to="`/nodes/${selected.node_id}`">{{ uiText("Open server") }}</RouterLink>
      </div>
      <ElButton v-if="writable && selected.state === 'active'" :icon="Check" @click="closing = selected">{{ uiText("Close manually") }}</ElButton>
    </template>
  </ElDrawer>
  <ConfirmDialog v-if="closing" :title="uiText('Close this problem manually?')" :message="uiText('The problem will be marked as closed. This does not fix the underlying cause.')" :confirm="uiText('Close problem')" :action="close" @close="closing = undefined" />
</template>
<style scoped>
.problem-filter { display: flex; gap: 12px; align-items: center; margin: 12px 0 20px; }
.problem-filter .el-select { width: 240px; max-width: 70%; }
.problem-title { white-space: normal; text-align: left; line-height: 1.5; }
.problem-open svg { margin-left: 4px; flex-shrink: 0; }
.problem-pagination { display: flex; justify-content: flex-end; gap: 12px; align-items: center; margin-top: 16px; }
.problem-details { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr); gap: 12px; }
.problem-details dt { color: var(--el-text-color-secondary); }
.problem-details dd { margin: 0; overflow-wrap: anywhere; }
.problem-reason { white-space: pre-wrap; overflow-wrap: anywhere; font-size: 13px; }
.problem-links { display: flex; flex-wrap: wrap; gap: 16px; margin: 20px 0; }
.danger-text { color: var(--el-color-danger); }
.success-text { color: var(--el-color-success); }
</style>
