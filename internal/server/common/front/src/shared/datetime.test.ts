import { describe, expect, it } from 'vitest';
import { currentDayPeriod, formatDateTime, installationDay } from './datetime';

describe('compact dates', () => {
  it('uses the immutable installation zone including DST days', () => {
    document.body.dataset.timezone = 'Europe/Berlin';
    try {
      const spring = installationDay(0, new Date('2026-03-29T12:00:00Z'));
      const autumn = installationDay(0, new Date('2026-10-25T12:00:00Z'));
      expect(spring.to - spring.from).toBe(23 * 3600000);
      expect(autumn.to - autumn.from).toBe(25 * 3600000);
      expect(formatDateTime('2026-03-29T12:00:00Z', 'ru')).toBe('29.03.26, 14:00');
    } finally { delete document.body.dataset.timezone }
  });
  it('starts the server traffic period at local midnight', () => {
    const now = new Date(2026, 10, 12, 15, 30);
    expect(currentDayPeriod(now).from).toBe(new Date(2026, 10, 12).getTime());
    expect(currentDayPeriod(now).to).toBe(now.getTime());
  });
  it('uses numeric dates, a short year and minutes without seconds', () => {
    const date = new Date(2026, 10, 12, 10, 5, 59);
    expect(formatDateTime(date, 'ru')).toBe('12.11.26, 10:05');
    expect(formatDateTime(date, 'ru', true)).toBe('12.11.26');
    expect(formatDateTime(date.getTime(), 'ru')).toBe(formatDateTime(date, 'ru'));
    expect(formatDateTime(date.toISOString(), 'ru')).toBe(formatDateTime(date, 'ru'));
    expect(formatDateTime(date, 'en-GB')).toBe('12/11/26, 10:05');
  });
  it('handles missing and invalid timestamps', () => {
    for (const value of [null, undefined, '', 'invalid', '0001-01-01T00:00:00Z', NaN]) expect(formatDateTime(value)).toBe('—');
    expect(formatDateTime(0)).not.toBe('—');
  });
  it('includes seconds when requested, in both languages and the installation zone', () => {
    document.body.dataset.timezone = 'Europe/Moscow';
    try {
      const date = '2026-11-20T10:05:09Z';
      expect(formatDateTime(date, 'ru', 'seconds')).toBe('20.11.26, 13:05:09');
      expect(formatDateTime(date, 'en-GB', 'seconds')).toBe('20/11/26, 13:05:09');
      expect(formatDateTime(date, 'ru')).toBe('20.11.26, 13:05');
    } finally { delete document.body.dataset.timezone }
  });
});
