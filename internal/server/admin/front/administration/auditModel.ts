import { serviceName } from '@shared/serviceName';
import { uiText } from '@shared/uiText';

export const auditActions: Record<string, string> = {
  'ddns.save':"DDNS connection saved",
  'ddns.delete':"DDNS connection removed",
  'ddns.default':"Default DDNS connection changed",
  "users.policies.update": "User policies updated",
  "admin.login": "Administrator signed in",
  "admin.logout": "Administrator signed out",
  "admin.password_change": "Administrator password changed",
  "admin.password_reset": "Administrator password reset",
  "admin.identity_update": "Administrator updated",
  "admin.sessions_revoke": "Administrator sessions revoked",
  "admin.invite_create": "Invitation creation",
  "admin.invite_revoke": "Invitation revocation",
  "admin.enroll": "Administrator registration",
  "users.enroll": "User created with connections",
  "users.hold": "User blocked",
  "users.resume": "User unblocked",
  "users.delete": "User deleted",
  "connections.hold": "Connection blocked",
  "connections.resume": "Connection unblocked",
  "connections.delete": "Connection deleted",
  "nodes.settings.update": "VPN settings applied",
  "nodes.command": "Server command",
  "nodes.ssh_key.confirm": "Server SSH key confirmation",
  "nodes.hysteria_uninstall": "Hysteria2 removal",
  "nodes.vpn.cleanup": "VPN cleanup",
  "nodes.vpn.cleanup.adopt": "Prepare legacy cleanup",
  "nodes.hysteria.files.upload": "Masquerade files uploaded",
  "connections.provision": "Connection provisioned",
  get "application.settings.update"() { return uiText('Settings updated for {serviceName}', { serviceName: serviceName.value }); },
  "access_policies.create": "Access policy created",
  "access_policies.update": "Access policy updated",
  "access_policies.delete": "Access policy deleted",
  "tokens.portal.create": "User portal link issued",
  "hysteria.install": "Hysteria2 installation",
  "awg.install": "AmneziaWG installation",
};
export const auditEntities: Record<string, string> = {
  ddns:"DDNS connection",
  user: "User",
  connection: "Connection",
  node: "Server",
  ssh_host: "SSH server",
  get application() { return serviceName.value; },
  policy_tag: "Access policy",
  admin_session: "Administrator session",
  admin_identity: "Administrator",
  admin_invite: "Invitation",
  user_portal_token: "User link",
};
// Translate only known application labels; names and unknown backend values stay intact.
export function auditActionLabel(action: string): string {
  if (action === 'application.settings.update') return uiText("Settings updated for {serviceName}", { serviceName: serviceName.value });
  return Object.hasOwn(auditActions, action) ? uiText(auditActions[action]!) : action;
}
export function auditEntityLabel(entity: string): string {
  if (entity === 'application') return serviceName.value;
  return Object.hasOwn(auditEntities, entity) ? uiText(auditEntities[entity]!) : entity;
}
export function auditEntityURL(type: string, id: string): string | undefined {
  return type === "user"
    ? `/user/${encodeURIComponent(id)}`
    : type === "node"
      ? `/nodes/${encodeURIComponent(id)}`
      : undefined;
}
export function auditDetails(raw?: string): string {
  if (!raw) return "";
  try {
    return JSON.stringify(JSON.parse(raw), null, 2);
  } catch {
    return raw;
  }
}
