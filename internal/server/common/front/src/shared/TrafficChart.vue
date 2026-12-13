<script setup lang="ts">
import ChartLegend from '@shared/ChartLegend.vue';
import { computed } from 'vue';
import { uiText } from '@shared/uiText';
import { resolvedTheme } from '@shared/preferences';
import { useI18n } from '@shared/i18n';
import { use } from 'echarts/core';
import { SVGRenderer } from 'echarts/renderers';
import { LineChart } from 'echarts/charts';
import { GridComponent, TooltipComponent } from 'echarts/components';
import VChart from 'vue-echarts';
import type { TrafficBucket } from './traffic';
import { formatBytes } from './traffic';
import { formatDateTime, installationTimezone } from '@shared/datetime';

use([SVGRenderer, LineChart, GridComponent, TooltipComponent]);
const props = defineProps<{ buckets: TrafficBucket[]; bucket: string; servers?: { node_id: string; name: string; buckets: TrafficBucket[] }[] }>();
const { t, locale } = useI18n();
const palette = computed(() => resolvedTheme.value === 'dark'
  ? { label: '#a8abb2', text: '#cfd3dc', surface: '#1d1e1f', border: '#414243', grid: '#303030', tooltip: '#e5eaf3', pointer: '#909399' }
  : { label: '#52616e', text: '#283b49', surface: '#edf3f5', border: '#aab9c1', grid: '#ccd7dc', tooltip: '#213442', pointer: '#647984' });
const hidden = defineModel<string[]>('hidden', { default: () => [] });
const colors = ['#409eff', '#e6a23c', '#67c23a', '#f56c6c', '#a78bfa', '#22b8a8', '#e879b0', '#b5b85a'];
const lines = computed(() => {
  const sources = props.servers?.map(server => ({
    id: server.node_id, name: server.name, data: (server.buckets ?? []).map(item => item.total_bytes),
  })) ?? [
    { id: 'rx', name: 'RX', data: props.buckets.map(item => item.rx_bytes) },
    { id: 'tx', name: 'TX', data: props.buckets.map(item => item.tx_bytes) },
  ];
  return sources.map((source,index) => ({
    ...source, type: 'line', showSymbol: false, lineStyle: {width: 2},
    itemStyle: {color: colors[index % colors.length]},
    areaStyle: props.servers ? undefined : {opacity: index ? 0.06 : 0.1},
  }));
});
const visible = computed(() => lines.value.filter(line => !hidden.value.includes(line.id)));
const legend = computed(() => lines.value.map(line => ({id:line.id, label:line.name, color:line.itemStyle.color})));
const option = computed(() => ({
  animation: false,
  textStyle: { fontFamily: 'system-ui, sans-serif', color: palette.value.label },
  grid: { left: 70, right: 20, top: 16, bottom: 36 },
  tooltip: {
    trigger: 'axis', triggerOn: 'mousemove|click', confine: true, renderMode: 'richText',
    backgroundColor: palette.value.surface, borderColor: palette.value.border, textStyle: { color: palette.value.tooltip },
    axisPointer: { type: 'line', lineStyle: { color: palette.value.pointer, type: 'dashed' } },
    formatter: (params: unknown) => {
      const point = Array.isArray(params) ? params[0] : params;
      const index = point && typeof point === 'object' && 'dataIndex' in point ? Number(point.dataIndex) : -1;
      const item = props.buckets[index];
      if (!item) return '';
      const values = visible.value.map(line => line.name + ': ' + formatBytes(line.data[index] ?? 0, locale.value));
      if (!props.servers && visible.value.length === 2) values.push(t('Total traffic') + ': ' + formatBytes(item.total_bytes, locale.value));
      return [formatDateTime(item.bucket_start_ms, locale.value, !['hour','week'].includes(props.bucket)), ...values].join('\n');
    },
  },
  xAxis: {
    type: 'category', boundaryGap: false, data: props.buckets.map(item => item.bucket_start_ms),
    axisTick: { show: true, interval: 0, lineStyle: { color: palette.value.border } },
    axisLine: { lineStyle: { color: palette.value.border } },
    splitLine: { show: true, interval: 0, lineStyle: { color: palette.value.grid } },
    axisLabel: { hideOverlap: true, color: palette.value.label, formatter: (value: string) => new Intl.DateTimeFormat(locale.value, { timeZone: installationTimezone(), ...(props.bucket === 'week' ? { day:'2-digit', month:'short', hour:'2-digit', minute:'2-digit' } as const : props.bucket === 'hour' ? { hour: '2-digit', minute: '2-digit' } as const : { day: '2-digit', month: 'short' } as const) }).format(Number(value)) },
  },
  yAxis: { type: 'value', min: 0, minInterval: 1, splitNumber: 4, axisLabel: { color: palette.value.label, formatter: (value: number) => formatBytes(value, locale.value) }, splitLine: { lineStyle: { color: palette.value.grid } } },
  series: visible.value,
}));
</script>
<template>
  <ChartLegend v-model:hidden="hidden" class="traffic-legend" :items="legend" />
  <div v-if="!buckets.length || !lines.length" class="traffic-chart chart-message">{{ uiText('No data') }}</div>
  <div v-else-if="!visible.length" class="traffic-chart chart-message" role="status">{{ uiText('Select a series in the legend') }}</div>
  <VChart v-else class="traffic-chart" :option="option" :update-options="{notMerge:true}" :init-options="{renderer:'svg'}" autoresize role="img" :aria-label="t('Received and transmitted traffic for the selected period')" />
</template>
<style scoped>
.traffic-legend {justify-content:flex-end;max-height:100px;overflow:auto}
.chart-message {display:grid;place-items:center;color:var(--el-text-color-secondary)}
</style>
