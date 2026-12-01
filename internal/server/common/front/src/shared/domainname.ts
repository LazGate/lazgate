// Canonical DNS names at UI boundaries. The API repeats this validation.
function asciiName(value: string): string {
  const input = value.trim().replace(/[。．｡]/g, '.').replace(/\.$/, '').toLowerCase();
  if (!input || !/^[\p{L}\p{M}\p{N}.-]+$/u.test(input)) throw new Error('Invalid domain');
  if (input.split('.').some(label => !label || label.startsWith('-') || label.endsWith('-'))) throw new Error('Invalid domain');
  // The fixed suffix prevents URL's legacy numeric-IP parsing for DNS labels.
  const host = new URL(`https://${input}.invalid`).hostname;
  const name = host.slice(0, -'.invalid'.length);
  if (!host.endsWith('.invalid') || name.length > 253 || !name.split('.').every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))) throw new Error('Invalid domain');
  return name;
}
export function domainName(value: string): string {
  const name = asciiName(value);
  if (name.split('.').every(label => /^(?:[0-9]+|0x[0-9a-f]+)$/.test(label))) throw new Error('IP is not a domain');
  return name;
}
export function domainSuffix(value: string): string { return domainName(value.trim().replace(/^\*\./, '')); }
export function domainLabel(value: string): string {
  const name = asciiName(value);
  if (name.includes('.')) throw new Error('Invalid label');
  return name;
}
