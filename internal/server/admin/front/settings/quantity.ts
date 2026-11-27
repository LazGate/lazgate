export type QuantityKind = 'bandwidth' | 'duration';
export interface Quantity { amount: number | undefined; unit: string }
export const bandwidthUnits = [{ value: 'unlimited', label: "Unlimited" }, { value: 'bps', label: "bps" }, { value: 'kbps', label: "Kbps" }, { value: 'mbps', label: "Mbps" }, { value: 'gbps', label: "Gbps" }, { value: 'tbps', label: "Tbps" }];
export const durationUnits = [{ value: 'ns', label: "ns" }, { value: 'us', label: "us" }, { value: 'ms', label: "ms" }, { value: 's', label: "s" }, { value: 'm', label: "min" }, { value: 'h', label: "h" }];
const durationFactors: Record<string, number> = { ns: 1e-9, us: 1e-6, ms: .001, s: 1, m: 60, h: 3600 };

// The same protocol-duration parser is used by the editor and its validation.
export function durationSeconds(value: string) {
  const matches = [...String(value).matchAll(/(\d+(?:\.\d+)?)(ns|us|ms|s|m|h)/g)];
  return matches.length && matches.map(v => v[0]).join('') === value ? matches.reduce((sum, v) => sum + Number(v[1]) * durationFactors[v[2]!]!, 0) : NaN;
}
export function parseQuantity(value: string, kind: QuantityKind): Quantity {
  if (kind === 'bandwidth') {
    const match = /^(\d+)\s*(bps|b|kbps|kb|k|mbps|mb|m|gbps|gb|g|tbps|tb|t)?$/i.exec(value.trim());
    if (!match) return { amount: undefined, unit: 'mbps' };
    if (Number(match[1]) === 0) return { amount: undefined, unit: 'unlimited' };
    const suffix = match[2]?.toLowerCase() || 'bps';
    const unit = suffix.startsWith('k') ? 'kbps' : suffix.startsWith('m') ? 'mbps' : suffix.startsWith('g') ? 'gbps' : suffix.startsWith('t') ? 'tbps' : 'bps';
    return { amount: Number(match[1]), unit };
  }
  const single = /^(\d+(?:\.\d+)?)(ns|us|ms|s|m|h)$/.exec(value);
  if (single) return { amount: Number(single[1]), unit: single[2]! };
  const seconds = durationSeconds(value);
  return { amount: Number.isFinite(seconds) ? seconds : undefined, unit: 's' };
}
export function formatQuantity(amount: number | undefined, unit: string, kind: QuantityKind) {
  if (kind === 'bandwidth' && unit === 'unlimited') return '0';
  if (amount === undefined || !Number.isFinite(amount)) return '';
  const number = amount.toLocaleString('en-US', { useGrouping: false, maximumSignificantDigits: 21 });
  return kind === 'bandwidth' ? `${number} ${unit}` : `${number}${unit}`;
}
