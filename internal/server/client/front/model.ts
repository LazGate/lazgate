export interface ClientRepresentation { id: string; client: string; name: string; kind: string; routing: boolean; subscription: boolean; qr: boolean; download: boolean; import_scheme?: string; notice?: string; unavailable_reason?: string; group?: ClientRepresentation }
export interface RepresentationExport { body: string; content_type: string; subscription_url?: string; import_url?: string; notice?: string }
// Full routing profiles first, domain-only Apple profiles next, then native/app-managed routing.
const representationOrder = [
  'clash-mi-config', 'happ-subscription', 'karing-config', 'sing-box-config', 'v2box-config',
  'apple-relay', 'amnezia-vpn', 'amnezia-native-conf', 'hiddify-subscription', 'hiddify-awg', 'hy2-uri', 'masque-json',
];
export function orderedRepresentations(items: ClientRepresentation[]) {
  const rank = (id: string) => {
    const index = representationOrder.indexOf(id.startsWith('masque-') ? 'masque-json' : id);
    return index < 0 ? representationOrder.length : index;
  };
  return [...items].sort((a, b) => rank(a.id) - rank(b.id) || a.name.localeCompare(b.name, 'en') || a.id.localeCompare(b.id, 'en'));
}
export interface ClientConnection { connection: { id: string; node_id: string; name: string; protocol: string; desired_status: string; applied_status: string; pending: boolean }; node: { id: string; name: string; region?: string } }
export interface ClientProfile { id: string; group_id?: string; client: string; status: string; slug: string; name: string; description?: string }
export interface ClientSummary {
  sessions?: Record<string,number>;
  connection_groups: { id: string; name: string; connection_ids: string[] }[];
  user: { id: string; username: string; display_name: string };
  representation_errors?: Record<string, string>; representations?: Record<string, ClientRepresentation[]>; connections: ClientConnection[]; profiles: ClientProfile[];
  nodes: { id: string; name: string; status: string }[];
  policy: { connection_limit: number; allowed_node_ids: string[] };
  pin_enabled: boolean; csrf_token?: string;
}
export interface Challenge { start: number; length: number; signature: string; expires_at: number; [key: string]: unknown }
export interface ClientEvent { id: string; type?: string; message: string; created_at_ms: number; payload?: Record<string, unknown> }
export const validClientPassword = (value: string) => value.trim().length >= 6 && /\p{L}/u.test(value) && /\p{N}/u.test(value) && /[^\p{L}\p{N}]/u.test(value.trim());
export function profiles(summary: ClientSummary | undefined, client?: string) {
  return (summary?.profiles || []).filter(p => p.status === 'active' && p.client === client).sort((a, b) => a.slug === 'all' ? -1 : b.slug === 'all' ? 1 : a.name.localeCompare(b.name));
}
