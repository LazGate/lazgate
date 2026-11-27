import { expect, it, vi } from 'vitest';
import { createApp, h, nextTick, ref } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createAppI18n } from '@shared/i18n';
import { applyPreferences, browserPreferences, type UserPreferences } from '@shared/preferences';
import { uiLanguage } from '@shared/uiText';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import InstallPage from './InstallPage.vue';

vi.mock('element-plus', async importOriginal => {
  const original = await importOriginal<typeof import('element-plus')>();
  return { ...original,
    ElSelect: { props: ['modelValue', 'disabled'], emits: ['update:modelValue'], setup: (props: any, { emit, slots }: any) => () => h('select', { value: props.modelValue, disabled: props.disabled, onChange: (event: Event) => emit('update:modelValue', (event.target as HTMLSelectElement).value) }, slots.default?.()) },
    ElOption: { props: ['label', 'value'], setup: (props: any) => () => h('option', { value: props.value }, props.label) },
  };
});

it('saves the header language, switches the installer live and reports save failures', async () => {
  const defaults = document.createElement('script'); defaults.id = 'hysteria-defaults'; defaults.textContent = '{}'; document.body.append(defaults);
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/nodes/install/:protocol', component: InstallPage }] });
  await router.push('/nodes/install/amnezia'); await router.isReady();
  const preferences = ref<UserPreferences>({ language: 'ru', theme: 'dark' });
  applyPreferences(preferences.value);
  const savePreferences = vi.fn(async (value: UserPreferences) => { preferences.value = value; applyPreferences(value) });
  const i18n = createAppI18n();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(InstallPage)); app.use(router); app.use(i18n);
  app.provide(adminContext, { preferences, savePreferences, can: () => true } as unknown as AdminSession);
  app.mount(host);
  const settle = async () => { for (let i = 0; i < 5; i++) await nextTick() };
  try {
    expect(host.querySelector('h1')?.textContent).toBe('Установить AmneziaWG');
    const name = host.querySelector<HTMLInputElement>('input')!;
    name.value = 'Логи VPN'; name.dispatchEvent(new Event('input'));
    host.querySelector<HTMLButtonElement>('button[type="submit"]')!.click();
    await vi.waitFor(() => expect(host.textContent).toContain('Введите пароль'));
    const select = host.querySelector<HTMLSelectElement>('.preference-controls select')!;
    select.value = 'en'; select.dispatchEvent(new Event('change')); await settle();
    expect(savePreferences).toHaveBeenCalledWith({ language: 'en', theme: 'dark' });
    const theme = host.querySelectorAll<HTMLSelectElement>('.preference-controls select')[1]!;
    theme.value = 'light'; theme.dispatchEvent(new Event('change')); await settle();
    expect(savePreferences).toHaveBeenLastCalledWith({ language: 'en', theme: 'light' });
    expect(host.querySelector('h1')?.textContent).toBe('Install AmneziaWG');
    expect(host.textContent).toContain('SSH access to the server');
    expect(host.textContent).toContain('Settings');
    expect(host.textContent).toContain('Review');
    await vi.waitFor(() => expect(host.textContent).toContain('Enter a password'));
    expect(name.value).toBe('Логи VPN');
    savePreferences.mockRejectedValueOnce(new Error('network'));
    select.value = 'ru'; select.dispatchEvent(new Event('change')); await settle();
    expect(host.textContent).toContain(i18n.global.t("The request failed. Please try again."));
    expect(preferences.value).toEqual({ language: 'en', theme: 'light' });
    expect(select.disabled).toBe(false);
    select.value = 'ru'; select.dispatchEvent(new Event('change')); await settle();
    expect(host.querySelector('h1')?.textContent).toBe('Установить AmneziaWG');
    expect(host.querySelector('.form-error')).toBeNull();
  } finally { app.unmount(); applyPreferences(browserPreferences.value); host.remove(); defaults.remove(); uiLanguage.value = 'ru' }
});
