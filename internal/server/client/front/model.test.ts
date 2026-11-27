import { describe, expect, it } from 'vitest';
import { profiles, validClientPassword, type ClientSummary } from './model';
describe('client page', () => {
  it('keeps All first and includes only usable encrypted subscription profiles', () => {
    const data = { profiles: [{ id: 'a', slug: 'social', name: 'Social', status: 'active', client: 'happ', kind: 'hp_subscription' }, { id: 'b', slug: 'all', name: 'All', status: 'active', client: 'happ', kind: 'hp_subscription' }, { id: 'c', slug: 'hidden', name: 'Hidden', status: 'deleted', client: 'happ', kind: 'hp_subscription' }] } as ClientSummary;
    expect(profiles(data).map(p => p.slug)).toEqual(['all', 'social']);
    expect(data.profiles[0]?.slug).toBe('social');
  });
  it('checks password composition without treating display names as passwords', () => {
    expect(validClientPassword('Long_123!')).toBe(true); expect(validClientPassword('Пароль123!')).toBe(true);
    expect(validClientPassword('password')).toBe(false); expect(validClientPassword('1234567')).toBe(false); expect(validClientPassword('A1!')).toBe(false);
  });
});
