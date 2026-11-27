import { afterEach, describe, expect, it, vi } from 'vitest';
import { createAuthService, validPassword } from './service';

afterEach(() => { vi.unstubAllGlobals(); localStorage.clear() });

describe('admin authentication', () => {
  it('preserves the existing prefix-scoped CSRF and refresh contract', () => {
    const service = createAuthService('/fa-random');
    service.save({ csrf_token: 'csrf', refresh_after: 'later' });
    expect(localStorage.getItem('laz_admin_csrf:/fa-random')).toBe('csrf');
    expect(localStorage.getItem('laz_admin_refresh_after:/fa-random')).toBe('later');
    service.save({ csrf_token: 'new' });
    expect(localStorage.getItem('laz_admin_refresh_after:/fa-random')).toBeNull();
    service.clear(); expect(localStorage.length).toBe(0);
  });

  it('does not store credentials or password-change tokens', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"must_change_password":true,"password_change_token":"temporary"}')));
    await createAuthService('/admin').login('owner', 'secret');
    expect(localStorage.length).toBe(0);
  });

  it('keeps the existing password complexity rules', () => {
    expect(validPassword('abc1!x')).toBe(true);
    for (const value of ['abc1!', 'abcdef', '12345!', 'abc123']) expect(validPassword(value)).toBe(false);
  });
});
