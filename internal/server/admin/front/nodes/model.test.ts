import { describe, expect, it } from 'vitest';
import { runtimeActions, runtimeTone } from './model';

describe('node page', () => {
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
