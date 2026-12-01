import { domainSuffix } from '@shared/domainname';
import ipaddr from 'ipaddr.js';
import { uiText } from '@shared/uiText';

export function parseRuleValues(text: string, kind: 'network' | 'domain') {
  const values = new Set<string>();
  const errors: string[] = [];
  text.split(/\r?\n/).forEach((line, index) => {
    for (const token of line.split(/[\s,;]+/).filter(Boolean)) {
      try {
        let value: string;
        if (kind === 'network') {
          const [host, prefix, extra] = token.split('/');
          if (extra !== undefined || token.includes('%') || !host || (!host.includes(':') && !ipaddr.IPv4.isValidFourPartDecimal(host))) throw Error();
          const address = ipaddr.parse(host);
          if (address.kind() === 'ipv6' && (address as ipaddr.IPv6).isIPv4MappedAddress()) throw Error();
          const bits = address.kind() === 'ipv4' ? 32 : 128;
          const length = prefix === undefined ? bits : /^\d+$/.test(prefix) ? Number(prefix) : -1;
          if (length < 0 || length > bits) throw Error();
          const bytes = address.toByteArray().map((byte, i) => byte & (255 << Math.max(0, Math.min(8, (i + 1) * 8 - length))));
          value = `${ipaddr.fromByteArray(bytes).toString()}/${length}`;
        } else {
          value = domainSuffix(token);
        }
        values.add(value);
      } catch {
        errors.push(uiText(kind === 'network' ? 'Line {line}: invalid IP address or subnet: {value}' : 'Line {line}: invalid domain: {value}', { line: index + 1, value: token }));
      }
    }
  });
  if (values.size > 256) errors.push(uiText('A rule can contain at most 256 values'));
  return { values: [...values], errors };
}
