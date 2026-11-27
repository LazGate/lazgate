import type { Principal } from '../models';

export const roles = ['owner', 'admin', 'viewer'] as const;
export type Role = typeof roles[number];
export interface Administrator {
  id: string; login: string; display_name: string; role: Role; status: 'active' | 'deleted';
  must_change_password: boolean; online: boolean; last_seen_at: string; created_at: string;
}
export interface Invite {
  id: string; role: Role; status: 'active' | 'used' | 'revoked' | 'expired'; expires_at: string;
  invited_by_login_snapshot: string; used_by_login?: string; used_by_display_name?: string;
  used_by_identity_id?: string; note: string; created_at: string;
}
export interface InviteResult { invite: Invite; invite_url: string; invite_code: string; expires_at: string }
export const inviteFilters = ['active', 'used', 'expired', 'revoked', 'all'] as const;
export type InviteFilter = typeof inviteFilters[number];
export const inviteStatus = (invite: Invite, now = Date.now()) => invite.status === 'active' && Date.parse(invite.expires_at) <= now ? 'expired' : invite.status;
export const matchesInvite = (invite: Invite, filter: InviteFilter, now = Date.now()) => filter === 'all' || inviteStatus(invite, now) === filter;
export const lastOwner = (admin: Administrator, admins: Administrator[]) => admin.role === 'owner' && admin.status === 'active' && admins.filter(item => item.role === 'owner' && item.status === 'active').length === 1;
export const isSelf = (admin: Administrator, principal?: Principal) => Boolean(principal && (principal.identity_id ? admin.id === principal.identity_id : admin.login === principal.name));
