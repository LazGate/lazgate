import { describe, expect, it } from 'vitest';
import ipaddr from 'ipaddr.js';
import { numberTokenRules, parseToken, type TokenRules } from './tokenRules';
describe('token rules', () => {
  it('normalizes numbers and validates bounds and ranges', () => {
    const rules = numberTokenRules(1, 65535, true);
    expect(parseToken('00443', rules)).toEqual({ kind: 'value', value: '443' });
    expect(parseToken('80-443', rules)).toEqual({ kind: 'range', from: '80', to: '443' });
    for (const value of ['0', '65536', '2.5', 'x', '80-', '80-80', '443-80', '1-2-3']) expect(typeof parseToken(value, rules)).toBe('string');
    expect(typeof parseToken('1-2', numberTokenRules(1, 10))).toBe('string');
    expect(typeof parseToken('11', numberTokenRules(1, 10))).toBe('string');
  });
  it('only accepts explicitly enabled special words', () => {
    const rules = numberTokenRules(1, 10);
    expect(typeof parseToken('all', rules)).toBe('string');
    rules.specials = [{ value: 'all', label: "All", aliases: ['All', 'Все'], exclusive: true }];
    expect(parseToken('ВСЕ', rules)).toEqual({ kind: 'special', value: 'all' });
    expect(parseToken('ALL', rules)).toEqual({ kind: 'special', value: 'all' });
  });
  it('accepts custom value formats without numeric assumptions', () => {
    const rules: TokenRules = { normalize: value => { try { return ipaddr.parse(value).toString() } catch { return undefined } }, invalid: 'Invalid IP' };
    expect(parseToken('::1', rules)).toEqual({ kind: 'value', value: '::1' });
    expect(parseToken('wrong', rules)).toBe('Invalid IP');
  });
});
