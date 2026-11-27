import { uiText, uiLanguage } from '@shared/uiText';
import ipaddr from 'ipaddr.js';

// Protocol settings are heterogeneous JSON documents defined by the server API.
export type SettingsModel = Record<string, any>;
export interface Field {
  path: string; label: string; type?: 'number' | 'boolean' | 'select' | 'textarea' | 'password' | 'bandwidth' | 'duration' | 'ports' | 'number-range' | 'ipv4' | 'ipv4-list';
  min?: number; max?: number; required?: boolean; options?: { value: string | number; label: string }[];
  when?: (model: SettingsModel) => boolean;
  offValue?: string;
  wide?: boolean; description?: string;
}
export interface Section { id: string; title: string; fields: Field[] }
export const get = (model: SettingsModel, path: string): any => path.split('.').reduce((value, key) => value?.[key], model);
export function set(model: SettingsModel, path: string, value: unknown) {
  const keys = path.split('.'); const last = keys.pop()!;
  let target = model; for (const key of keys) target = target[key] ??= {};
  target[last] = value;
}
export const options = (...values: string[]) => values.map(value => ({ value, label: value }));
export const ip = (value: string, kind?: string) => {
  try { const parsed = ipaddr.parse(value); return !value.includes('%') && (!kind || parsed.kind() === kind) && (parsed.kind() !== 'ipv4' || ipaddr.IPv4.isValidFourPartDecimal(value)) } catch { return false }
};
export function domain(value: string) {
  if (!value || value.length > 253 || /^[\d.]+$/.test(value) || /[\s/:@?#%\\]/.test(value)) return false;
  try { return new URL(`https://${value}`).hostname.replace(/\.$/, '').split('.').every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/i.test(label)) } catch { return false }
}
export function network(address: string, prefix: number) {
  try { return `${ipaddr.IPv4.networkAddressFromCIDR(`${address}/${prefix}`).toString()}/${prefix}` } catch { return uiText("Invalid address") }
}
export function randomSecret(bytes = 32) { return btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(bytes)))) }
export function fieldError(field: Field, model: SettingsModel) {
  const value = get(model, field.path);
  if (field.required && (value === '' || value === null || value === undefined)) return uiText("This field is required");
  if (field.type === 'number' && (!Number.isSafeInteger(value) || field.min !== undefined && value < field.min || field.max !== undefined && value > field.max)) return uiText(field.min !== undefined ? field.max !== undefined ? 'Enter an integer from {min} to {max}' : 'Enter an integer from {min}' : field.max !== undefined ? 'Enter an integer up to {max}' : 'Enter an integer', { min: field.min ?? 0, max: field.max ?? 0 });
  return '';
}
export function amneziaDraft(config: SettingsModel): SettingsModel {
  const d = structuredClone(config), routes = String(d.client_route_allowed_ips || '').split(',').map(v => v.trim()).filter(Boolean);
  d.blocked_countries ??= [];
  d.protect_internal ??= false;
  d.prefix = Number(String(d.client_ipv4_cidr).split('/')[1]);
  d.route_mode = d.client_route_mode || (routes.includes('0.0.0.0/0') ? 'all' : 'include');
  d.route_networks = d.route_mode === 'exclude' ? d.client_excluded_routes : routes.filter(v => !v.includes(':') && v !== '0.0.0.0/0').join('\n');
  d.ipv6_mode = routes.includes('::/0') ? 'all' : routes.some(v => v.includes(':')) ? 'include' : 'off';
  d.ipv6_networks = routes.filter(v => v.includes(':') && v !== '::/0').join('\n');
  d.header_protection_key = ''; d.confirm_key_change = false;
  d.timings = { RekeyAfterTime: '120', RekeyTimeout: '5', RejectAfterTime: '180', KeepaliveTimeout: '10', MaxHandshakeAttempts: '18', ...d.timings };
  for (const key of Object.keys(d.timings)) if (!d.timings[key] || d.timings[key] === '0') d.timings[key] = ({ RekeyAfterTime: '120', RekeyTimeout: '5', RejectAfterTime: '180', KeepaliveTimeout: '10', MaxHandshakeAttempts: '18' } as SettingsModel)[key];
  return d;
}
export function amneziaPayload(d: SettingsModel) {
  const keys = ['protect_internal', 'blocked_countries', 'config_version_ms', 'endpoint_host', 'endpoint_port', 'dns', 'server_ipv4', 'prefix', 'mtu', 'persistent_keepalive', 'jc', 'jmin', 'jmax', 's1', 's2', 's3', 's4', 'h1', 'h2', 'h3', 'h4', 'i1', 'i2', 'i3', 'i4', 'i5', 'content_padding_addition', 'timings', 'random_trailers', 'disable_cookies', 'route_mode', 'route_networks', 'ipv6_mode', 'ipv6_networks'];
  const body = Object.fromEntries(keys.map(key => [key, d[key]]));
  if (d.network) body.network = JSON.parse(JSON.stringify(d.network));
  if (d.header_protection_key) body.header_protection_key = d.header_protection_key;
  return body;
}
export function hysteriaDraft(config: SettingsModel): SettingsModel {
  const d = structuredClone(config);
  d.settings.acl_rules = (d.settings.acl_rules || []).join('\n');
  d.settings.masquerade.headers = JSON.stringify(d.settings.masquerade.headers || {}, null, 2);
  return d;
}
export function hysteriaPayload(d: SettingsModel) {
  const settings = JSON.parse(JSON.stringify(d.settings));
  settings.acl_rules = settings.acl_rules.split(/\r?\n/).map((v: string) => v.trim()).filter(Boolean);
  settings.masquerade.headers = JSON.parse(settings.masquerade.headers);
  if (!settings.masquerade.headers || Array.isArray(settings.masquerade.headers) || typeof settings.masquerade.headers !== 'object') throw Error(uiText("HTTP headers must be a JSON object"));
  return { config_version_ms: d.config_version_ms, endpoint_host: d.endpoint_host, endpoint_port: d.endpoint_port, file_set_id: d.file_set_id || null, settings, ...(d.network ? { network: JSON.parse(JSON.stringify(d.network)) } : {}) };
}
