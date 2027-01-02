export type Status = 'active' | 'held' | 'deleted';
export interface Principal { name: string; role: string; permissions: string[]; identity_id?: string }
export interface User { system?:boolean; id: string; username: string; display_name: string; status: Status; created_at: string; updated_at: string }
export interface Node {
  id: string;
  name: string;
  type: string;
  status: string;
  region?: string;
  created_at?: string;
  updated_at?: string;
  agent_status?: string;
  service_status?: string;
  cascade_exit?: boolean;
  endpoint_host?: string;
  public_ipv4?: string;
  public_ipv6?: string;
}
export interface Connection {
  id: string; user_id: string; node_id: string; name: string; protocol: string;
  desired_status: Status; applied_status: Status; pending: boolean;
  desired_version_ms: number; applied_version_ms: number; last_error_id?: string;
  created_at: string; updated_at: string;
}
export interface ConnectionRow { connection: Connection; node: Node }
export interface Summary { user: User; connections: ConnectionRow[] }
export interface ServerEvent { id: string; type: string; entity_type: string; entity_id: string; message: string; created_at_ms: number; payload?: { user_id?: string; node_id?: string; notify?: boolean } }
export interface Enrollment {
  user: User; config_page: string; partial?: boolean;
  results: { node_id: string; status: string; error_id?: string }[];
}

export const protocolForNode = (node: Node) => node.type === 'native_hysteria' || node.type === 'native_shoes' ? 'hysteria2' : node.type === 'native_amneziawg' ? 'amneziawg' : node.type === 'native_masque' ? 'masque' : '';
export const protocolLabel = (protocol: string) => ({ hysteria2: 'Hysteria2', amneziawg: 'AmneziaWG', masque: 'MASQUE' })[protocol] || protocol;
export const userLabel = (user: User) => user.display_name || user.username;
export const pendingConnection = (connection: Connection) => connection.pending || connection.desired_status !== connection.applied_status;
export const visibleConnections = (rows: ConnectionRow[], includeDeleted = false) => rows.filter(({ connection }) => includeDeleted || connection.desired_status !== 'deleted' || pendingConnection(connection));

export function canCreateOnNode(node: Node, rows: ConnectionRow[], name: string) {
  return ['active', 'maintenance'].includes(node.status) && Boolean(protocolForNode(node)) && !rows.some(({ connection }) => connection.node_id === node.id && connection.name === name.trim() && connection.desired_status !== 'deleted');
}

export const nodeProtocolLabel = (node: Node) => node.type === 'native_shoes' ? 'Shoes (Hysteria2)' : protocolLabel(protocolForNode(node));
