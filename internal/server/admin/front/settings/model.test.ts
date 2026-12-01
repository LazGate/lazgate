import { describe, expect, it } from 'vitest';
import { reactive } from 'vue';
import { amneziaDraft, amneziaPayload, hysteriaDraft, hysteriaPayload, network } from './model';
import { amneziaErrors, cpsError } from './amnezia';
import { hysteriaErrors, hysteriaSections, hysteriaSpeedFields, outboundFields } from './hysteria';
import { sectionValidation } from './validation';

describe('protocol settings editor', () => {
  it('allows keeping the saved obfuscation password but validates new passwords', () => {
    const draft = { endpoint_host: 'vpn.example.com', obfs_password_set: true, settings: {
      obfs: { type: 'salamander', password: '' }, quic: {}, resolver: { type: 'system' },
      sniff: {}, bandwidth: {}, masquerade: { type: 'off', headers: '{}' }, outbounds: [],
    } };
    const validate = () => sectionValidation(hysteriaSections.filter(s => s.id === 'obfs'), draft, hysteriaErrors(draft)).get('obfs');
    expect(validate()).toBeUndefined();
    draft.settings.obfs.password = 'abc';
    expect(validate()).toBeTruthy();
    draft.settings.obfs.password = 'new-secret';
    expect(validate()).toBeUndefined();
    draft.settings.obfs.password = '';
    draft.obfs_password_set = false;
    expect(validate()).toBeTruthy();
    draft.settings.obfs.type = 'off';
    expect(validate()).toBeUndefined();
  });
  it('uses null for an absent file-set hash and preserves a supplied hash', () => {
    const draft = hysteriaDraft({ settings: { masquerade: {} } });
    expect(hysteriaPayload(draft).file_set_id).toBeNull();
    draft.file_set_id = '';
    expect(hysteriaPayload(draft).file_set_id).toBeNull();
    draft.file_set_id = 'ab'.repeat(32);
    expect(hysteriaPayload(draft).file_set_id).toBe('ab'.repeat(32));
  });
  it('includes destination country restrictions in Amnezia installation and editing payloads', () => {
    const draft = amneziaDraft({ client_ipv4_cidr: '10.8.1.0/24', client_route_allowed_ips: '0.0.0.0/0', timings: {}, blocked_countries: ['NL', 'DE'] });
    expect(amneziaPayload(draft).blocked_countries).toEqual(['NL', 'DE']);
    expect(draft.protect_internal).toBe(false);
    draft.protect_internal = true;
    expect(amneziaPayload(draft).protect_internal).toBe(true);
    draft.blocked_countries = [];
    expect(amneziaPayload(draft).blocked_countries).toEqual([]);
  });
  it('provides separate help for every Hysteria setting and outbound field', () => {
    const fields = [...hysteriaSections.flatMap(section => section.fields), ...outboundFields(2)];
    expect(fields.filter(field => !field.description).map(field => field.path)).toEqual([]);
  });
  it('hides the UDP timeout when forwarding is disabled and orders domain controls', () => {
    const fields = hysteriaSections.find(section => section.id === 'udp')!.fields;
    const timeout = fields.find(field => field.path === 'settings.udpIdleTimeout')!;
    expect(timeout.when?.({ settings: { disableUDP: true } })).toBe(false);
    expect(timeout.when?.({ settings: { disableUDP: false } })).toBe(true);
    expect(fields.slice(2, 4).map(field => field.label)).toEqual(['Detect destination domain (sniffing)', 'Override request domain']);
    expect(fields.some(field => field.path === 'settings.speedTest')).toBe(false);
    expect(fields.filter(field => field.type === 'ports').every(field => field.required)).toBe(true);
    expect(hysteriaSections.find(section => section.id === 'routing')!.fields[0]!.required).toBe(false);
  });
  it('groups algorithm and optional Brutal settings', () => {
    const fields = hysteriaSections.find(section => section.id === 'speed')!.fields;
    expect(fields.map(field => field.type === 'boolean')).toEqual([true, false, false, false, false, true]);
    expect(hysteriaSpeedFields.brutal.map(field => field.label)).toEqual(['Download limit per client', 'Upload limit per client', 'Disable loss compensation']);
    const profile = hysteriaSpeedFields.algorithm[1]!;
    expect(profile.when?.({ settings: { congestion: { type: 'bbr' } } })).toBe(true);
    expect(profile.when?.({ settings: { congestion: { type: 'reno' } } })).toBe(false);
  });
  it('places masquerade endpoints before mode-specific content', () => {
    const fields = hysteriaSections.find(section => section.id === 'masquerade')!.fields;
    expect(fields.slice(0, 5).map(field => field.path)).toEqual(['settings.masquerade.type', 'settings.masquerade.url', 'settings.masquerade.web_mode', 'settings.masquerade.listenHTTP', 'settings.masquerade.listenHTTPS']);
    expect(fields.findIndex(field => field.path === 'settings.masquerade.content')).toBeGreaterThan(fields.findIndex(field => field.path === 'settings.masquerade.listenHTTPS'));
  });
  it('uses explicit web modes for every enabled masquerade type', () => {
    const fields = hysteriaSections.find(section => section.id === 'masquerade')!.fields;
    const mode = fields.find(field => field.path === 'settings.masquerade.web_mode')!;
    const address = fields.find(field => field.path === 'settings.masquerade.listenHTTP')!;
    expect(mode.options?.map(option => option.value)).toEqual(['auto', 'http3', 'manual']);
    for (const type of ['proxy', 'file', 'string']) {
      for (const web_mode of ['auto', 'http3', 'manual']) {
        const draft = { settings: { masquerade: { type, web_mode } } };
        expect(mode.when?.(draft)).toBe(true);
        expect(address.when?.(draft)).toBe(web_mode === 'manual');
      }
    }
    expect(mode.when?.({ settings: { masquerade: { type: 'off', web_mode: 'auto' } } })).toBe(false);
  });
  it('preserves routes and sends only writable Amnezia fields', () => {
    const draft = amneziaDraft({ config_version_ms: 7, client_ipv4_cidr: '10.8.1.0/24', client_route_allowed_ips: '0.0.0.0/0, ::/0', client_route_mode: 'exclude', client_excluded_routes: '10.0.0.0/8', header_protection_key_set: true, timings: {} });
    expect(draft.prefix).toBe(24); expect(draft.ipv6_mode).toBe('all'); expect(draft.route_networks).toBe('10.0.0.0/8');
    expect(draft.timings.RekeyAfterTime).toBe('120');
    const body = amneziaPayload(draft);
    expect(body).not.toHaveProperty('header_protection_key'); expect(body).not.toHaveProperty('header_protection_key_set'); expect(body).not.toHaveProperty('client_ipv4_cidr');
    draft.header_protection_key = 'new-key'; expect(amneziaPayload(draft).header_protection_key).toBe('new-key');
  });
  it('serializes a reactive Hysteria form without losing multiline content or integration boundaries', () => {
    const initial = { config_version_ms: 1, applied_config_version_ms: 1, obfs_password_set: true, endpoint_host: 'h2.example.com', endpoint_port: 443, settings: { acl_rules: ['reject(geoip:ir)'], masquerade: { content: 'Line 1\nLine 2', headers: { 'Content-Type': 'text/plain; charset=utf-8' } } } };
    const draft = reactive(hysteriaDraft(initial));
    draft.settings.acl_rules += '\nreject(10.0.0.0/8)';
    const body = hysteriaPayload(draft);
    expect(body.settings.masquerade.content).toBe('Line 1\nLine 2'); expect(body.settings.acl_rules).toHaveLength(2);
    expect(body.settings.masquerade.headers['Content-Type']).toBe('text/plain; charset=utf-8');
    expect(body).not.toHaveProperty('obfs_password_set'); expect(body).not.toHaveProperty('applied_config_version_ms');
    expect(initial.settings.acl_rules).toHaveLength(1);
  });
  it('checks CPS, subnet calculation and cross-field ranges', () => {
    expect(cpsError('<r 8><b 0x0102>')).toBe(''); expect(cpsError('<r 999999>')).not.toBe(''); expect(cpsError('<b 0x123>')).not.toBe('');
    expect(network('10.8.1.1', 24)).toBe('10.8.1.0/24');
    const errors = amneziaErrors({ endpoint_host: 'vpn.example.com', server_ipv4: '10.8.1.1', prefix: 24, jmin: 80, jmax: 20, h1: '1-5', h2: '3-7', h3: '8', h4: '9', timings: {}, route_mode: 'all', ipv6_mode: 'off' });
    expect(errors.jmax).toBeTruthy(); expect(errors.h1).toBeTruthy(); expect(errors.h2).toBeTruthy();
  });
});
