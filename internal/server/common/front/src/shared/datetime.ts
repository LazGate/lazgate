type DateValue = string | number | Date | null | undefined;
import { DateTime } from 'luxon';
import { uiLanguage } from './uiText';
export const installationTimezone = () => document.body.dataset.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone;
export function installationDay(daysBack = 0, now = new Date()) {
  const start = DateTime.fromJSDate(now, { zone: installationTimezone() }).startOf('day').minus({ days: daysBack });
  return { from: start.toMillis(), to: start.plus({ days: 1 }).toMillis() };
}

export function currentDayPeriod(now = new Date()) {
  const start = installationDay(0, now).from;
  return { from: start, to: Math.max(now.getTime(), start + 1) };
}

export function formatDateTime(value: DateValue, locale = uiLanguage.value, dateOnly: boolean | 'seconds' = false): string {
  if (value == null || value === '' || (typeof value === 'string' && value.startsWith('0001-'))) return '—';
  const date = value instanceof Date ? value : new Date(value);
  if (!Number.isFinite(date.getTime())) return '—';
  return new Intl.DateTimeFormat(locale, {
    timeZone: installationTimezone(),
    day: '2-digit', month: '2-digit', year: '2-digit',
    ...(dateOnly === true ? {} : { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' as const }),
    ...(dateOnly === 'seconds' ? { second: '2-digit' as const } : {}),
  }).format(date);
}
