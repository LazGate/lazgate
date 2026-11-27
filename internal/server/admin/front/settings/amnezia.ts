import { uiText, uiLanguage } from '@shared/uiText';
import { domain, ip, type Section, type SettingsModel } from './model';
const ipv6Allowed=(d:SettingsModel)=>d.network ? d.network.outgoing_ipv6!=='off' : d.outgoing_ipv6!=='off'&&d.outgoing_ipv6!==false;

export const amneziaObfuscationGroups: Partial<Record<string, string>> = {
  jc: "Junk packets (J)",
  s1: "Packet padding (S)",
  h1: "Packet headers (H)",
  content_padding_addition: "Data packet padding",
  i1: "Signatures (I)",
};

const fieldHelp: Partial<Record<string, string>> = {
  endpoint_host: "The IP address or domain clients use to find the VPN server. For example, vpn.example.com must point to the server's public IP. Do not include a scheme, port or path.",
  endpoint_port: "The UDP port clients connect to. For example, 51820 means connecting to vpn.example.com:51820. Allow inbound UDP on this port.",
  dns: "IPv4 DNS server addresses in the client configuration. For example, 1.1.1.1 and 1.0.0.1. If the list is empty, {serviceName} uses this pair.",
  jc: "The number of junk packets before the handshake. For example, 4 sends four packets without useful data. Jmin and Jmax set their size.",
  jmin: "The minimum junk packet size in bytes. For example, 40 ensures each packet is at least 40 bytes long.",
  jmax: "The maximum junk packet size in bytes. For example, with Jmin = 40 and Jmax = 70, each packet size is chosen between 40 and 70 bytes.",
  s1: "Padding before a handshake request. For example, 32 adds 32 bytes before the message. Header protection requires at least 12 bytes.",
  s2: "Padding before a handshake response. For example, 48 adds 48 bytes before the message. Header protection requires at least 12 bytes.",
  s3: "Padding before a Cookie Reply. For example, 16 adds 16 bytes before the response, if sent. Header protection requires at least 12 bytes.",
  s4: "Padding before a data packet. For example, 16 adds 16 bytes before the packet. Header protection requires at least 12 bytes.",
  content_padding_addition: "Changes data packet sizes. For example, 32-128 adds a random number of bytes from this range, as allowed by the MTU. Off disables additional padding.",
  'timings.RekeyAfterTime': "When to initiate a session key change during data exchange. For example, 120 sets a threshold of 120 seconds, while 110-130 sets a range. Off uses standard WireGuard behavior.",
  'timings.RekeyTimeout': "How long to wait for a response before retrying the handshake. For example, 5 sets a five-second retry interval. Off uses standard WireGuard behavior.",
  'timings.RejectAfterTime': "The key age after which packets from the old session are no longer accepted. For example, 180 sets a threshold of 180 seconds. Off uses standard WireGuard behavior.",
  'timings.KeepaliveTimeout': "How long to wait after receiving data before sending a keepalive response when there is no outbound traffic. For example, 10 sets a ten-second wait. Off uses standard WireGuard behavior.",
  'timings.MaxHandshakeAttempts': "The limit on unanswered handshake retries. For example, 18 sets a fixed limit, while 15-20 sets a range. Off uses standard WireGuard behavior.",
  random_trailers: "Changes packet lengths by appending padding. When enabled, two handshake messages of the same type may have different lengths. Data packets are padded with zeros.",
  disable_cookies: "Disables cookie replies and handshake flood protection (DisableCookies). This reduces recognisable responses to probing, but makes the server more vulnerable to excessive handshake requests.",
  server_ipv4: "The VPN server's internal IPv4 address. For example, 10.8.1.1 with a /24 prefix belongs to 10.8.1.0/24. This is not a public address.",
  prefix: "The internal IPv4 network size for server and client addresses. For example, /24 with 10.8.1.1 gives the network 10.8.1.0/24. It must not overlap existing networks.",
  mtu: "The maximum IP packet size on the client's VPN interface. For example, 1376 limits the inner packet to 1376 bytes; outer tunnel headers are added separately.",
  persistent_keepalive: "The client periodically sends empty packets when idle so NAT or a firewall does not forget the connection. For example, 25 means every 25 seconds, while 0 disables periodic sending.",
  route_mode: "Which IPv4 destinations to route through the VPN. For example, \"Only specified networks\" with 10.20.0.0/16 routes that network through the tunnel and leaves other IPv4 traffic outside the VPN.",
  route_networks: "Networks for the selected IPv4 mode. For example, 192.168.1.0/24 in \"All except specified networks\" mode leaves that local network outside the tunnel.",
  ipv6_mode: "Which IPv6 destinations to route through the VPN. For example, \"Do not route through VPN\" adds no IPv6 tunnel routes but does not itself block IPv6.",
  ipv6_networks: "Networks for \"Only specified networks\" mode. For example, fd42:1234::/48 routes only that IPv6 address range through the VPN.",
};

