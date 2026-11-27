import { createAPI } from '@shared/api';

export interface Session { csrf_token: string; refresh_after?: string }
export interface PasswordChange { must_change_password: true; password_change_token: string }
export interface Enrollment { invite_token: string; invite_code: string; login: string; display_name: string; password: string }

export function createAuthService(prefix: string, storage: Storage = localStorage) {
  const request = createAPI(`${prefix}/api/v1`);
  const csrfKey = `laz_admin_csrf:${prefix}`;
  const refreshKey = `laz_admin_refresh_after:${prefix}`;
  return {
    login: (login: string, password: string, signal?: AbortSignal) => request<Session | PasswordChange>('/auth/login', { login, password }, signal),
    enroll: (input: Enrollment, signal?: AbortSignal) => request<Session>('/auth/enroll-admin', input, signal),
    changePassword: (token: string, password: string, signal?: AbortSignal) => request<Session>('/auth/change-password', { password_change_token: token, new_password: password }, signal),
    save(session: Session) {
      if (!session.csrf_token) throw new Error('Missing CSRF token');
      storage.setItem(csrfKey, session.csrf_token);
      if (session.refresh_after) storage.setItem(refreshKey, session.refresh_after);
      else storage.removeItem(refreshKey);
    },
    clear() { storage.removeItem(csrfKey); storage.removeItem(refreshKey) },
  };
}

export const validPassword = (value: string) => value.length >= 6 && /[A-Za-z]/.test(value) && /\d/.test(value) && /[^A-Za-z0-9]/.test(value);
