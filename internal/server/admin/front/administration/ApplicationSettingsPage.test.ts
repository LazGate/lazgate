import { expect, it, vi } from 'vitest';
import { createApp, h, nextTick } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { createAppI18n } from '@shared/i18n';
import ApplicationSettingsPage from './ApplicationSettingsPage.vue';

it('validates required integer telemetry fields and updates the offline threshold', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
  const settings = { name: 'LazGate', blank_page_html: '', telemetry_retention_days: 14, availability_retention_days: 30, traffic_retention_days: 30, telemetry_interval_seconds: 30, heartbeat_interval_seconds: 20, monitoring_countries: [], monitoring_interval_minutes: 30 };
  const json = vi.fn((_path: string, _options?: unknown) => Promise.resolve({ settings, deployment: {} }));
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: ApplicationSettingsPage }] });
  await router.push('/'); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(ApplicationSettingsPage));
  const i18n = createAppI18n('ru');
  app.use(router); app.use(i18n);
  app.provide(adminContext, { json, can: () => true } as unknown as AdminSession);
  app.mount(host);
  try {
    await vi.waitFor(() => expect(host.textContent).toContain('60 сек.'));
    i18n.global.locale.value = 'en';
    await nextTick();
    expect(host.textContent).toContain('60 seconds');
    expect(host.textContent).toContain('Data retention');
    expect(host.textContent).not.toMatch(/[А-Яа-яЁё]/);
    expect(host.querySelector<HTMLInputElement>('input')?.value).toBe('LazGate');
    i18n.global.locale.value = 'ru';
    await nextTick();
    const fields = host.querySelectorAll<HTMLInputElement>('.el-input-number input');
    expect(fields.length).toBe(5);
    const change = async (value: string) => {
      const input = fields[4]!;
      input.value = value;
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.dispatchEvent(new Event('change', { bubbles: true }));
      input.dispatchEvent(new Event('blur', { bubbles: true }));
      await nextTick();
    };
    await change('7');
    await vi.waitFor(() => expect(host.textContent).toContain('21 сек.'));
    for (const value of ['', '0', '-2', '5.5', '3601']) {
      await change(value);
      await vi.waitFor(() => expect(host.querySelector('.el-form-item__error')?.textContent).toContain('Целое число от 5 до 3600 секунд'));
      expect(host.textContent).not.toContain('считается недоступным.');
      host.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
      await new Promise(resolve => setTimeout(resolve, 25));
      expect(json).toHaveBeenCalledTimes(1);
    }
    await change('30');
    await vi.waitFor(() => expect(host.textContent).toContain('90 сек.'));
    host.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await vi.waitFor(() => expect(json).toHaveBeenCalledTimes(2));
    expect(json.mock.calls[1]).toEqual(['/application-settings', expect.objectContaining({ method: 'PUT', body: { ...settings, heartbeat_interval_seconds: 30 } })]);
    i18n.global.locale.value = 'en';
    await nextTick();
    await change('0');
    await vi.waitFor(() => expect(host.querySelector('.el-form-item__error')?.textContent).toContain('An integer from 5 to 3600 seconds'));
  } finally { app.unmount(); host.remove(); vi.unstubAllGlobals(); }
});
