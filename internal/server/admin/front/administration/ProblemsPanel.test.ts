import { afterEach, expect, it, vi } from 'vitest';
import { createApp, h } from 'vue';
import { createRouter, createMemoryHistory } from 'vue-router';
import { createAppI18n } from '@shared/i18n';
import { adminContext } from '../context';
import { createAdminSession } from '../session';
import ProblemsPanel from './ProblemsPanel.vue';
import type { Problem } from './problems';
const cleanups: (() => void)[] = [];
afterEach(() => { cleanups.splice(0).forEach(f => f()); vi.restoreAllMocks() });
async function mount(language: 'en' | 'ru', owner = true) {
  const item: Problem = { id: 'problem', kind: 'background', subject: 'telemetry_cleanup', detail: 'disk full', state: 'active', first_ms: 1, last_ms: 2, count: 3, closed_ms: 0, closed_by: '', resolution: '' };
  const session = createAdminSession('/admin');
  session.principal.value = { identity_id: 'admin', name: 'Admin', role: owner ? 'owner' : 'viewer', permissions: [] };
  const json = vi.spyOn(session, 'json').mockImplementation(async (_path, options) => {
    if (options?.method === 'POST') return {} as never;
    return { items: [item], has_more: false } as never;
  });
  const host = document.createElement('div'); document.body.append(host);
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: ProblemsPanel }] }); await router.push('/');
  const app = createApp(() => h(ProblemsPanel));app.provide(adminContext, session);app.use(router).use(createAppI18n(language));app.mount(host);
  cleanups.push(() => { app.unmount(); host.remove() });
  await vi.waitFor(() => expect(host.querySelector('.problem-title')).toBeTruthy());
  expect(host.querySelector('.problem-open')?.textContent).toContain(language === 'ru' ? 'Подробнее' : 'Details');
  expect(host.querySelector('.problem-title')?.classList.contains('is-link')).toBe(true);
  expect(host.querySelector('.problem-open')?.closest('td')).not.toBe(host.querySelector('.problem-title')?.closest('td'));
  host.querySelector<HTMLButtonElement>('.problem-open')!.click();
  await vi.waitFor(() => expect(document.body.textContent).toContain('disk full'));
  return { json };
}
it.each(['ru', 'en'] as const)('shows cause, guidance, repetitions and confirms manual closure (%s)', async language => {
  const { json } = await mount(language);
  const find = (name: string) => [...document.querySelectorAll<HTMLButtonElement>('button')].find(b => b.textContent?.trim() === name)!;
  const label = language === 'ru' ? 'Закрыть вручную' : 'Close manually';
  find(label).click();
  await vi.waitFor(() => expect(document.querySelector('.el-dialog form')).toBeTruthy());
  expect(document.querySelector('.el-dialog')?.textContent).toContain(language === 'ru' ? 'Закрыть проблему вручную?' : 'Close this problem manually?');
  expect(document.querySelector('.el-dialog')?.textContent).toContain(language === 'ru' ? 'Это не устраняет причину ошибки.' : 'This does not fix the underlying cause.');
  expect(json).toHaveBeenCalledTimes(1);
  document.querySelector<HTMLButtonElement>('.el-dialog button[type="submit"]')!.click();
  await vi.waitFor(() => expect(json).toHaveBeenCalledWith('/system/problems/problem/close', expect.objectContaining({ method: 'POST' })));
  await vi.waitFor(() => expect(json).toHaveBeenCalledTimes(3));
});
it('keeps details read-only for viewers', async () => {
  await mount('en', false);
  expect(document.body.textContent).not.toContain('Close manually');
});
