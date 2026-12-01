import { describe, expect, it } from 'vitest';
import { domainName, domainSuffix, domainLabel } from './domainname';
describe('IDN names', () => {
 it('canonicalizes equivalent forms', () => {
  for (const value of ['Пример.РФ.', 'XN--E1AFMKFD.XN--P1AI', 'пример。рф']) expect(domainName(value)).toBe('xn--e1afmkfd.xn--p1ai');
  expect(domainName('bu\u0308cher.example')).toBe(domainName('bücher.example'));
  expect(domainSuffix('*.РФ.')).toBe('xn--p1ai');
  expect(domainLabel('123')).toBe('123');
 });
 it('rejects invalid names instead of interpreting them as URLs', () => {
  for (const value of ['*.example.com', 'a..b', 'a_b.com', 'https://example.com', 'a@b.com', '127.0.0.1', '１２７.０.０.１', 'xn--.com', '-a.com', 'a'.repeat(64)+'.com']) expect(() => domainName(value)).toThrow();
  expect(() => domainLabel('a.b')).toThrow();
 });
});
