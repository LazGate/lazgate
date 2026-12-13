<script setup lang="ts">
import { message } from '@shared/uiText';
import { messages } from '@shared/messages';

import { uiText } from '@shared/uiText';
import ChartLegend from '@shared/ChartLegend.vue';
import { computed } from 'vue';
import { useI18n } from '@shared/i18n';
import { ElButton, ElButtonGroup, ElTooltip, ElTableColumn } from 'element-plus';
import AppTable from '@shared/AppTable';
import { ArrowLeft, ArrowRight } from '@element-plus/icons-vue';
import { duration } from '../dashboard/model';
import { formatDateTime, installationTimezone } from '@shared/datetime';
import { DateTime } from 'luxon';
import type { DowntimeWindow } from './model';

const props = withDefaults(defineProps<{ window: DowntimeWindow; rows?: { node_id: string; name: string; window: DowntimeWindow }[]; name?: string; daysBack?: number; loading: boolean; navigation?: boolean }>(), { daysBack: 0, navigation: true });
const emit = defineEmits<{ move: [daysBack: number] }>();
const { t, locale } = useI18n();
const labels = { online: 'timelineOnline', offline: 'timelineOffline', unknown: 'timelineUnknown', future: 'timelineFuture' };
const hidden = defineModel<string[]>('hidden', { default: () => [] });
const legend = computed(() => Object.entries(labels).map(([id,key]) => ({id, label:t(messages[key] ?? key)})));
const span = computed(() => props.window.to_ms - props.window.from_ms);
// Choose label precision by tick spacing, not a strict 24-hour cutoff: the
// dashboard rounds the range start, and a local day can also last 25 hours.
const timeLabels = computed(() => !props.navigation && span.value / 4 < 86400000);
const ticks = computed(() => [0, 6, 12, 18, 24].map(hour => {
  if (!props.navigation) {
    const timestamp = props.window.from_ms + span.value * hour / 24;
    const zone = installationTimezone();
    const label = new Intl.DateTimeFormat(locale.value, { timeZone: zone, ...(timeLabels.value ? { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' } as const : { day: '2-digit', month: '2-digit' } as const) }).format(timestamp);
    const day = DateTime.fromMillis(timestamp, { zone }).toISODate();
    const previousDay = DateTime.fromMillis(timestamp - span.value / 4, { zone }).toISODate();
    const date = timeLabels.value && (hour === 0 || day !== previousDay)
      ? new Intl.DateTimeFormat(locale.value, { timeZone: zone, day: '2-digit', month: '2-digit' }).format(timestamp) : '';
    return { position: hour / 24 * 100, label, date };
  }
  const start = DateTime.fromMillis(props.window.from_ms, {zone: installationTimezone()});
  const timestamp = hour === 0 ? props.window.from_ms : hour === 24 ? props.window.to_ms : start.set({hour,minute:0,second:0,millisecond:0}).toMillis();
  return { position: (timestamp - props.window.from_ms) / span.value * 100, label: `${String(hour).padStart(2, '0')}:00`, date: '' };
}));
const rows = computed(() => props.rows || [{ node_id: '', name: props.name || '', window: props.window }]);
const reports = computed(() => rows.value.flatMap(row => row.window.intervals.map(item => ({
  ...item, node_id: row.node_id, name: row.name,
  duration_ms: Math.max(0, item.end_ms - item.start_ms),
}))).sort((a, b) => b.start_ms - a.start_ms || a.node_id.localeCompare(b.node_id)));
function segments(window: DowntimeWindow) { return window.states.filter(item => !hidden.value.includes(item.state)).map(item => {
  const left = (Math.max(item.start_ms, props.window.from_ms) - props.window.from_ms) / span.value * 100;
  const right = (Math.min(item.end_ms, props.window.to_ms) - props.window.from_ms) / span.value * 100;
  return { ...item, left, width: right - left };
}) }
function describe(item: DowntimeWindow['states'][number]) {
  const start = formatDateTime(item.start_ms, locale.value);
  const end = formatDateTime(item.end_ms, locale.value);
  return `${t(messages[labels[item.state]] ?? (labels[item.state]))}: ${start} — ${end} · ${duration(item.end_ms - item.start_ms, locale.value)}`;
}
</script>

<template>
  <section class="dashboard-section">
    <div class="downtime-heading">
      <slot name="heading" />
      <div v-if="navigation" class="downtime-controls">
        <span class="helper">{{ formatDateTime(window.from_ms, locale, true) }}</span>
        <ElButtonGroup>
          <ElButton :icon="ArrowLeft" :disabled="loading" :title="uiText('Previous day')" :aria-label="uiText('Previous day')" @click="emit('move', daysBack + 1)" />
          <ElButton :icon="ArrowRight" :disabled="loading || daysBack === 0" :title="uiText('Next day')" :aria-label="uiText('Next day')" @click="emit('move', daysBack - 1)" />
        </ElButtonGroup>
        <ElButton :disabled="loading || daysBack === 0" @click="emit('move', 0)">{{ uiText("Now") }}</ElButton>
      </div>
    </div>
    <div class="downtime-chart" :aria-busy="loading">
      <div v-for="row in rows" :key="row.node_id" class="downtime-row">
      <div class="downtime-name" :title="row.name"><RouterLink v-if="row.node_id" :to="`/nodes/${encodeURIComponent(row.node_id)}`">{{ row.name }}</RouterLink><span v-else>{{ row.name }}</span></div>
      <div class="downtime-track">
        <ElTooltip v-for="item in segments(row.window)" :key="item.start_ms" :content="describe(item)" :trigger="['hover', 'focus', 'click']">
          <button type="button" class="downtime-segment" :class="`state-${item.state}`" :style="{ left: `${item.left}%`, width: `${item.width}%` }" :aria-label="describe(item)" />
        </ElTooltip>
      </div>
      </div>
      <div class="downtime-axis" :class="{ 'has-dates': timeLabels }" aria-hidden="true">
        <span v-for="tick in ticks" :key="tick.position" class="downtime-tick" :style="{ left: `${tick.position}%` }"><span class="downtime-tick-label">{{ tick.label }}</span><small v-if="tick.date" class="downtime-tick-date">{{ tick.date }}</small></span>
      </div>
    </div>
    <ChartLegend v-model:hidden="hidden" class="state-legend" :items="legend">
      <template #marker="{id}"><i :class="`state-${id}`" aria-hidden="true" /></template>
    </ChartLegend>
    <p v-if="!rows.some(row => row.window.observed)" class="helper">{{ uiText("No data for this period") }}</p>
    <p v-else-if="legend.every(item => hidden.includes(item.id))" class="helper" role="status">{{ uiText('Select a state in the legend') }}</p>
    <AppTable class="downtime-reports" :data="reports" :max-height="240" :row-style="{ height: '40px' }" :header-row-style="{ height: '40px' }">
      <ElTableColumn v-if="rows.length > 1" :label="t('Server')" min-width="150" show-overflow-tooltip><template #default="{ row }"><RouterLink :to="`/nodes/${encodeURIComponent(row.node_id)}`">{{ row.name }}</RouterLink></template></ElTableColumn>
      <ElTableColumn :label="t('From')" min-width="155"><template #default="{ row }">{{ formatDateTime(row.start_ms, locale) }}</template></ElTableColumn>
      <ElTableColumn :label="t('To')" min-width="155"><template #default="{ row }">{{ row.ongoing ? t(message("Active", "vpn")) : formatDateTime(row.end_ms, locale) }}</template></ElTableColumn>
      <ElTableColumn :label="t('Duration')" min-width="140"><template #default="{ row }">{{ duration(row.duration_ms, locale) }}</template></ElTableColumn>
    </AppTable>
  </section>
</template>

<style scoped>
.downtime-heading, .downtime-controls { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; }
.downtime-heading { justify-content: space-between; }
.downtime-heading h2 { margin: 0; }
.downtime-controls > .el-button { margin-left: 0; }
.downtime-chart { --name-width: 160px; --row-gap: 16px; margin-block-start: 12px; }
.downtime-row { display: grid; grid-template-columns: var(--name-width) minmax(0, 1fr); gap: var(--row-gap); align-items: center; margin-bottom: 10px; }
.downtime-name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.downtime-track { position: relative; height: 28px; background: var(--el-fill-color); }
.downtime-reports { margin-top: 20px; }
.downtime-reports :deep(.el-table__cell) { padding-block: 0; height: 40px; }
.downtime-reports :deep(.cell) { white-space: nowrap; line-height: 24px; }
@media (max-width: 760px) { .downtime-chart { --name-width: 96px; --row-gap: 8px; } }
.downtime-segment { position: absolute; inset-block: 0; min-width: 0; padding: 0; border: 0; border-radius: 0; cursor: pointer; }
.state-online { background: color-mix(in srgb, var(--el-color-success) 45%, var(--el-bg-color)); }
.state-offline { background: var(--el-color-danger); }
.state-unknown { background: repeating-linear-gradient(135deg, var(--el-fill-color-dark) 0 4px, var(--el-border-color) 4px 6px); }
.state-future { background: var(--el-fill-color-light); }
.downtime-segment:hover, .downtime-segment:focus-visible { filter: brightness(1.25); outline: 1px solid var(--el-text-color-primary); outline-offset: -1px; z-index: 1; }
.state-legend { display: flex; flex-wrap: wrap; gap: 8px 20px; color: var(--el-text-color-secondary); font-size: 12px; }
.state-legend i { width: 16px; height: 8px; }
.downtime-axis { position: relative; height: 28px; margin-left: calc(var(--name-width) + var(--row-gap)); border-top: 1px solid var(--el-border-color); }
.downtime-axis.has-dates { height: 44px; }
.downtime-tick-date { display: block; font-size: 10px; line-height: 14px; }
.downtime-tick { position: absolute; top: 5px; transform: translateX(-50%); color: var(--el-text-color-secondary); font-size: 12px; font-variant-numeric: tabular-nums; white-space: nowrap; }
.downtime-tick::before { content: ''; position: absolute; top: -5px; left: 50%; height: 4px; border-left: 1px solid var(--el-border-color); }
.downtime-tick:first-child { transform: none; }
.downtime-tick:first-child::before { left: 0; }
.downtime-tick:last-child { transform: translateX(-100%); }
.downtime-tick:last-child::before { left: 100%; }
</style>
