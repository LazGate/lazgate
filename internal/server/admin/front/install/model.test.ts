import { describe, expect, it } from 'vitest';
import { automaticDomain, defaults, identityErrors, installPayload, parseIP } from './model';

describe('installation forms', () => {
  it('accepts only literal IPs and derives the temporary domain', () => {
    for (const value of ['host.test', '1.2.3', '1.2.3.4:22', '[::1]', 'fe80::1%eth0', '0x7f000001']) expect(parseIP(value)).toBeUndefined();
    expect(automaticDomain('104.128.142.63')).toBe('h2.104-128-142-63.sslip.io');
    expect(parseIP('::ffff:104.128.142.63')?.toString()).toBe('104.128.142.63');
    expect(automaticDomain('2001:db8::1')).toBe('');
    expect(identityErrors({ node_name: 'test_name-1', region: '', ssh_host: '104.128.142.63', ssh_port: 22, bootstrap_user: 'root', bootstrap_password: 'secret' })).toEqual({});
  });
  it('creates an allowlisted install payload, not an editor snapshot', () => {
    const draft = defaults('amnezia', {}); draft.endpoint_host = 'vpn.example.com'; draft.node_id = 'private';
    const body = installPayload('amnezia', { node_name: 'node', region: 'FI', ssh_host: '1.2.3.4', ssh_port: 22, bootstrap_user: 'root', bootstrap_password: 'bootstrap' }, draft, true);
    expect(body).toMatchObject({ allow_package_upgrade: true, settings: { endpoint_host: 'vpn.example.com', prefix: 24, timings: { RekeyAfterTime: '120' } } });
    expect(body).not.toHaveProperty('settings.node_id');
    expect(body).toHaveProperty('settings.protect_internal', true);
    expect(body).not.toHaveProperty('settings.header_protection_key');
    expect(body).toHaveProperty('outgoing_ipv6', 'auto');
    draft.outgoing_ipv6 = 'on';
    expect(installPayload('amnezia', { node_name:'node',region:'',ssh_host:'1.2.3.4',ssh_port:22,bootstrap_user:'root',bootstrap_password:'x' },draft,true)).toHaveProperty('outgoing_ipv6','on');
  });
  it('preserves both explicit choices for MASQUE and leaves an omitted choice unset', () => {
    const identity = {node_name:'node',region:'',ssh_host:'192.0.2.1',ssh_port:22,bootstrap_user:'root',bootstrap_password:'test'};
    const draft = {endpoint_host:'vpn.example.com', settings:{}, outgoing_ipv6:'off'};
    expect(installPayload('masque',identity,draft,true)).toHaveProperty('allow_package_upgrade',true);
    expect(installPayload('masque',identity,draft,false)).toHaveProperty('allow_package_upgrade',false);
    expect(installPayload('masque',identity,draft,undefined).allow_package_upgrade).toBeUndefined();
  });
  it('keeps the Hysteria runtime port consistent with the install request', () => {
    const draft = defaults('hysteria', { listen_port: 443, acl_rules: [], masquerade: { headers: {} } }); draft.endpoint_host = 'h2.example.com'; draft.endpoint_port = 8443;
    const body = installPayload('hysteria', { node_name: 'node', region: '', ssh_host: '1.2.3.4', ssh_port: 22, bootstrap_user: 'root', bootstrap_password: 'bootstrap' }, draft, false);
    expect(body).toHaveProperty('allow_package_upgrade', false);
    expect(body).not.toHaveProperty('enable_ufw');
    const chosen=installPayload('hysteria',{node_name:'node',region:'',ssh_host:'1.2.3.4',ssh_port:22,bootstrap_user:'root',bootstrap_password:'bootstrap'},draft,false,true);
    expect(chosen.enable_ufw).toBe(true);
    expect(body).toMatchObject({ public_domain: 'h2.example.com', hysteria_port: 8443, settings: { listen_port: 8443, acl_rules: [], masquerade: { headers: {} } } });
    expect(body).not.toHaveProperty('config_version_ms');
  });
});
