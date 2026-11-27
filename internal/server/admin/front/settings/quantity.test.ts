import { describe, expect, it } from 'vitest';
import { durationSeconds, formatQuantity, parseQuantity } from './quantity';
import { hysteriaPayload } from './model';
import { hysteriaSections } from './hysteria';

describe('quantity controls', () => {
  it.each(['0', '0 mbps'])('loads %s as unlimited', value => expect(parseQuantity(value, 'bandwidth')).toEqual({ amount: undefined, unit: 'unlimited' }));
  it.each([['200 mbps', 200, 'mbps'], ['1 G', 1, 'gbps'], ['512kb', 512, 'kbps'], ['42 bps', 42, 'bps']])('loads %s without unit aliases in the UI', (value, amount, unit) => expect(parseQuantity(String(value), 'bandwidth')).toEqual({ amount, unit }));
  it.each(['30s', '0.5m', '250ms', '1us', '1ns', '2h'])('preserves %s when converted through the controls', value => {
    const parsed = parseQuantity(value, 'duration');
    expect(formatQuantity(parsed.amount, parsed.unit, 'duration')).toBe(value);
  });
  it('loads composite durations and retains their meaning', () => {
    expect(parseQuantity('1m30s', 'duration')).toEqual({ amount: 90, unit: 's' });
    expect(durationSeconds('1h2m3s')).toBe(3723);
    expect(Number.isNaN(durationSeconds('1s garbage'))).toBe(true);
  });
  it('serializes only the existing API strings', () => {
    expect(formatQuantity(undefined, 'unlimited', 'bandwidth')).toBe('0');
    expect(formatQuantity(200, 'mbps', 'bandwidth')).toBe('200 mbps');
    expect(formatQuantity(1.5, 'm', 'duration')).toBe('1.5m');
    expect(formatQuantity(0.0000001, 'ms', 'duration')).toBe('0.0000001ms');
    expect(formatQuantity(undefined, 's', 'duration')).toBe('');
    const result = hysteriaPayload({ config_version_ms: 1, endpoint_host: 'test.example', endpoint_port: 443, settings: { bandwidth: { up: formatQuantity(200, 'mbps', 'bandwidth'), down: '0' }, quic: { maxIdleTimeout: formatQuantity(30, 's', 'duration') }, acl_rules: '', masquerade: { headers: '{}' } } });
    expect(result.settings.bandwidth).toEqual({ up: '200 mbps', down: '0' });
    expect(result.settings.quic).toEqual({ maxIdleTimeout: '30s' });
  });
  it('uses quantity controls for exactly the six Hysteria settings', () => {
    expect(hysteriaSections.flatMap(section => section.fields).filter(field => ['bandwidth', 'duration'].includes(field.type || '')).map(field => field.path)).toEqual(['settings.bandwidth.up', 'settings.bandwidth.down', 'settings.quic.maxIdleTimeout', 'settings.resolver.timeout', 'settings.udpIdleTimeout', 'settings.sniff.timeout']);
  });
});
