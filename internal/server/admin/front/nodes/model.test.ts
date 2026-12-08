import { describe, expect, it } from 'vitest';
import { publicIPs, runtimeActions, runtimeTone } from './model';

describe('node page', () => {
  it('joins public IPs in IPv4 and IPv6 order and skips missing values', () => {
    const node = { id: 'node', name: 'VPN', type: 'native_amneziawg', status: 'active' };
    const public_ipv4 = '8.8.8.8', public_ipv6 = '2001:4860:4860::8888';
    expect(publicIPs({ ...node, public_ipv4, public_ipv6 })).toBe(`${public_ipv4} / ${public_ipv6}`);
    expect(publicIPs({ ...node, public_ipv4 })).toBe(public_ipv4);
    expect(publicIPs({ ...node, public_ipv6 })).toBe(public_ipv6);
    expect(publicIPs(node)).toBe('');
  });
  it('uses protocol-specific commands, not Hysteria commands for unknown node types', () => {
    expect(runtimeActions('native_amneziawg')).toEqual({ logs: 'CollectLogs', restart: 'RestartVPN' });
    expect(runtimeActions('native_hysteria')).toEqual({ logs: 'CollectLogs', dump: 'DumpStreams', restart: 'RestartVPN' });
    expect(runtimeActions('unknown')).toEqual({});
  });
  it('distinguishes a stopped or missing runtime from a healthy one', () => {
    expect(runtimeTone('running')).toBe('good');
    expect(runtimeTone('offline')).toBe('danger');
    expect(runtimeTone('degraded')).toBe('warning');
    expect(runtimeTone()).toBe('warning');
  });
});
