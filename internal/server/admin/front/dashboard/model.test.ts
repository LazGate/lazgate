import { describe, expect, it } from 'vitest';
import { serverTone, availabilityTone, formatAvailability, formatBytes } from './model';

describe('dashboard health presentation', () => {
  it('distinguishes an empty setup, healthy servers, partial outage and total outage', () => {
    expect(serverTone(0, 0)).toBe('neutral');
    expect(serverTone(3, 3)).toBe('good');
    expect(serverTone(2, 3)).toBe('warning');
    expect(serverTone(0, 3)).toBe('danger');
  });
  it('retains the existing availability thresholds and does not hide rounded downtime', () => {
    expect(availabilityTone(100, 0)).toBe('neutral');
    expect(availabilityTone(100, 3)).toBe('good');
    expect(availabilityTone(100, 3, 1)).toBe('warning');
    expect(availabilityTone(99, 3)).toBe('warning');
    expect(availabilityTone(98.9, 3)).toBe('danger');
    expect(formatAvailability(99.999)).toBe('< 100 %');
    expect(formatAvailability(100, 1)).toBe('< 100 %');
  });
  it('formats traffic units rather than showing raw bytes', () => {
    expect(formatBytes(0, 'ru')).toBe('0 Б');
    expect(formatBytes(1024, 'ru')).toBe('1 КиБ');
    expect(formatBytes(1024 ** 3, 'ru')).toBe('1 ГиБ');
  });
});
