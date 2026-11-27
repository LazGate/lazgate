<script setup lang="ts">
import { computed } from 'vue';
import { resolvedTheme } from '@shared/preferences';
import { useI18n } from '@shared/i18n';
import { use } from 'echarts/core';
import { SVGRenderer } from 'echarts/renderers';
import { LineChart } from 'echarts/charts';
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components';
import VChart from 'vue-echarts';
import type { TrafficBucket } from './model';
import { formatBytes } from './model';
import { formatDateTime, installationTimezone } from '@shared/datetime';

use([SVGRenderer, LineChart, GridComponent, LegendComponent, TooltipComponent]);
const props = defineProps<{ buckets: TrafficBucket[]; bucket: string; servers?: { node_id: string; name: string; buckets: TrafficBucket[] }[] }>();
const { t, locale } = useI18n();
const palette = computed(() => resolvedTheme.value === 'dark'
  ? { label: '#a8abb2', text: '#cfd3dc', surface: '#1d1e1f', border: '#414243', grid: '#303030', tooltip: '#e5eaf3', pointer: '#909399' }
  : { label: '#52616e', text: '#283b49', surface: '#edf3f5', border: '#aab9c1', grid: '#ccd7dc', tooltip: '#213442', pointer: '#647984' });
const option = computed(() => ({
  animation: false,
  color: ['#409eff', '#e6a23c', '#67c23a', '#f56c6c', '#a78bfa', '#22b8a8', '#e879b0', '#b5b85a'],
  textStyle: { fontFamily: 'system-ui, sans-serif', color: palette.value.label },
  grid: { left: 70, right: 20, top: 40, bottom: 36 },
  legend: { type: 'scroll', right: 16, top: 0, selectedMode: false, textStyle: { color: palette.value.text } },
  tooltip: {
    trigger: 'axis', triggerOn: 'mousemove|click', confine: true, renderMode: 'richText',
    backgroundColor: palette.value.surface, borderColor: palette.value.border, textStyle: { color: palette.value.tooltip },
    axisPointer: { type: 'line', lineStyle: { color: palette.value.pointer, type: 'dashed' } },
    formatter: (params: unknown) => {
      const point = Array.isArray(params) ? params[0] : params;
      const index = point && typeof point === 'object' && 'dataIndex' in point ? Number(point.dataIndex) : -1;
      const item = props.buckets[index];
      if (!item) return '';
      if (props.servers) return [formatDateTime(item.bucket_start_ms, locale.value, props.bucket !== 'hour'), ...props.servers.map(server => `${server.name}: ${formatBytes(server.buckets[index]?.total_bytes || 0, locale.value)}`)].join('\n');
      return `${formatDateTime(item.bucket_start_ms, locale.value, props.bucket !== 'hour')}\nRX: ${formatBytes(item.rx_bytes, locale.value)}\nTX: ${formatBytes(item.tx_bytes, locale.value)}\n${t("Total traffic")}: ${formatBytes(item.total_bytes, locale.value)}`;
    },
  },
  xAxis: {
    type: 'category', boundaryGap: false, data: props.buckets.map(item => item.bucket_start_ms),
    axisTick: { show: true, interval: 0, lineStyle: { color: palette.value.border } },
    axisLine: { lineStyle: { color: palette.value.border } },
    splitLine: { show: true, interval: 0, lineStyle: { color: palette.value.grid } },
    axisLabel: { hideOverlap: true, color: palette.value.label, formatter: (value: string) => new Intl.DateTimeFormat(locale.value, { timeZone: installationTimezone(), ...(props.bucket === 'hour' ? { hour: '2-digit', minute: '2-digit' } as const : { day: '2-digit', month: 'short' } as const) }).format(Number(value)) },
  },
  yAxis: { type: 'value', min: 0, minInterval: 1, splitNumber: 4, axisLabel: { color: palette.value.label, formatter: (value: number) => formatBytes(value, locale.value) }, splitLine: { lineStyle: { color: palette.value.grid } } },
  series: props.servers ? props.servers.map(server => ({ id: server.node_id, name: server.name, type: 'line', data: server.buckets.map(item => item.total_bytes), showSymbol: false, lineStyle: { width: 2 } })) : [
    { name: 'RX', type: 'line', data: props.buckets.map(item => item.rx_bytes), showSymbol: false, lineStyle: { width: 2 }, areaStyle: { opacity: 0.1 } },
    { name: 'TX', type: 'line', data: props.buckets.map(item => item.tx_bytes), showSymbol: false, lineStyle: { width: 2 }, areaStyle: { opacity: 0.06 } },
  ],
}));
</script>
<template><VChart class="traffic-chart" :option="option" :init-options="{ renderer: 'svg' }" :autoresize="true" role="img" :aria-label="t('Received and transmitted traffic for the selected period')" /></template>
