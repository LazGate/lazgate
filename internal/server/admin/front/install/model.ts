import { shoesDraft, shoesPayload } from '../settings/shoes';
import awgDefaults from '../../../agent/operations/configview/amnezia-defaults.json';
import { uiText } from '@shared/uiText';
import ipaddr from 'ipaddr.js';
import { amneziaDraft, amneziaPayload, hysteriaDraft, hysteriaPayload, type SettingsModel } from '../settings/model';
import { isValidName } from '@shared/names';

export type Protocol = 'shoes' | 'hysteria' | 'amnezia' | 'masque';
export interface Identity { node_name: string; region: string; ssh_host: string; ssh_port: number; bootstrap_user: string; bootstrap_password: string }
export function parseIP(value: string) {
  try {
    const input = value.trim();
    if (!input || /[%\[\]]/.test(input) || !input.includes(':') && !ipaddr.IPv4.isValidFourPartDecimal(input)) return;
    let parsed = ipaddr.parse(input);
    if (parsed.kind() === 'ipv6' && (parsed as ipaddr.IPv6).isIPv4MappedAddress()) parsed = (parsed as ipaddr.IPv6).toIPv4Address();
    return parsed;
  } catch { return }
}
export const automaticDomain = (value: string) => { const parsed = parseIP(value); return parsed?.kind() === 'ipv4' ? `h2.${parsed.toString().replaceAll('.', '-')}.sslip.io` : '' };
export function identityErrors(value: Identity): Record<string, string> {
  const errors: Record<string, string> = {};
  if (!isValidName(value.node_name)) errors.node_name = uiText("Only Latin letters, digits, hyphens, dots, and underscores.");
  if (!parseIP(value.ssh_host)) errors.ssh_host = uiText("Enter an IP address without a domain, port, or zone.");
  if (!Number.isInteger(value.ssh_port) || value.ssh_port < 1 || value.ssh_port > 65535) errors.ssh_port = uiText("Port from 1 to 65535");
  if (!value.bootstrap_user.trim()) errors.bootstrap_user = uiText("Enter a user");
  if (!value.bootstrap_password) errors.bootstrap_password = uiText("Enter a password");
  return errors;
}
export function defaults(protocol: Protocol, hysteria: SettingsModel): SettingsModel {
  if (protocol === 'shoes') return shoesDraft();
  if (protocol === 'masque') return { endpoint_host: '', outgoing_ipv6: 'auto', settings: JSON.parse(document.getElementById('masque-defaults')!.textContent!) };
  if (protocol === 'hysteria') return hysteriaDraft({ outgoing_ipv6: 'auto', config_version_ms: 0, endpoint_host: '', endpoint_port: 443, settings: hysteria });
  return { ...amneziaDraft({ ...awgDefaults, client_ipv4_cidr: '10.8.1.0/24', client_route_allowed_ips: '0.0.0.0/0, ::/0', header_protection_key_set:true }), endpoint_host:'', outgoing_ipv6:'auto', config_version_ms:0 };

}
export function installPayload(protocol: Protocol, identity: Identity, draft: SettingsModel, allowUpgrade: boolean | undefined, enableUFW = false) {
  const common = { ...identity, ...(enableUFW ? {enable_ufw:true} : {}), allow_package_upgrade: allowUpgrade, outgoing_ipv6: draft.outgoing_ipv6 || 'auto', node_name: identity.node_name.trim(), ssh_host: parseIP(identity.ssh_host)?.toString() || '', bootstrap_user: identity.bootstrap_user.trim() };
  if (protocol === 'shoes') return { ...common, public_domain: draft.endpoint_host.trim(),linux:draft.linux, settings: shoesPayload(draft).settings };
  if (protocol === 'masque') return { ...common, public_domain: draft.endpoint_host.trim(), settings: JSON.parse(JSON.stringify(draft.settings)) };
  if (protocol === 'amnezia') return { ...common, settings: amneziaPayload(draft) };
  const body = hysteriaPayload(draft);
  return { ...common, public_domain: body.endpoint_host.trim(), hysteria_port: body.endpoint_port, settings: { ...body.settings, listen_port: body.endpoint_port }, file_set_id: body.file_set_id };
}

