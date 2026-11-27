import { message } from '@shared/uiText';
import { uiText } from '@shared/uiText';
import type { SettingsModel } from './model';

export type Change = { path: string; before: string; after: string };

const amneziaClientFields = [
  'endpoint_host', 'endpoint_port', 'dns', 'mtu', 'persistent_keepalive',
  'jc', 'jmin', 'jmax', 's1', 's2', 's3', 's4', 'h1', 'h2', 'h3', 'h4',
  'i1', 'i2', 'i3', 'i4', 'i5', 'header_protection_key', 'content_padding_addition',
  'timings', 'random_trailers', 'disable_cookies',
];

function list(value: string | undefined) {
  return (value || '').split(/[\s,]+/).filter(Boolean);
}

export function clientProfilesChanged(awg: boolean, before: SettingsModel, after: SettingsModel) {
  if (before.endpoint_host !== after.endpoint_host || before.endpoint_port !== after.endpoint_port) return true;
  if (!awg) {
    const previous = before.settings.obfs, next = after.settings.obfs;
    return previous.type !== next.type || (next.type !== 'off' && Boolean(next.password) && previous.password !== next.password);
  }
  const profile = (settings: SettingsModel) => ({
    outgoing_ipv6: settings.network?.outgoing_ipv6,
    ...Object.fromEntries(amneziaClientFields.map(key => [key, settings[key]])),
    dns: list(settings.dns),
    route_mode: settings.route_mode,
    route_networks: settings.route_mode === 'all' ? [] : [...new Set(list(settings.route_networks))].sort(),
    ipv6_mode: settings.ipv6_mode,
    ipv6_networks: settings.ipv6_mode === 'include' ? [...new Set(list(settings.ipv6_networks))].sort() : [],
  });
  return settingsChanges(profile(before), profile(after)).length > 0;
}

export function settingsChanges(before: unknown, after: unknown, path = ''): Change[] {
  if (Object.is(before, after) || path === 'config_version_ms') return [];
  if (/(?:password|private_?key|secret|token|header_protection_key|\.headers$)/i.test(path)) {
    if (JSON.stringify(before) === JSON.stringify(after)) return [];
    return [{ path, get before() { return uiText(before ? message("Set", "value") : "Hidden") }, get after() { return uiText(after ? "Changed" : message("Deleted", "record")) } }];
  }
  if (typeof before === 'object' && before !== null || typeof after === 'object' && after !== null) {
    const left = (before ?? {}) as Record<string, unknown>, right = (after ?? {}) as Record<string, unknown>;
    return [...new Set([...Object.keys(left), ...Object.keys(right)])].flatMap(key =>
      settingsChanges(left[key], right[key], path ? `${path}.${key}` : key));
  }
  const display = (value: unknown) => {
    if(path==='network.outgoing_ipv6')return uiText(({on:"Yes",off:"No",auto:"Automatic"} as Record<string,string>)[String(value)]||message("Not set", "value"));
    if(path==='network.ddns.ip_mode')return ({dual:"IPv4 and IPv6",v4:'IPv4',v6:'IPv6'} as Record<string,string>)[String(value)]||uiText(message("Not set", "value"));
    if(path.startsWith('network.ddns.')&&value==='auto')return uiText("Automatic");
    return value == null || value === '' ? uiText(message("Not set", "value")) : typeof value === 'boolean' ? uiText(value ? "Yes" : "No") : String(value);
  };
  return [{ path, get before() { return display(before) }, get after() { return display(after) } }];
}
