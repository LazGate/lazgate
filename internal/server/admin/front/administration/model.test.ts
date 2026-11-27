import { describe, expect, it } from 'vitest';
import { inviteStatus, isSelf, lastOwner, matchesInvite, type Administrator, type Invite } from './model';

describe('administration rules', () => {
  const owner = { id: 'one', login: 'owner', role: 'owner', status: 'active' } as Administrator;
  it('protects the only active owner, ignoring deleted owners', () => {
    expect(lastOwner(owner, [owner, { ...owner, id: 'two', status: 'deleted' }])).toBe(true);
    expect(lastOwner(owner, [owner, { ...owner, id: 'two' }])).toBe(false);
  });
  it('prefers identity ID over a matching login', () => {
    expect(isSelf(owner, { name: 'owner', identity_id: 'other', role: 'owner', permissions: [] })).toBe(false);
    expect(isSelf(owner, { name: 'owner', role: 'owner', permissions: [] })).toBe(true);
  });
  it('treats expiration consistently across filters without changing stored status', () => {
    const invite = { status: 'active', expires_at: new Date(1000).toISOString() } as Invite;
    expect(inviteStatus(invite, 1000)).toBe('expired');
    expect(matchesInvite(invite, 'active', 1000)).toBe(false);
    expect(matchesInvite(invite, 'expired', 1000)).toBe(true);
    expect(matchesInvite(invite, 'all', 1000)).toBe(true);
    expect(invite.status).toBe('active');
  });
});
