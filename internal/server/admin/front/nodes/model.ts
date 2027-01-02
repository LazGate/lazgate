import type { Node } from '../models';
import type { TrafficBucket } from '../dashboard/model';
import { installationDay } from '@shared/datetime';

export function localDowntimeDay(daysBack: number, now = new Date()) {
  return installationDay(daysBack, now);
}

export interface NodeRuntime {
  certificate_status?: 'ok' | 'warning' | 'error' | 'unavailable' | 'pending';
  certificate_expires_at?: number | null;
  agent_status: string; service_status: string; last_heartbeat_at: string | null;
  agent_version: string; protocol_version: string; recent_message?: string;
}
export interface DowntimeWindow {
  from_ms: number; to_ms: number; observed: boolean;
  intervals: { start_ms: number; end_ms: number; ongoing: boolean }[];
  states: { start_ms: number; end_ms: number; state: 'online' | 'offline' | 'unknown' | 'future' }[];
}
export interface NodeDetails {
	usage_users?: { user_id: string; user_name: string; connections: { id: string; name: string }[]; tx_bytes: number; rx_bytes: number; total_bytes: number }[];
	traffic_over_time?: TrafficBucket[];
  operation?: { id: string; kind: string; state: string };
  node: Node; runtime: NodeRuntime;
  downtime?: DowntimeWindow;
  totals: { online_count: number; active_connection_count: number; tx_bytes: number; rx_bytes: number; total_bytes: number };
  online: { connection_id: string; display_name?: string; native_auth_id?: string; count: number; first_seen_at: string; last_seen_at: string }[];
}

export function publicIPs(node: Node) {
  return [node.public_ipv4, node.public_ipv6].filter(Boolean).join(' / ');
}

export function runtimeTone(status?: string) {
  return ['active', 'running', 'online'].includes(status || '') ? 'good' : ['failed', 'offline', 'stopped', 'inactive'].includes(status || '') ? 'danger' : 'warning';
}
export function runtimeLabelKey(status?: string) {
  return ({ online: 'agentOnline', offline: 'noContact', degraded: 'vpnDegraded', active: 'vpnActive', running: 'vpnActive', inactive: 'vpnStopped', stopped: 'vpnStopped', failed: 'command_error' } as Record<string, string>)[status || ''] || 'unknownState';
}
export const commandLabels: Record<string, string> = {
  RestartVPN: 'restart',
  CollectLogs: 'collectLogs',
  DumpStreams: 'dumpStreams',
};
export function runtimeActions(type: string) {
  if (type === 'native_amneziawg' || type === 'native_masque' || type === 'native_shoes') return { logs: 'CollectLogs', restart: 'RestartVPN' };
  if (type === 'native_hysteria') return { logs: 'CollectLogs', dump: 'DumpStreams', restart: 'RestartVPN' };
  return {};
}
