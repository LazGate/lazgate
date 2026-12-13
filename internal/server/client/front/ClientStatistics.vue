<script setup lang="ts">
import { computed, defineAsyncComponent, inject, onMounted, onUnmounted, ref, watch } from 'vue';
import { ElAlert, ElButton, ElOption, ElSelect, ElSkeleton, ElTableColumn, ElTabs, ElTabPane } from 'element-plus';
import { ArrowLeft, ArrowRight } from '@element-plus/icons-vue';
import { RefreshCw } from '@lucide/vue';
import AppTable from '@shared/AppTable';
import { messages } from '@shared/messages';
import { formatDateTime } from '@shared/datetime';
import { formatBytes } from '@shared/traffic';
import { useI18n } from '@shared/i18n';
import { publicError } from '@shared/error';
import { clientContext } from './context';
import { trafficSeries, type TrafficPeriod } from './traffic';

const TrafficChart = defineAsyncComponent(()=>import('@shared/TrafficChart.vue'));
const session = inject(clientContext)!;
const { t, locale } = useI18n();
const ranges = ['1h','24h','7d','30d'];
const range = ref('24h'), interval = ref(30000);
const tabs = { traffic:'Traffic', connections:'Traffic by connection', protocols:'Traffic by protocol' };
const tab = ref<keyof typeof tabs>('traffic');
const hidden = ref<Record<keyof typeof tabs,string[]>>({traffic:[],connections:[],protocols:[]});
const data = ref<TrafficPeriod>(), loading = ref(false), error = ref('');
const series = computed(()=>data.value && trafficSeries(data.value,tab.value));
const date = (ms:number)=>formatDateTime(ms,locale.value,'seconds');
const bytes = (n:number)=>formatBytes(n,locale.value);
// Keep exact boundaries when moving through history, even across a refresh.
const future = ref<number[]>([]);
const end = computed(()=>future.value.at(-1));
let timer: ReturnType<typeof setTimeout> | undefined;
let controller: AbortController | undefined;
function schedule() {
  clearTimeout(timer);
  if (!document.hidden && !loading.value && interval.value && !end.value) timer=setTimeout(load,interval.value);
}
async function load() {
  clearTimeout(timer);
  controller?.abort();
  const request = controller = new AbortController();
  const query = new URLSearchParams({range:range.value});
  if (end.value) query.set('to_ms',String(end.value));
  loading.value=true;
  error.value='';
  try {
    const result=await session.json<TrafficPeriod>('/session/traffic?'+query,{signal:request.signal},'strong');
    if (!request.signal.aborted) data.value=result;
  } catch (reason) {
    if (!request.signal.aborted) error.value=publicError(reason,t);
  } finally {
    if (!request.signal.aborted) { loading.value=false; schedule() }
  }
}
function move(direction:'previous'|'next'|'now') {
  if (direction==='previous' && data.value) future.value.push(data.value.from_ms);
  else if (direction==='next') future.value.pop();
  else future.value=[];
  data.value=undefined;
  void load();
}
function visibility() {
  if (document.hidden) clearTimeout(timer);
  else if (!end.value && interval.value) void load();
}
watch(range,()=>move('now'));
watch(interval,schedule);
onMounted(()=>{ document.addEventListener('visibilitychange',visibility); void load() });
onUnmounted(()=>{ document.removeEventListener('visibilitychange',visibility); controller?.abort(); clearTimeout(timer) });
</script>
<template>
  <div class="statistics-toolbar">
    <div class="dashboard-controls">
      <ElSelect v-model="range" placement="bottom-end" class="range-select" :disabled="loading" :aria-label="t('Period')">
        <ElOption v-for="value in ranges" :key="value" :value="value" :label="t(messages['range_'+value]!)" />
      </ElSelect>
      <div class="inline-actions periods">
        <ElButton :icon="ArrowLeft" :aria-label="t('Previous period')" :title="t('Previous period')" :disabled="!data || data.from_ms<=data.cutoff_ms || loading" @click="move('previous')" />
        <span v-if="data">{{ date(data.from_ms) }} – {{ date(data.to_ms) }}</span>
        <ElButton :icon="ArrowRight" :aria-label="t('Next period')" :title="t('Next period')" :disabled="!end || loading" @click="move('next')" />
        <ElButton v-if="end" @click="move('now')">{{ t('Current period') }}</ElButton>
      </div>
    </div>
    <div class="refresh-actions">
      <ElButton text :icon="RefreshCw" :loading="loading" :title="t('Refresh')" :aria-label="t('Refresh')" @click="load" />
      <ElSelect v-model="interval" placement="bottom-end" class="refresh-select" :aria-label="t('Auto-refresh')" :title="t('Auto-refresh')" :disabled="!!end">
        <ElOption v-for="value in [15000,30000,60000,300000,0]" :key="value" :value="value" :label="t(messages['autoRefresh_'+value]!)" />
      </ElSelect>
    </div>
  </div>
  <ElAlert v-if="error" type="error" :title="error" :closable="false" />
  <ElSkeleton v-if="!data && loading" :rows="6" animated />
  <template v-if="data && series">
    <ElAlert v-if="data.partial" type="info" :closable="false" :title="t('Traffic history is available from {date}.',{date:date(data.cutoff_ms)})" />
    <ElAlert v-else-if="data.from_ms<data.detail_cutoff_ms" type="info" :closable="false" :title="t('Detailed traffic for older periods may be incomplete.')" />
    <ElTabs v-model="tab">
      <ElTabPane v-for="(label,key) in tabs" :key="key" :name="key" :label="t(label)" />
    </ElTabs>
    <TrafficChart :key="tab" v-model:hidden="hidden[tab]" :bucket="range==='30d'?'day':range==='7d'?'week':'hour'" :buckets="series.total.buckets" :servers="tab==='traffic'?undefined:series.groups" />
    <AppTable :data="tab==='traffic'?[series.total]:series.groups" row-key="node_id">
      <ElTableColumn :label="t(tab==='connections'?'Connection':tab==='protocols'?'Protocol':'Traffic')" min-width="155"><template #default="{row}">{{ row.name || t('Total') }}</template></ElTableColumn>
      <ElTableColumn v-for="(label,field) in {rx:'Received',tx:'Sent',total:'Total'}" :key="field" :label="t(label)" align="right" min-width="120"><template #default="{row}">{{ bytes(row[field]) }}</template></ElTableColumn>
    </AppTable>
  </template>
</template>
<style scoped>
.statistics-toolbar, .refresh-actions { display: flex; align-items: center; gap: 4px; }
.statistics-toolbar { justify-content: space-between; flex-wrap: wrap; gap: 12px; margin-bottom: 18px; }
.refresh-actions .el-button { width: 36px; height: 36px; padding: 0; }
.refresh-actions :deep(svg) { width: 16px; height: 16px; }
.refresh-select { width: 175px; }
.range-select { width: 220px; }
.periods { font-variant-numeric: tabular-nums; }
@media (max-width: 760px) {
  .dashboard-controls, .range-select, .refresh-actions { width: 100%; }
  .refresh-select { flex: 1; }
  .refresh-actions .el-button { width: 40px; height: 40px; }
}
@media (max-width: 480px) { .periods span { order: -1; width: 100%; } }
@media (pointer: coarse) { .refresh-actions .el-button { min-width: 44px; min-height: 44px; } }
</style>
