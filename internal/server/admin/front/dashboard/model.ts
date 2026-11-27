import type { DowntimeWindow } from '../nodes/model';
import { translate, uiLanguage } from '@shared/uiText';
export interface CurrentStatus { online_nodes: number; total_nodes: number; online_connections: number; updated_at_ms: number }
export interface TrafficBucket { bucket_start_ms: number; bucket_label: string; rx_bytes: number; tx_bytes: number; total_bytes: number }
export interface DashboardNode {
  node_id: string; name: string; status: string; service_status: string; online_users: number; online_connections: number;
  traffic_bytes: number; availability_percent: number; offline_duration_ms: number; last_heartbeat_ms: number;
}
export interface DashboardData {
  node_traffic_series: { node_id: string; name: string; buckets: TrafficBucket[] }[];
  range: { from_ms: number; to_ms: number; bucket: string };
  summary: { online_nodes: number; total_nodes: number; online_users: number; total_traffic_bytes: number; availability_percent: number; offline_duration_ms: number };
  traffic_over_time: TrafficBucket[];
	transit_over_time?:TrafficBucket[];
  nodes: DashboardNode[];
  online_users: { connection_id: string; native_auth_ids: string[]; display_name: string; nodes: string[]; connections: number; last_seen_ms: number }[];
  top_users_by_traffic: { user_id: string; display_name: string; traffic_bytes: number; rx_bytes: number; tx_bytes: number; online: boolean }[];
  traffic_by_node: { node_id: string; name: string; traffic_bytes: number; online: boolean }[];
  downtime: { node_id: string; name: string; offline_duration_ms: number; currently_offline: boolean; window: DowntimeWindow }[];
}
export type Tone = 'neutral' | 'good' | 'warning' | 'danger';
export function serverTone(online: number, total: number): Tone { return total <= 0 ? 'neutral' : online >= total ? 'good' : online <= 0 ? 'danger' : 'warning' }
export function availabilityTone(value: number, total: number, offlineMS = 0): Tone { return total <= 0 ? 'neutral' : value >= 100 && offlineMS === 0 ? 'good' : value >= 99 ? 'warning' : 'danger' }
export function formatBytes(value: number, locale = uiLanguage.value) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let n = Math.max(0, value), index = 0;
  while (n >= 1024 && index < units.length - 1) { n /= 1024; index++ }
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: index ? 1 : 0 }).format(n)} ${translate(locale, units[index]!)}`;
}
export function formatAvailability(value: number, offlineMS = 0, locale = uiLanguage.value) {
  const rounded = Math.round(value * 10) / 10;
  if (rounded >= 100 && (value < 100 || offlineMS > 0)) return '< 100 %';
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(value)} %`;
}
export function duration(ms: number, locale = uiLanguage.value) {
  const seconds = Math.max(0, Math.floor(ms / 1000));
  if (seconds < 60) return translate(locale, '{count} s', { count: seconds });
  if (seconds < 3600) return translate(locale, '{count} min', { count: Math.floor(seconds / 60) });
  return translate(locale, '{hours} h {minutes} min', { hours: Math.floor(seconds / 3600), minutes: Math.floor(seconds % 3600 / 60) });
}
