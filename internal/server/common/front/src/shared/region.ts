import codes from '../../../../../common/country/codes.json';

const countries = new Set(codes);
export const isCountryCode = (code: string) => countries.has(code);

export function formatRegion(value: string | undefined, locale: string): string {
  if (!value) return '—';
  const code = value.trim().toUpperCase();
  if (isCountryCode(code)) {
    try {
      const flag = String.fromCodePoint(...[...code].map(c => 127397 + c.charCodeAt(0)));
      return `${flag} ${new Intl.DisplayNames([locale], { type: 'region' }).of(code)}`;
    } catch { return value }
  }
  return value;
}

export function regionOptions(codes: string[], locale: string) {
  const names = new Intl.DisplayNames([locale], { type: 'region' });
  return [...new Set(codes)].filter(isCountryCode).map(value => ({ value, label: formatRegion(value, locale) }))
    .sort((a, b) => (names.of(a.value) || a.value).localeCompare(names.of(b.value) || b.value, locale));
}