const sections: Section[] = [
  { id: 'main', title: "General settings", fields: [{ path: 'endpoint_host', label: "Public address", required: true }, { path: 'endpoint_port', label: "Public UDP port", type: 'number', min: 1, max: 65535, required: true }, { path: 'dns', label: "Client DNS", type: 'ipv4-list' }, { path: 'protect_internal', label: "Block access to private and reserved IP addresses", type: 'boolean', description: "Blocks VPN access to private networks, loopback, provider service addresses and other clients on the internal VPN network. DNS in a private network will also be blocked." }] },
  { id: 'protocol', title: "Obfuscation", fields: [
    ...['jc', 'jmin', 'jmax', 's1', 's2', 's3', 's4'].map(path => ({ path, label: `${path[0].toUpperCase() + path.slice(1)}, ${path === 'jc' ? "packets" : "bytes"}`, type: 'number' as const, required: true, min: 0, max: 65535 })),
    ...["handshake request", "handshake response", "Cookie Reply", "data packet"].map((kind, index) => ({ path: `h${index + 1}`, label: `H${index + 1}`, get description() { return uiText("Numeric identifier for the {kind}, with no unit. With header protection enabled, Amnezia recommends keeping H1–H4 at 1, 2, 3, 4 respectively; the default for this field is {code}. Custom H1–H4 ranges must not overlap.", { kind: uiText(kind), code: index + 1 }) }, type: 'number-range' as const, min: 0, max: 4294967295, required: true })),
    { path: 'content_padding_addition', label: "Additional packet padding, bytes", type: 'number-range', min: 0, max: 65535, offValue: '(off)' },
    ...['i1', 'i2', 'i3', 'i4', 'i5'].map(path => ({ path, label: path.toUpperCase(), description: "Templates for five additional packets before the handshake." })),
  ] },
  { id: 'advanced', title: "Advanced settings", fields: [
    ...Object.entries({
      RekeyAfterTime: "Session key renewal interval, sec.",
      RekeyTimeout: "Handshake retry interval, sec.",
      RejectAfterTime: "Key lifetime, sec.",
      KeepaliveTimeout: "Keepalive response delay, sec.",
      MaxHandshakeAttempts: "Maximum handshake attempts",
    }).map(([name, label]) => ({ path: `timings.${name}`, label, type: 'number-range' as const, min: 0, max: 65535, offValue: '(off)', required: true })),
    { path: 'random_trailers', label: "Append random bytes to packets", type: 'boolean' }, { path: 'disable_cookies', label: "Do not send Cookie Reply messages", type: 'boolean' },
  ] },
  { id: 'network', title: "Network", fields: [{ path: 'server_ipv4', label: "Server address in VPN", type: 'ipv4', required: true }, { path: 'prefix', label: "Subnet prefix", type: 'select', required: true, options: Array.from({ length: 15 }, (_, n) => ({ value: n + 16, label: `/${n + 16}` })) }, { path: 'mtu', label: "Client MTU", type: 'number', required: true, min: 68, max: 65535 }, { path: 'persistent_keepalive', label: "Keepalive interval, sec.", type: 'number', required: true, min: 0, max: 65535 }] },
  { id: 'routes', title: "Client routes", fields: [
    { path: 'route_mode', label: 'IPv4', type: 'select', required: true, options: [{ value: 'all', label: "All traffic through VPN" }, { value: 'include', label: "Only specified networks" }, { value: 'exclude', label: "All except specified networks" }] },
    { path: 'route_networks', label: "IPv4 networks (CIDR)", type: 'textarea', required: true, when: d => d.route_mode !== 'all' },
    { path: 'ipv6_mode', label: 'IPv6', type: 'select', required: true, when: ipv6Allowed, options: [{ value: 'off', label: "Do not route through VPN" }, { value: 'all', label: "All traffic through VPN" }, { value: 'include', label: "Only specified networks" }] },
    { path: 'ipv6_networks', label: "IPv6 networks (CIDR)", type: 'textarea', required: true, when: d => ipv6Allowed(d) && d.ipv6_mode === 'include' },
  ] },
];
export const amneziaSections: Section[] = sections.map(section => ({
  ...section,
  fields: section.fields.map(field => ({ ...field, description: fieldHelp[field.path] ?? field.description })),
}));
export function cpsError(value: string) {
  if (!value) return '';
  if (/[\r\n\x00]/.test(value)) return uiText("CPS must be written on a single line");
  let end = 0, size = 0;
  for (const match of value.matchAll(/<b 0x([0-9a-fA-F]+)>|<(r|rc|rd) (\d+)>|<t>/g)) {
    if (value.slice(end, match.index).trim()) return uiText("Allowed tags: <b 0x…>, <r N>, <rc N>, <rd N>, <t>");
    if (match[1]) { if (match[1].length % 2) return uiText("The hex string must contain an even number of characters"); size += match[1].length / 2 }
    else if (match[2]) { const n = Number(match[3]); if (!Number.isSafeInteger(n) || n < 1) return uiText("The random data size must be positive"); size += n }
    else size += 4;
    end = match.index! + match[0].length;
  }
  return !end || value.slice(end).trim() ? uiText("Invalid CPS string") : size > 65507 ? uiText("The UDP packet must not exceed 65507 bytes") : '';
}
export function amneziaErrors(d: SettingsModel): Record<string, string> {
  const errors: Record<string, string> = {};
  if (!ip(d.endpoint_host) && !domain(d.endpoint_host)) errors.endpoint_host = uiText("Enter an IP address or domain without a scheme, port or path");
  if (d.dns && String(d.dns).split(/[,\s]+/).filter(Boolean).some(v => !ip(v, 'ipv4'))) errors.dns = uiText("Specify IPv4 DNS addresses");
  if (d.jmin > d.jmax) errors.jmax = uiText("Jmax must be greater than or equal to Jmin");
  if (!ip(d.server_ipv4, 'ipv4')) errors.server_ipv4 = uiText("Enter an IPv4 address");
  else { const n = d.server_ipv4.split('.').reduce((n: number, b: string) => n * 256 + Number(b), 0), block = 2 ** (32 - d.prefix); if (n % block === 0 || n % block === block - 1) errors.server_ipv4 = uiText("The network or broadcast address cannot be used") }
  const range = (s: string, max: number) => { const m = /^(\d+)(?:-(\d+))?$/.exec(s); return m && Number(m[1]) <= Number(m[2] ?? m[1]) && Number(m[2] ?? m[1]) <= max ? [Number(m[1]), Number(m[2] ?? m[1])] : null };
  const headers = ['h1', 'h2', 'h3', 'h4'].map(key => ({ key, value: range(String(d[key] || '0'), 4294967295) }));
  for (const a of headers) { if (!a.value) errors[a.key] = uiText("A number or range from 0 to 4294967295"); else for (const b of headers) if (a !== b && b.value && a.value[0]! <= b.value[1]! && b.value[0]! <= a.value[1]!) errors[a.key] = uiText("H1–H4 ranges must not overlap") }
  if (d.header_protection_key_set || d.header_protection_key) for (const key of ['s1', 's2', 's3', 's4']) if (d[key] < 12) errors[key] = uiText("HeaderProtectionKey requires a minimum of 12");
  if (d.content_padding_addition && d.content_padding_addition !== '(off)' && !range(d.content_padding_addition, 65535)) errors.content_padding_addition = uiText("A number or range from 0 to 65535, or (off)");
  for (const [key, value] of Object.entries(d.timings)) if (value !== '(off)' && !range(String(value), 65535)) errors[`timings.${key}`] = uiText("A number or range from 0 to 65535, or (off)");
  for (let i = 1; i <= 5; i++) { const message = cpsError(d[`i${i}`] || ''); if (message) errors[`i${i}`] = message }
  for (const [key, enabled, kind] of [['route_networks', d.route_mode !== 'all', 'ipv4'], ['ipv6_networks', ipv6Allowed(d) && d.ipv6_mode === 'include', 'ipv6']] as const) {
    if (!enabled) continue;
    const values = String(d[key] || '').split(/[,\s]+/).filter(Boolean);
    if (!values.length) errors[key] = uiText("Specify at least one CIDR network");
    for (const value of values) { const parts = value.split('/'); const max = kind === 'ipv4' ? 32 : 128; if (parts.length !== 2 || !ip(parts[0]!, kind) || !/^\d+$/.test(parts[1]!) || Number(parts[1]) > max) errors[key] = uiText('Invalid network: {value}', { value }) }
  }
  return errors;
}
