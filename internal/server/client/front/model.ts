export interface ClientConnection { connection: { id: string; node_id: string; name: string; protocol: string; desired_status: string; applied_status: string; pending: boolean }; node: { id: string; name: string; region?: string } }
export interface ClientConfig { id: string; connection_id: string; name: string; kind: string; client: string; config: string; import_url?: string }
export interface ClientProfile { id: string; protocol: string; kind: string; client: string; status: string; slug: string; name: string; description?: string }
export interface ClientSummary {
  user: { id: string; username: string; display_name: string };
  connections: ClientConnection[]; configs: ClientConfig[]; profiles: ClientProfile[];
  nodes: { id: string; name: string; status: string }[];
  policy: { connection_limit: number; allowed_node_ids: string[] };
  pin_enabled: boolean; csrf_token?: string;
}
export interface Challenge { start: number; length: number; signature: string; expires_at: number; [key: string]: unknown }
export interface ClientEvent { id: string; type?: string; message: string; created_at_ms: number; payload?: Record<string, unknown> }
export const validClientPassword = (value: string) => value.trim().length >= 6 && /\p{L}/u.test(value) && /\p{N}/u.test(value) && /[^\p{L}\p{N}]/u.test(value.trim());
export function profiles(summary: ClientSummary | undefined) {
  return (summary?.profiles || []).filter(p => p.status === 'active' && p.client === 'happ' && p.kind === 'hp_subscription').sort((a, b) => a.slug === 'all' ? -1 : b.slug === 'all' ? 1 : a.name.localeCompare(b.name));
}
