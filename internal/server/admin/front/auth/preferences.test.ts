import { expect, it, vi } from 'vitest';
import { createApp, h, nextTick } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createAppI18n } from '@shared/i18n';
import { browserPreferences, saveBrowserPreferences, resolvedTheme } from '@shared/preferences';
import { authContext, type AuthContext } from './context';
import AuthView from './AuthView.vue';

vi.mock('element-plus', async importOriginal => {
  const original = await importOriginal<typeof import('element-plus')>();
  return { ...original,
    ElSelect: { props: ['modelValue', 'disabled'], emits: ['update:modelValue'], setup: (props: any, { emit, slots }: any) => () => h('select', { value: props.modelValue, disabled: props.disabled, onChange: (event: Event) => emit('update:modelValue', (event.target as HTMLSelectElement).value) }, slots.default?.()) },
    ElOption: { props: ['label', 'value'], setup: (props: any) => () => h('option', { value: props.value }, props.label) },
  };
});

it('uses browser language and appearance on sign-in without submitting credentials', async () => {
  const previous = { ...browserPreferences.value };
  saveBrowserPreferences({ language: 'ru', theme: 'light' });
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/login', name: 'login', component: AuthView }] });
  await router.push('/login'); await router.isReady();
  const login = vi.fn(), enter = vi.fn();
  const app = createApp(() => h(AuthView)); app.use(router); app.use(createAppI18n());
  app.provide(authContext, { name: 'LazGate', service: { login, clear: vi.fn() }, enter } as unknown as AuthContext);
  const host = document.createElement('div'); document.body.append(host); app.mount(host);
  const settle = async () => { for (let i = 0; i < 5; i++) await nextTick() };
  try {
    await settle();
    const password = host.querySelector<HTMLInputElement>('#admin-password')!;
    password.value = 'Keep_123!'; password.dispatchEvent(new Event('input'));
    const [language, theme] = host.querySelectorAll<HTMLSelectElement>('.auth-preferences select');
    language!.value = 'en'; language!.dispatchEvent(new Event('change')); await settle();
    expect(browserPreferences.value).toEqual({ language: 'en', theme: 'light' });
    expect(host.textContent).toContain('Sign in');
    theme!.value = 'dark'; theme!.dispatchEvent(new Event('change')); await settle();
    expect(browserPreferences.value).toEqual({ language: 'en', theme: 'dark' });
    expect(resolvedTheme.value).toBe('dark');
    language!.value = 'system'; language!.dispatchEvent(new Event('change')); await settle();
    expect(browserPreferences.value).toEqual({ language: 'system', theme: 'dark' });
    expect(password.value).toBe('Keep_123!');
    expect(login).not.toHaveBeenCalled(); expect(enter).not.toHaveBeenCalled();
  } finally { app.unmount(); host.remove(); saveBrowserPreferences(previous) }
});
