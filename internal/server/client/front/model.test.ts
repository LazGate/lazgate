import { describe, expect, it } from 'vitest';
import { profiles, orderedRepresentations, validClientPassword, type ClientSummary, type ClientRepresentation } from './model';
describe('client page', () => {
  it('uses the predefined application order regardless of labels or API order', () => {
    const ids = ['hy2-uri', 'hiddify-awg', 'apple-relay', 'v2box-config', 'happ-subscription', 'clash-mi-config', 'karing-config', 'amnezia-conf', 'sing-box-config'];
    const items = ids.map(id => ({ id, name: 'Translated label' }) as ClientRepresentation);
    expect(orderedRepresentations(items).map(item => item.id)).toEqual(['clash-mi-config', 'happ-subscription', 'karing-config', 'sing-box-config', 'v2box-config', 'apple-relay', 'amnezia-conf', 'hiddify-awg', 'hy2-uri']);
    expect(items.map(item => item.id)).toEqual(ids);
  });
  it('keeps All first and includes only active profiles for the selected client', () => {
    const data = { profiles: [{ id: 'a', slug: 'social', name: 'Social', status: 'active', client: 'happ', kind: 'hp_subscription' }, { id: 'b', slug: 'all', name: 'All', status: 'active', client: 'happ', kind: 'hp_subscription' }, { id: 'other', slug: 'social', name: 'Social', status: 'active', client: 'other' }, { id: 'c', slug: 'hidden', name: 'Hidden', status: 'deleted', client: 'happ', kind: 'hp_subscription' }] } as ClientSummary;
    expect(profiles(data, 'happ').map(p => p.slug)).toEqual(['all', 'social']);
    expect(data.profiles[0]?.slug).toBe('social');
  });
  it('checks password composition without treating display names as passwords', () => {
    expect(validClientPassword('Long_123!')).toBe(true); expect(validClientPassword('Пароль123!')).toBe(true);
    expect(validClientPassword('password')).toBe(false); expect(validClientPassword('1234567')).toBe(false); expect(validClientPassword('A1!')).toBe(false);
  });
});
