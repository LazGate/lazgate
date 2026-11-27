import { beforeEach as selectTestLocale } from 'vitest';
import { uiLanguage as testLanguage } from '@shared/uiText';
selectTestLocale(() => { testLanguage.value = 'ru' });
import { describe, expect, it } from 'vitest';
import { clientProfilesChanged, settingsChanges } from './review';

describe('settings review', () => {
  it('warns for Hysteria endpoint and effective obfuscation, not server-only settings', () => {
    const before = { endpoint_host: 'vpn.example', endpoint_port: 443, settings: { obfs: { type: 'off', password: '' }, quic: { maxIdleTimeout: '30s' } } };
    expect(clientProfilesChanged(false, before, { ...before, endpoint_port: 8443 })).toBe(true);
    expect(clientProfilesChanged(false, before, { ...before, settings: { obfs: { type: 'salamander', password: '' } } })).toBe(true);
    expect(clientProfilesChanged(false, before, { ...before, settings: { ...before.settings, quic: { maxIdleTimeout: '60s' }, obfs: { type: 'off', password: 'unused' } } })).toBe(false);
    const protectedConfig = { ...before, settings: { obfs: { type: 'salamander', password: '' } } };
    expect(clientProfilesChanged(false, protectedConfig, { ...protectedConfig, settings: { obfs: { type: 'salamander', password: 'new' } } })).toBe(true);
  });

  it('warns for Amnezia client settings and ignores server network and inactive route fields', () => {
    const before = { endpoint_host: 'vpn.example', endpoint_port: 51820, dns: '1.1.1.1, 1.0.0.1', route_mode: 'all', ipv6_mode: 'off', server_ipv4: '10.8.1.1', prefix: 24 };
    expect(clientProfilesChanged(true, before, { ...before, server_ipv4: '10.8.1.2', prefix: 23, route_networks: '10.0.0.0/8', dns: '1.1.1.1,1.0.0.1' })).toBe(false);
    for (const change of [{ dns: '9.9.9.9' }, { header_protection_key: 'new' }, { s1: 32 }, { route_mode: 'include', route_networks: '10.0.0.0/8' }]) {
      expect(clientProfilesChanged(true, before, { ...before, ...change })).toBe(true);
    }
  });
  it('shows only changed settings, including nested values', () => {
    expect(settingsChanges(
      { config_version_ms: 1, endpoint_port: 443, settings: { protect_internal: true, quic: { maxIdleTimeout: '30s' } } },
      { config_version_ms: 2, endpoint_port: 443, settings: { protect_internal: true, quic: { maxIdleTimeout: '45s' } } },
    )).toEqual([{ path: 'settings.quic.maxIdleTimeout', before: '30s', after: '45s' }]);
  });

  it('does not expose key, password or header values', () => {
    const changes = settingsChanges(
      { settings: { obfs: { password: 'old-secret' }, masquerade: { headers: { Authorization: 'old-auth' } } } },
      { header_protection_key: 'new-key', settings: { obfs: { password: 'new-secret' }, masquerade: { headers: { Authorization: 'new-auth' } } } },
    );
    expect(changes).toHaveLength(3);
    expect(changes.map(change => change.after)).toEqual(['Изменено', 'Изменено', 'Изменено']);
    expect(JSON.stringify(changes)).not.toMatch(/old-secret|new-secret|old-auth|new-auth|new-key/);
  });
});
