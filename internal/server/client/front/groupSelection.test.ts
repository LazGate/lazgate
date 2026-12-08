import { describe, expect, it } from 'vitest';
import { combinedProtocol, combinedRepresentations, groupProtocols, matchesProtocol } from './groupSelection';
import type { ClientConnection, ClientRepresentation } from './model';
const connection = (id: string, protocol: string) => ({ connection: { id, protocol } }) as ClientConnection;
const representation = (id: string) => ({ id, client: id === 'hiddify-awg' ? 'hiddify' : id, ...(!['hy2-uri', 'amnezia-native-conf'].includes(id) ? { group: { id: id === 'hiddify-awg' ? 'hiddify-subscription' : id } } : {}) }) as ClientRepresentation;
describe('group selection', () => {
  it('uses server metadata rather than a client whitelist and retains incompatibility reasons', () => {
    const items = [connection('a', 'hysteria2'), connection('b', 'hysteria2')];
    const group = { id: 'new-group-format', kind: 'new-format', download: true } as ClientRepresentation;
    const choices = combinedRepresentations(items, {
      a: [{ ...representation('new-single-format'), group }],
      b: [{ ...representation('other-single-format'), group, unavailable_reason: 'Unsupported settings' }],
    });
    expect(choices).toEqual([{ ...group, unavailable_reason: 'Unsupported settings' }]);
    expect(combinedRepresentations(items, { a: [representation('hy2-uri')], b: [representation('hy2-uri')] })).toEqual([]);
  });
  it('offers only available protocols and the supported mixed pair', () => {
    const items = [connection('hy', 'hysteria2'), connection('awg', 'amneziawg'), connection('masque', 'masque')];
    expect(groupProtocols(items)).toEqual(['hysteria2', 'amneziawg', 'masque', combinedProtocol]);
    expect(items.filter(item => matchesProtocol(item, combinedProtocol)).map(item => item.connection.id)).toEqual(['hy', 'awg']);
    expect(groupProtocols([items[0]!])).toEqual(['hysteria2']);
  });
  it('intersects capabilities and unifies the Hiddify protocol adapters', () => {
    const choices = combinedRepresentations([connection('hy', 'hysteria2'), connection('awg', 'amneziawg')], {
      hy: ['happ-subscription', 'clash-mi-config', 'karing-config', 'hiddify-subscription', 'hy2-uri'].map(representation),
      awg: ['amnezia-native-conf', 'clash-mi-config', 'karing-config', 'hiddify-awg'].map(representation),
    });
    expect(choices.map(item => item.id)).toEqual(['clash-mi-config', 'karing-config', 'hiddify-subscription']);
  });
});
