import { translate, uiLanguage } from './uiText';
export interface TrafficBucket { bucket_start_ms: number; bucket_label: string; rx_bytes: number; tx_bytes: number; total_bytes: number }
export function formatBytes(value: number, locale = uiLanguage.value) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB'];
  let n = Math.max(0, value), index = 0;
  while (n >= 1024 && index < units.length - 1) { n /= 1024; index++ }
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: index ? 1 : 0 }).format(n)} ${translate(locale, units[index]!)}`;
}
