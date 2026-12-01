import { describe, expect, it } from 'vitest';
import { parseRuleValues } from './ruleValues';

describe('cascade rule list input', () => {
  it('accepts pasted lists, normalizes addresses and removes duplicates', () => {
    expect(parseRuleValues('192.0.2.1,192.0.2.1/32; 192.0.2.123/24\n2001:db8::1\t2001:db8::123/64\n', 'network')).toEqual({
      values: ['192.0.2.1/32', '192.0.2.0/24', '2001:db8::1/128', '2001:db8::/64'], errors: [],
    });
  });
  it('handles zero and partial-byte prefixes', () => {
    expect(parseRuleValues('192.0.2.1/0 192.0.2.255/25 2001:db8::ffff/0', 'network').values).toEqual(['0.0.0.0/0', '192.0.2.128/25', '::/0']);
  });
  it('rejects invalid or unsupported network forms without discarding valid items', () => {
    const result = parseRuleValues('192.0.2.1\n999.0.0.1 10.1 10.0.0.1/33 ::ffff:192.0.2.1 fe80::1%eth0 10.0.0.1/24/2', 'network');
    expect(result.values).toEqual(['192.0.2.1/32']);
    expect(result.errors).toHaveLength(6);
    expect(result.errors.every(e => e.includes('2'))).toBe(true);
  });
  it('normalizes domains and rejects URLs and addresses', () => {
    expect(parseRuleValues('*.Example.COM; example.com.\nexample.net', 'domain')).toEqual({ values: ['example.com', 'example.net'], errors: [] });
    expect(parseRuleValues('https://example.com 192.0.2.1 -example.com', 'domain').errors).toHaveLength(3);
  });
  it('enforces the server value limit after deduplication', () => {
    expect(parseRuleValues(Array(300).fill('192.0.2.1').join('\n'), 'network').errors).toEqual([]);
    expect(parseRuleValues(Array.from({length:257}, (_,i)=>`host${i}.example.com`).join('\n'), 'domain').errors).toHaveLength(1);
  });
  it('converts international domains to ASCII and deduplicates equivalent names', () => {
    expect(parseRuleValues('*.ru\n*.рф\n*.РФ.\nxn--p1ai\nпример.рф', 'domain')).toEqual({
      values: ['ru', 'xn--p1ai', 'xn--e1afmkfd.xn--p1ai'], errors: [],
    });
  });
  it('rejects URL syntax, IP aliases and malformed international domains', () => {
    for (const value of ['пример.рф/path', 'user@пример.рф', 'пример.рф:443', '%72%75', '127.1', '0x7f000001', 'пример..рф', '-пример.рф', `${'я'.repeat(64)}.рф`]) {
      expect(parseRuleValues(value, 'domain').errors, value).toHaveLength(1);
    }
  });
});
