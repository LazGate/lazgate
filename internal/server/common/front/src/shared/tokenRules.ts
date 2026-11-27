import { uiLanguage, uiText } from './uiText';
export type Token = { kind: 'value'; value: string } | { kind: 'range'; from: string; to: string } | { kind: 'special'; value: string };
export interface TokenRules {
  normalize: (input: string) => string | undefined;
  invalid: string;
  ranges?: { compare: (from: string, to: string) => number; invalid: string };
  specials?: { value: string; aliases: string[]; label: string; exclusive?: boolean }[];
  acceptsInput?: (input: string) => boolean;
}
export function parseToken(input: string, rules: TokenRules): Token | string {
  const text = input.trim();
  const special = rules.specials?.find(s => s.aliases.some(alias => alias.toLowerCase() === text.toLowerCase()));
  if (special) return { kind: 'special', value: special.value };
  if (rules.ranges && text.includes('-')) {
    const parts = text.split('-');
    const from = rules.normalize(parts[0] || ''), to = rules.normalize(parts[1] || '');
    if (parts.length !== 2 || from === undefined || to === undefined) return rules.invalid;
    if (rules.ranges.compare(from, to) >= 0) return rules.ranges.invalid;
    return { kind: 'range', from, to };
  }
  const value = rules.normalize(text);
  return value === undefined ? rules.invalid : { kind: 'value', value };
}
export const tokenKey = (t: Token) => t.kind === 'range' ? `${t.from}-${t.to}` : t.value;
export function digitHint(allowed: (digit: string) => boolean): string {
  const digits = [...'0123456789'].filter(allowed);
  if (!digits.length) return '';
  if (digits.length === 1) return digits[0]!;
  const first = digits[0]!, last = digits.at(-1)!;
  return Number(last) - Number(first) + 1 === digits.length ? `[${first}-${last}]` : `[${digits.join('')}]`;
}
export function numberTokenRules(min: number, max: number, ranges = false): TokenRules {
  return {
    normalize: text => /^\d+$/.test(text) && Number.isSafeInteger(Number(text)) && Number(text) >= min && Number(text) <= max ? String(Number(text)) : undefined,
    invalid: uiText('Enter a whole number from {min} to {max}', { min, max }),
    ranges: ranges ? { compare: (a, b) => Number(a) - Number(b), invalid: uiText("The end of the range must be greater than its start") } : undefined,
  };
}
