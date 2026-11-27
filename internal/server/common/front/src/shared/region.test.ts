import { describe, expect, it } from 'vitest';
import { formatRegion, regionOptions } from './region';

describe('formatRegion', () => {
  it('formats country codes with a flag and localized name', () => {
    expect(formatRegion('NL', 'ru')).toBe('🇳🇱 Нидерланды');
    expect(formatRegion('NL', 'en')).toBe('🇳🇱 Netherlands');
    expect(formatRegion(' nl ', 'ru')).toBe('🇳🇱 Нидерланды');
  });
  it('preserves custom regions and handles missing values', () => {
    expect(formatRegion('LOCAL', 'ru')).toBe('LOCAL');
    expect(formatRegion(undefined, 'ru')).toBe('—');
  });
  it('uses the same labels for choices, sorted by country name instead of flag', () => {
    expect(regionOptions(['DE', 'NL', 'AT'], 'ru')).toEqual([
      { value: 'AT', label: '🇦🇹 Австрия' },
      { value: 'DE', label: '🇩🇪 Германия' },
      { value: 'NL', label: '🇳🇱 Нидерланды' },
    ]);
  });
});
