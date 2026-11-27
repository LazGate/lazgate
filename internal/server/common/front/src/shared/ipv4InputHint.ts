import ipaddr from 'ipaddr.js';
import { digitHint } from './tokenRules';

export function ipv4InputHint(value: string, list = false): string {
  const parts = value.split('.');
  const part = parts.at(-1)!;
  const digits = digitHint(digit => part !== '0' && part.length < 3 && Number(part + digit) <= 255);
  return [digits, part && parts.length < 4 ? '.' : '', list && ipaddr.IPv4.isValidFourPartDecimal(value) ? ',' : ''].filter(Boolean).join(' ');
}
