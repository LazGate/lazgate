import { uiText } from '@shared/uiText';
import { domain, get, fieldError, type Field, type Section, type SettingsModel } from './model';
import ipaddr from 'ipaddr.js';

const number = (path: string, label: string, min: number, max: number): Field => ({ path: `settings.${path}`, label, type: 'number', min, max, required: true });
export const masqueSections: Section[] = [
  { id: 'main', title: "General settings", fields: [
    { path: 'endpoint_host', label: "Public address", required: true },
    { path: 'settings.auth_mode', label: "Authentication", type: 'select', required: true, options: [{ value: 'basic', label: "Username and password" }, { value: 'client_cert', label: "Client certificate" }] },
    { path: 'settings.protect_internal', label: "Block access to private and reserved IP addresses", type: 'boolean' },
    { path: 'settings.listeners', label: "Ports", required: true },
  ] },
  { id: 'proxy', title: "Proxy", fields: [
    { path: 'settings.tcp.enabled', label: 'TCP (CONNECT)', type: 'boolean' },
    { ...number('tcp.connect_timeout_secs', "TCP connect timeout, seconds", 1, 300), when: model => model.settings.tcp.enabled },
    { path: 'settings.udp.enabled', label: 'UDP (CONNECT-UDP)', type: 'boolean' },
    { ...number('udp.connect_timeout_secs', "UDP connect timeout, seconds", 1, 300), when: model => model.settings.udp.enabled },
    { path: 'settings.ip.enabled', label: 'IP (CONNECT-IP)', type: 'boolean' },
    { path: 'settings.ip.ipv4_pool', label: "IPv4 subnet", required: true, when: model => model.settings.ip.enabled },
    { path: 'settings.ip.ipv6_pool', label: "IPv6 subnet", required: true, when: model => model.settings.ip.enabled },
    { ...number('ip.mtu', 'MTU', 1280, 65535), when: model => model.settings.ip.enabled },
    { path: 'settings.ip.offload', label: 'Offload', type: 'boolean', when: model => model.settings.ip.enabled },
  ] },
  { id: 'limits', title: "Limits", fields: [
    number('limits.idle_timeout_secs', "Idle timeout, seconds", 1, 86400),
    number('limits.max_connections', "Maximum connections", 1, 1000000),
    number('limits.max_connections_per_ip', "Maximum connections per IP", 1, 1000000),
    number('limits.max_pending_auth_per_ip', "Pending authentications per IP", 1, 1000000),
    number('limits.max_tunnels_per_connection', "Tunnels per connection", 1, 1000000),
  ] },
  { id: 'quic', title: 'QUIC', fields: [
    {path:'settings.quic.cc_algorithm',label:'QUIC congestion control',type:'select',required:true,options:['bbr2','cubic','reno'].map(value=>({value,label:value}))},
    ...([
      ['max_datagram_size',1200,65535],['initial_max_streams_bidi',1,4096],['initial_congestion_window_packets',1,1000000],
      ['initial_max_data',1,1073741824],['initial_max_stream_data',1,268435456],['max_connection_window',1,1073741824],['max_stream_window',1,268435456],
      ['dgram_recv_queue_len',1,4096],['dgram_send_queue_len',1,4096],['udp_recv_buffer_size',0,16777216],['udp_send_buffer_size',0,16777216],
      ['retry_connection_threshold',1,1000000],['retry_token_ttl_secs',1,3600],
    ] as const).map(([name,min,max])=>number(`quic.${name}`,name,min,max)),
    ...['enable_udp_gso','enable_udp_gro','discover_pmtu'].map(name=>({path:`settings.quic.${name}`,label:name,type:'boolean' as const})),
    {path:'settings.quic.retry_mode',label:'QUIC Retry',type:'select',required:true,options:['adaptive','always','off'].map(value=>({value,label:value}))},
  ] },
  { id: 'http2', title: 'HTTP/2', fields: ([
    ['initial_stream_window',1,16777216],['initial_connection_window',1,67108864],['max_concurrent_streams',1,4096],['max_header_list_size',1,1048576],
    ['max_send_buffer_size',1,16777216],['data_frame_budget',1,16777216],['max_datagram_size',1280,65527],
  ] as const).map(([name,min,max])=>number(`http2.${name}`,name,min,max)) },
];

export function masqueErrors(draft: SettingsModel): Record<string, string> {
  const errors: Record<string, string> = {};
  for(const field of masqueSections.flatMap(s=>s.fields)){const error=fieldError(field,draft);if(error)errors[field.path]=error}
  if (!domain(draft.endpoint_host) || !draft.endpoint_host.includes('.')) errors.endpoint_host = uiText("Enter a domain name");
  const listeners = draft.settings.listeners;
  if (!Array.isArray(listeners) || !listeners.length || listeners.length > 16 || listeners.some((l: SettingsModel) => !['http3', 'http2'].includes(l.transport) || !Number.isInteger(l.port) || l.port < 1 || l.port > 65535) || new Set(listeners.map((l: SettingsModel) => `${l.transport}:${l.port}`)).size !== listeners.length) errors['settings.listeners'] = uiText("Specify 1 to 16 distinct HTTP/3 or HTTP/2 listeners.");
  if (!draft.settings.tcp.enabled && !draft.settings.udp.enabled && !draft.settings.ip.enabled) errors['settings.tcp.enabled'] = uiText("Enable at least one proxy type.");
  for(const family of ['ipv4','ipv6']){
    const path=`settings.ip.${family}_pool`;
    try{
      const [address,bits]=ipaddr.parseCIDR(get(draft,path));
      const range=address.range();
      if(address.kind()!==family || !['private','uniqueLocal'].includes(range) || bits>(family==='ipv4'?30:120))throw Error();
      const bytes=address.toByteArray();
      if(bytes.some((v,n)=>n*8>=bits?v!==0:n*8+8>bits?(v & ((1 << (8-bits%8))-1))!==0:false))throw Error();
    }catch{errors[path]=uiText("Enter a private subnet using its network address, with room for client addresses.")}
  }
  if(draft.settings.quic.initial_max_data>draft.settings.quic.max_connection_window)errors['settings.quic.initial_max_data']=uiText("The initial window must not exceed the maximum window.");
  if(draft.settings.quic.initial_max_stream_data>draft.settings.quic.max_stream_window)errors['settings.quic.initial_max_stream_data']=uiText("The initial window must not exceed the maximum window.");
  if(draft.settings.ip.enabled && listeners?.some((l:SettingsModel)=>l.transport==='http3') && draft.settings.quic.max_datagram_size<draft.settings.ip.mtu+48)errors['settings.quic.max_datagram_size']=uiText("The datagram size must accommodate the tunnel MTU and protocol overhead.");
  if(draft.settings.ip.enabled && listeners?.some((l:SettingsModel)=>l.transport==='http2') && draft.settings.http2.max_datagram_size<draft.settings.ip.mtu)errors['settings.http2.max_datagram_size']=uiText("The datagram size must accommodate the tunnel MTU and protocol overhead.");
  return errors;
}
