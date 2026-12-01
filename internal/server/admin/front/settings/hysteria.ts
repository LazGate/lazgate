import { uiText } from '@shared/uiText';
import { domain, get, options, type Field, type Section, type SettingsModel } from './model';
import { durationSeconds as duration } from './quantity';
import { hysteriaHelp } from './hysteriaHelp';
const f = (path: string, label: string, type?: Field['type'], extra: Partial<Field> = {}): Field => ({
  path: `settings.${path}`, label, type, required: type !== 'boolean',
  description: hysteriaHelp[path.replace(/^outbounds\.\d+\./, 'outbounds.')], ...extra,
});
const check = (path: string, value: unknown) => (d: SettingsModel) => get(d, `settings.${path}`) === value;
const notOff = (d: SettingsModel) => d.settings.masquerade.type !== 'off';
const manualWeb = (d: SettingsModel) => notOff(d) && d.settings.masquerade.web_mode === 'manual';
export const hysteriaSpeedFields = {
  test: [f('speedTest', "Built-in speed test", 'boolean')],
  algorithm: [
    f('congestion.type', "Algorithm", 'select', { options: options('bbr', 'reno') }),
    f('congestion.bbrProfile', "BBR profile", 'select', { options: options('standard', 'conservative', 'aggressive'), when: check('congestion.type', 'bbr') }),
  ],
  brutal: [
    f('bandwidth.up', "Download limit per client", 'bandwidth'),
    f('bandwidth.down', "Upload limit per client", 'bandwidth'),
    f('bandwidth.disableLossCompensation', "Disable loss compensation", 'boolean'),
  ],
};
export const hysteriaSections: Section[] = [
  { id: 'main', title: "General settings", fields: [{ path: 'endpoint_host', label: "Server domain name", description: hysteriaHelp.endpoint_host, required: true }, { path: 'endpoint_port', label: "Public UDP port", description: hysteriaHelp.endpoint_port, type: 'number', min: 1, max: 65535, required: true }, f('protect_internal', "Block access to private and reserved IP addresses", 'boolean')] },
  { id: 'obfs', title: "Obfuscation", fields: [f('obfs.type', "Obfuscation type", 'select', { options: [{ value: 'off', label: "Off" }, { value: 'salamander', label: 'Salamander' }, { value: 'gecko', label: "Gecko (experimental)" }] }), f('obfs.password', "Password (leave blank to keep current)", 'password', { required: false, when: d => d.settings.obfs.type !== 'off' }), f('obfs.minPacketSize', "Minimum packet size, bytes", 'number', { min: 1, max: 2048, when: check('obfs.type', 'gecko') }), f('obfs.maxPacketSize', "Maximum packet size, bytes", 'number', { min: 1, max: 2048, when: check('obfs.type', 'gecko') })] },
  { id: 'masquerade', title: "Masquerade", fields: [
    f('masquerade.type', "Mode", 'select', { options: [{ value: 'off', label: "Off" }, { value: 'proxy', label: "Proxy" }, { value: 'file', label: "Files" }, { value: 'string', label: "Text response" }] }),
    f('masquerade.url', "Masquerade website", undefined, { when: check('masquerade.type', 'proxy'), required: true, wide: true }),
    f('masquerade.web_mode', 'HTTP/HTTPS', 'select', { when: notOff, wide: true, options: [{ value: 'auto', label: "Automatic" }, { value: 'http3', label: "HTTP/3 only" }, { value: 'manual', label: "Manual" }] }),
    f('masquerade.listenHTTP', "HTTP listen address", undefined, { when: manualWeb, required: false }), f('masquerade.listenHTTPS', "HTTPS listen address", undefined, { when: manualWeb }), f('masquerade.forceHTTPS', "Redirect HTTP to HTTPS", 'boolean', { when: manualWeb, wide: true }),
    ...[['rewriteHost', "Rewrite Host"], ['insecure', "Do not verify website certificate"], ['xForwarded', "Forward X-Forwarded headers"]].map(([key, label]) => f(`masquerade.${key}`, label!, 'boolean', { when: check('masquerade.type', 'proxy') })),
    f('masquerade.content', "Response content", 'textarea', { when: check('masquerade.type', 'string') }),
    f('masquerade.statusCode', "HTTP status code", 'number', { min: 200, max: 599, when: check('masquerade.type', 'string') }),
    f('masquerade.headers', "HTTP headers (JSON)", 'textarea', { when: check('masquerade.type', 'string') }),
  ] },
  { id: 'speed', title: "Speed", fields: [...hysteriaSpeedFields.test, ...hysteriaSpeedFields.algorithm, ...hysteriaSpeedFields.brutal] },
  { id: 'quic', title: 'QUIC', fields: [
    ...[['initStreamReceiveWindow', "Initial stream receive window, bytes"], ['maxStreamReceiveWindow', "Maximum stream receive window, bytes"], ['initConnReceiveWindow', "Initial connection receive window, bytes"], ['maxConnReceiveWindow', "Maximum connection receive window, bytes"]].map(([key, label]) => f(`quic.${key}`, label!, 'number', { min: 16384, required: true })),
    f('quic.maxIdleTimeout', "Idle timeout", 'duration', { required: true }), f('quic.maxIncomingStreams', "Maximum streams", 'number', { min: 8, required: true }), f('quic.disablePathMTUDiscovery', "Disable MTU discovery", 'boolean'), f('quic.disableStatelessReset', "Do not notify the client of a lost QUIC connection", 'boolean', { description: "If the server no longer recognizes an old connection, for example after a restart, it can send a reset signal to the client. The client then closes the old connection immediately. When checked, the server does not send this signal, and the client may have to wait for a timeout before reconnecting." }),
  ] },
  { id: 'dns', title: 'DNS', fields: [f('resolver.type', "DNS resolver", 'select', { options: options('system', 'udp', 'tcp', 'tls', 'https') }), ...[['addr', "Address:port"], ['timeout', "DNS timeout"], ['sni', 'SNI']].map(([key, label]) => f(`resolver.${key}`, label!, key === 'timeout' ? 'duration' : undefined, { required: key !== 'sni', when: d => d.settings.resolver.type !== 'system' })), f('resolver.insecure', "Do not verify DNS certificate", 'boolean', { when: d => d.settings.resolver.type !== 'system' })] },
  { id: 'udp', title: "UDP and domains", fields: [f('disableUDP', "Disable UDP forwarding", 'boolean'), f('udpIdleTimeout', "UDP session timeout", 'duration', { required: true, when: check('disableUDP', false) }), f('sniff.enable', "Detect destination domain (sniffing)", 'boolean'), f('sniff.rewriteDomain', "Override request domain", 'boolean', { when: check('sniff.enable', true) }), ...[['timeout', "Domain detection timeout"], ['tcpPorts', "TCP ports"], ['udpPorts', "UDP ports"]].map(([key, label]) => f(`sniff.${key}`, label!, key === 'timeout' ? 'duration' : 'ports', { when: check('sniff.enable', true) }))] },
  { id: 'routing', title: "Routing", fields: [f('acl_rules', "Additional ACL rules", 'textarea', { required: false })] },
];
export function outboundFields(index: number): Field[] {
  const p = `outbounds.${index}`;
  return [f(`${p}.name`, "Outbound name", undefined, { required: true }), f(`${p}.type`, "Type", 'select', { options: options('direct', 'socks5', 'http') }),
    f(`${p}.mode`, "IP mode", 'select', { options: options('auto', '4', '6', '46', '64'), when: check(`${p}.type`, 'direct') }),
    ...[['bindIPv4', "Source IPv4"], ['bindIPv6', "Source IPv6"], ['bindDevice', "Network interface"]].map(([key, label]) => f(`${p}.${key}`, label!, undefined, { required: false, when: check(`${p}.type`, 'direct') })),
    f(`${p}.fastOpen`, 'TCP Fast Open', 'boolean', { when: check(`${p}.type`, 'direct') }),
    ...[['addr', "Address:port"], ['username', "User"], ['password', "Password (leave blank to keep)"]].map(([key, label]) => f(`${p}.${key}`, label!, key === 'password' ? 'password' : undefined, { required: key === 'addr', when: check(`${p}.type`, 'socks5') })),
    f(`${p}.url`, "Proxy URL", undefined, { when: check(`${p}.type`, 'http') }), f(`${p}.insecure`, "Do not verify proxy certificate", 'boolean', { when: check(`${p}.type`, 'http') })];
}
const hostPort = (s: string) => { const m = /^(?:\[[0-9a-f:]+\]|[^:/\s]+)?:(\d+)$/i.exec(s); return m && Number(m[1]) > 0 && Number(m[1]) <= 65535 };
const httpURL = (s: string) => { try { return ['https:', 'http:'].includes(new URL(s).protocol) } catch { return false } };
export function hysteriaErrors(d: SettingsModel): Record<string, string> {
  const e: Record<string, string> = {}, c = d.settings, add = (path: string, text: string) => { e[`settings.${path}`] = text };
  if (!domain(d.endpoint_host)) e.endpoint_host = uiText("Specify a valid domain");
  if (c.obfs.type !== 'off' && !d.obfs_password_set && new TextEncoder().encode(c.obfs.password).length < 4 || c.obfs.password && new TextEncoder().encode(c.obfs.password).length < 4) add('obfs.password', uiText("The password must contain at least 4 bytes"));
  if (c.obfs.type === 'gecko' && c.obfs.maxPacketSize < c.obfs.minPacketSize) add('obfs.maxPacketSize', uiText("The maximum must be greater than or equal to the minimum"));
  for (const [a, b] of [['initStreamReceiveWindow', 'maxStreamReceiveWindow'], ['initConnReceiveWindow', 'maxConnReceiveWindow']]) if (c.quic[b!] < c.quic[a!]) add(`quic.${b}`, uiText("The maximum must be greater than or equal to the initial window"));
  const idle = duration(c.quic.maxIdleTimeout); if (!(idle >= 4 && idle <= 120)) add('quic.maxIdleTimeout', uiText("The timeout must be between 4 and 120 seconds"));
  for (const path of ['udpIdleTimeout', 'resolver.timeout', 'sniff.timeout']) if (!(duration(get(c, path)) > 0)) add(path, uiText("Specify a positive duration"));
  for (const key of ['up', 'down']) if (!/^(0|\d+\s*(bps|b|kbps|kb|k|mbps|mb|m|gbps|gb|g|tbps|tb|t))$/i.test(c.bandwidth[key])) add(`bandwidth.${key}`, uiText("Enter a whole-number speed and select a unit"));
  if (c.resolver.type !== 'system' && !hostPort(c.resolver.addr)) add('resolver.addr', uiText("Enter address:port"));
  if (c.sniff.enable) for (const key of ['tcpPorts', 'udpPorts']) if (c.sniff[key] !== 'all' && c.sniff[key].split(',').some((s: string) => { const p = s.trim().split('-').map(Number); return p.length > 2 || p.some(n => !Number.isInteger(n) || n < 1 || n > 65535) || p.length === 2 && p[1]! < p[0]! })) add(`sniff.${key}`, uiText("Ports: all, 443 or 8000-9000"));
  const m = c.masquerade;
  if (m.type === 'proxy' && !httpURL(m.url)) add('masquerade.url', uiText("Enter an HTTP/HTTPS URL"));
  if (m.type !== 'off' && !['auto', 'http3', 'manual'].includes(m.web_mode)) add('masquerade.web_mode', uiText("Select an HTTP/HTTPS configuration mode"));
  if (m.type !== 'off' && m.web_mode === 'manual') {
    for (const key of ['listenHTTP', 'listenHTTPS']) if (m[key] && !hostPort(m[key])) add(`masquerade.${key}`, uiText("Enter address:port"));
    if (m.listenHTTP && !m.listenHTTPS) add('masquerade.listenHTTPS', uiText("HTTP masquerade also requires an HTTPS listen address"));
    if (m.forceHTTPS && (!m.listenHTTP || !m.listenHTTPS)) add('masquerade.forceHTTPS', uiText("Redirects require both HTTP and HTTPS addresses"));
  }
  try { const h = JSON.parse(m.headers); if (!h || Array.isArray(h) || typeof h !== 'object' || Object.entries(h).some(([k, v]) => typeof v !== 'string' || !k || /[\r\n]/.test(k + v))) throw Error() } catch { add('masquerade.headers', uiText("A JSON object of string-valued HTTP headers is required")) }
  if (m.type === 'file' && (!m.dir.startsWith('/') || d.file_set_id && !d.file_set?.files?.some((v: SettingsModel) => v.path === 'index.html'))) add('masquerade.dir', uiText("The file set must contain index.html at its root (/index.html)"));
  const names = new Set();
  c.outbounds.forEach((o: SettingsModel, i: number) => { if (!o.name || names.has(o.name)) add(`outbounds.${i}.name`, uiText("Outbound names must be nonempty and unique")); names.add(o.name); if (o.type === 'direct' && o.bindDevice && (o.bindIPv4 || o.bindIPv6)) add(`outbounds.${i}.bindDevice`, uiText("Choose either an IP address or an interface to bind to")); if (o.type === 'socks5' && !hostPort(o.addr)) add(`outbounds.${i}.addr`, uiText("Enter address:port")); if (o.type === 'http' && !httpURL(o.url)) add(`outbounds.${i}.url`, uiText("Enter an HTTP/HTTPS URL")) });
  return e;
}
