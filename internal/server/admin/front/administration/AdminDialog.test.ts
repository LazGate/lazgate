import { afterEach, expect, it, vi } from 'vitest';
import { createApp, h, nextTick, ref } from 'vue';
import { createAppI18n } from '@shared/i18n';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import type { Administrator } from './model';
import AdminDialog from './AdminDialog.vue';

const cleanups: (() => void)[] = [];
afterEach(() => { cleanups.splice(0).forEach(f => f()); vi.restoreAllMocks() });
const target: Administrator = { id: 'target', login: 'ops', display_name: '', role: 'admin', status: 'active', must_change_password: false, online: true, last_seen_at: '', created_at: '' };
function mount(language: 'ru' | 'en', self = false) {
  const json = vi.fn(async () => ({ temporary_password: 'Test-generated-password1!' })), close = vi.fn(), saved = vi.fn();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(AdminDialog, { admin: target, mode: 'password', lastOwner: false, onClose: close, onSaved: saved }));
  app.use(createAppI18n(language));
  app.provide(adminContext, { principal: ref({ identity_id: self ? 'target' : 'owner' }), json, notify: vi.fn() } as unknown as AdminSession);
  app.mount(host);
  cleanups.push(() => { app.unmount(); host.remove() });
  return { json, close, saved };
}
const button = (text: string) => [...document.querySelectorAll<HTMLButtonElement>('button')].find(el => el.textContent?.trim() === text)!;

it.each(['ru', 'en'] as const)('generates a password after confirmation and shows it once (%s)', async language => {
  const { json, saved, close } = mount(language);
  await nextTick();
  expect(document.querySelector('input[type="password"]')).toBeNull();
  button(language === 'ru' ? 'Сбросить пароль' : 'Reset password').click();
  await vi.waitFor(() => expect(document.querySelectorAll('.el-dialog').length).toBe(2));
  const dialogs = [...document.querySelectorAll('.el-dialog')];
  const confirm = dialogs[1]!.querySelector<HTMLButtonElement>('button[type="submit"]')!;
  confirm.click();
  await vi.waitFor(() => expect(saved).toHaveBeenCalledTimes(1));
  expect(json).toHaveBeenCalledWith('/admins/target/reset-password', expect.objectContaining({ method: 'POST', body: {} }));
  expect(close).not.toHaveBeenCalled();
  expect(document.body.textContent).toContain('Test-generated-password1!');
  expect(document.body.textContent).toContain(language === 'ru' ? 'посмотреть этот пароль повторно нельзя' : 'cannot view this password again');
  expect(button(language === 'ru' ? 'Скопировать' : 'Copy')).toBeTruthy();
  expect(button(language === 'ru' ? 'Сбросить пароль' : 'Reset password')).toBeUndefined();
});

it('keeps explicit current/new password entry for changing your own password', async () => {
  mount('en', true); await nextTick();
  expect(document.querySelector('input[name="current_password"]')).toBeTruthy();
  expect(document.querySelector('input[name="password"]')).toBeTruthy();
});
