import { describe, expect, it } from 'vitest';
import { canCreateOnNode, pendingConnection, visibleConnections, protocolForNode, type Connection, type ConnectionRow, type Node } from './models';
import { slugify } from '@shared/slug';

const node: Node = { id: 'node-1', name: 'Test', type: 'native_hysteria', status: 'active' };
const row = (status: 'active' | 'held' | 'deleted'): ConnectionRow => ({ node, connection: { node_id: node.id, name: 'Phone', desired_status: status } as Connection });
describe('user and connection presentation', () => {
  it('does not offer duplicate names on the same node, but permits reuse after deletion', () => {
    expect(canCreateOnNode(node, [row('active')], 'Phone')).toBe(false);
    expect(canCreateOnNode(node, [row('held')], ' Phone ')).toBe(false);
    expect(canCreateOnNode(node, [row('deleted')], 'Phone')).toBe(true);
    expect(canCreateOnNode(node, [row('active')], 'Laptop')).toBe(true);
    expect(canCreateOnNode({ ...node, status: 'deleted' }, [], 'Phone')).toBe(false);
    expect(canCreateOnNode({ ...node, type: 'unsupported' }, [], 'Phone')).toBe(false);
  });
  it('uses the VPN protocol and does not confuse saved and applied state', () => {
    expect(protocolForNode(node)).toBe('hysteria2');
    expect(protocolForNode({ ...node, type: 'native_amneziawg' })).toBe('amneziawg');
    expect(pendingConnection({ ...row('held').connection, applied_status: 'active', pending: false })).toBe(true);
    expect(pendingConnection({ ...row('active').connection, applied_status: 'active', pending: false })).toBe(false);
  });
  it('keeps username autofill consistent with the existing transliteration', () => {
    expect(slugify('Иван Петров')).toBe('ivan-petrov');
    expect(slugify('My Phone')).toBe('my-phone');
  });
  it('keeps pending deletion visible until application, and shows all rows in the archive', () => {
    const deleted = row('deleted'); deleted.connection.applied_status = 'deleted';
    const pending = row('deleted'); pending.connection.applied_status = 'active';
    expect(visibleConnections([deleted, pending])).toEqual([pending]);
    expect(visibleConnections([deleted, pending], true)).toEqual([deleted, pending]);
  });
});
