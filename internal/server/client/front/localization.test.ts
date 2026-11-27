import { afterEach, describe, expect, it, vi } from 'vitest';
import { createApp, h, nextTick, ref, computed, type Component } from 'vue';
import { readFileSync } from 'node:fs';
import { createAppI18n } from '@shared/i18n';
import { uiLanguage, uiText } from '@shared/uiText';
import { browserPreferences, saveBrowserPreferences, type LanguagePreference, type ThemePreference } from '@shared/preferences';
import clientRussian from '@shared/locales/ru.json';
const clientEnglish: Record<string,string> = Object.fromEntries(Object.keys(clientRussian).map(key => [key,key.slice(key.indexOf('\u0004') + 1)]));
import { APIError } from '@shared/api';
import { profileDescription, useClientError } from './localization';
import { clientContext } from './context';
import type { ClientSession } from './session';
import type { ClientProfile, ClientSummary } from './model';
import ClientApp from './ClientApp.vue';
import ClientDialog from './ClientDialog.vue';
import AccessForm from './AccessForm.vue';
import ConfigDetails from './ConfigDetails.vue';

const cleanups: (() => void)[] = [];
afterEach(() => {
  cleanups.splice(0).forEach(cleanup => cleanup());
  saveBrowserPreferences({ language: 'system', theme: 'system' });
  uiLanguage.value = 'ru';
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

function summary(): ClientSummary {
  return {
    user: { id: 'user', username: 'username', display_name: 'Пользователь' },
    connections: [{ connection: { id: 'connection', node_id: 'node', name: 'Подключение', protocol: 'hysteria2', desired_status: 'active', applied_status: 'active', pending: true }, node: { id: 'node', name: 'Серверы' } }],
    configs: [],
    profiles: [{ id: 'profile', protocol: 'hysteria2', kind: 'hp_subscription', client: 'happ', status: 'active', slug: 'all', name: 'Подписки', description: "All internet traffic through VPN; local networks directly" }],
    nodes: [{ id: 'node', name: 'Серверы', status: 'active' }],
    policy: { connection_limit: 3, allowed_node_ids: ['node'] }, pin_enabled: true,
  };
}
function sessionStub() {
  const language = ref<LanguagePreference>('ru'), theme = ref<ThemePreference>('light');
  return {
    language, theme, preferences: computed(() => ({ language: language.value, theme: theme.value })), savePreferences: vi.fn(), saveLanguage: vi.fn(), summary: ref<ClientSummary | undefined>(summary()),
    strong: ref(true), challenge: ref({ start: 6, length: 8, expires_at: 9999999999, signature: 's' }),
    loading: ref(false), events: ref([]), start: vi.fn(), stop: vi.fn(), unlock: vi.fn(), resetChallenge: vi.fn(),
    authorize: vi.fn(), json: vi.fn(), response: vi.fn(), loadSummary: vi.fn(), logout: vi.fn(), rotateRecovery: vi.fn(),
  };
}
function mount(component: Component, props = {}, session = sessionStub(), system = false) {
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(component, props));
  const i18n = createAppI18n(system ? undefined : 'ru');
  app.use(i18n); app.provide(clientContext, session as unknown as ClientSession); app.mount(host);
  cleanups.push(() => { app.unmount(); host.remove() });
  async function language(value: 'ru' | 'en') {
    session.language.value = value; i18n.global.locale.value = value;
    await nextTick(); await nextTick();
  }
  return { host, session, language };
}
function input(name: string, value: string) {
  const element = document.querySelector<HTMLInputElement>(`input[name="${name}"]`)!;
  element.value = value; element.dispatchEvent(new Event('input', { bubbles: true }));
  return element;
}
function submit() { document.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) }
function button(text: string) { return [...document.querySelectorAll<HTMLButtonElement>('button')].find(el => el.textContent?.trim() === text)! }

describe('client localization', () => {
  it('expires locally and renews only after an explicit click, in both languages', async () => {
    vi.useFakeTimers();
    const stub = sessionStub();
    stub.challenge.value.expires_at = Math.floor(Date.now() / 1000) + 300;
    const { language } = mount(AccessForm, {}, stub);
    await vi.advanceTimersByTimeAsync(300000); await nextTick();
    expect(stub.resetChallenge).not.toHaveBeenCalled();
    expect(document.body.textContent).toContain('Срок задания истёк');
    expect(button('Получить новое задание')).toBeTruthy();
    expect(document.querySelector('input[name="access_check"]')).toBeNull();
    await language('en');
    expect(document.body.textContent).toContain('This challenge has expired');
    stub.resetChallenge.mockImplementation(async () => { stub.challenge.value = { start: 1, length: 8, expires_at: Math.floor(Date.now() / 1000) + 300, signature: 'new' } });
    button('Get a new challenge').click();
    await Promise.resolve(); await nextTick(); await nextTick();
    expect(stub.resetChallenge).toHaveBeenCalledTimes(1);
    expect(document.body.textContent).toContain('characters 2 through 5');
  });
  it('covers every Russian application literal, including worker and session failures', () => {
    for (const file of ['ClientApp.vue', 'ClientDialog.vue', 'AccessForm.vue', 'ConfigDetails.vue', 'session.ts', 'pow.worker.ts', 'localization.ts']) {
      const source = readFileSync(new URL(file, import.meta.url), 'utf8');
      for (const match of source.matchAll(/'((?:[^'\\]|\\.)*)'/g)) {
        const literal = match[1]!.replaceAll('\\n', '\n');
        if (/[А-Яа-яЁё]/.test(literal) && literal !== 'Русский') expect(clientEnglish[literal], `${file}: ${literal}`).toBeTruthy();
      }
    }
    uiLanguage.value = 'en';
    for (const [source, english] of Object.entries(clientEnglish)) expect(uiText(source)).toBe(english);
  });

  it('interpolates data without translating it or replacing placeholders inside values', () => {
    uiLanguage.value = 'en';
    expect(uiText("About {app}", { app: 'Подключение {app}' })).toBe('About Подключение {app}');
  });

  it('only translates default descriptions for built-in slugs and types', () => {
    uiLanguage.value = 'en';
    const profile = summary().profiles[0]!;
    expect(profileDescription(profile)).toBe('All internet traffic through VPN; local networks directly');
    expect(profileDescription({ ...profile, slug: 'blocked-tg', description: "Subscription with a routing profile" })).toBe('Subscription with a routing profile');
    expect(profileDescription({ ...profile, slug: 'blocked-social-ai', description: 'Telegram, Facebook, Instagram, WhatsApp, Pinterest, YouTube, ChatGPT, Codex, LinkedIn' })).toContain('Telegram, Facebook');
    for (const override of [{ slug: 'custom' }, { kind: 'custom' }, { client: 'custom' }, { protocol: 'custom' }, { description: "Copy" }]) {
      const custom = { ...profile, ...override } as ClientProfile;
      expect(profileDescription(custom)).toBe(custom.description);
    }
  });

  it('recomputes existing API errors and keeps error IDs intact', async () => {
    const i18n = createAppI18n('ru');
    const { error, errorText } = useClientError(i18n.global.t);
    error.value = new APIError(429, 'error-123');
    expect(errorText.value).toContain('Слишком много');
    i18n.global.locale.value = 'en'; await nextTick();
    expect(errorText.value).toBe('Too many attempts. Please try again later. Error ID: error-123');
  });

  it('switches the access challenge and existing failure without clearing the answer', async () => {
    const { session, language } = mount(AccessForm);
    session.unlock.mockRejectedValue(new Error('Code not accepted. Check the requested characters.'));
    const field = input('access_check', 'abcd'); submit();
    await vi.waitFor(() => expect(document.body.textContent).toContain('Код не принят.'));
    await language('en');
    expect(document.body.textContent).toContain('last two characters of your username, followed by the first two');
    expect(document.body.textContent).toContain('Code not accepted. Check the requested characters.');
    expect(field.value).toBe('abcd');
    expect(document.querySelector('input')).toBe(field);
  });

  it.each(['setup', 'login', 'recover', 'create', 'delete'] as const)('translates the %s dialog without remounting', async mode => {
    const { language } = mount(ClientDialog, { mode });
    await nextTick();
    const field = mode === 'delete' ? undefined : input(mode === 'create' ? 'connection_name' : 'password', 'Keep_123!');
    await language('en');
    const titles = { setup: 'Set password', login: 'Full access', recover: 'Access recovery', create: 'Create connection', delete: 'Delete connection' };
    expect(document.querySelector('.el-dialog__title')?.textContent).toBe(titles[mode]);
    if (field) { expect(field.value).toBe('Keep_123!'); expect(document.body.contains(field)).toBe(true) }
    if (mode === 'create') expect(document.querySelector('.node-option-list')?.textContent).toBe('Серверы');
    await language('ru');
    if (field) expect(field.value).toBe('Keep_123!');
  });

  it('updates visible validation but does not validate untouched fields on language change', async () => {
    const { language } = mount(ClientDialog, { mode: 'setup' }); await nextTick();
    await language('en'); expect(document.querySelector('.el-form-item__error')).toBeNull();
    input('password', 'short'); input('confirm', 'different'); submit();
    await vi.waitFor(() => expect(document.body.textContent).toContain('Passwords do not match'));
    await language('ru');
    await vi.waitFor(() => expect(document.body.textContent).toContain('Пароли не совпадают'));
    expect(document.body.textContent).toContain('Минимум 6 символов');
    expect(document.querySelector<HTMLInputElement>('input[name="password"]')?.value).toBe('short');
  });

  it('updates credential errors while preserving recovery input', async () => {
    const { session, language } = mount(ClientDialog, { mode: 'recover' }); await nextTick();
    session.authorize.mockRejectedValue(new APIError(401));
    input('password', 'Keep_123!'); input('confirm', 'Keep_123!'); input('recovery_code', 'Скопировать');
    submit(); await vi.waitFor(() => expect(document.body.textContent).toContain('Неверные данные'));
    await language('en');
    expect(document.body.textContent).toContain('Invalid sign-in or recovery credentials.');
    expect(document.querySelector<HTMLInputElement>('input[name="recovery_code"]')?.value).toBe('Скопировать');
  });

  it('renders English policy, status and descriptions while preserving names', async () => {
    const { session, language } = mount(ClientApp);
    await language('en');
    expect(document.querySelector('h1')?.textContent).toBe('User Пользователь');
    expect(document.title).toBe('User Пользователь');
    expect(document.body.textContent).toContain('You can create 2 more. Used: 1 of 3.');
    expect(document.body.textContent).toContain('The change has been saved');
    expect(document.body.textContent).toContain('Подключение · Серверы');
    expect(document.body.textContent).toContain('Подписки');
    expect(document.body.textContent).toContain('All internet traffic through VPN; local networks directly');
    session.summary.value!.policy.connection_limit = -1; await nextTick();
    expect(document.body.textContent).toContain('You can create unlimited connections. Current count: 1.');
    session.summary.value!.policy.connection_limit = 0; await nextTick();
    expect(document.body.textContent).toContain('Self-service connection creation is not allowed.');
  });

  it('saves browser language and theme before authentication without calling the account API', async () => {
    saveBrowserPreferences({ language: 'ru', theme: 'light' });
    const session = sessionStub(); session.strong.value = false; session.summary.value = undefined;
    mount(ClientApp, {}, session, true); await nextTick();
    const field = input('access_check', 'abcd');
    const controls = document.querySelectorAll<HTMLElement>('.preference-controls .el-select');
    controls[0]!.click();
    await vi.waitFor(() => expect([...document.querySelectorAll('[role="option"]')].some(el => el.textContent === 'English')).toBe(true));
    [...document.querySelectorAll<HTMLElement>('[role="option"]')].find(el => el.textContent === 'English')!.click();
    await vi.waitFor(() => expect(document.querySelector('h1')?.textContent).toBe('Access'));
    expect(browserPreferences.value).toEqual({ language: 'en', theme: 'light' });
    controls[1]!.click();
    await vi.waitFor(() => expect([...document.querySelectorAll('[role="option"]')].some(el => el.textContent === 'Dark')).toBe(true));
    [...document.querySelectorAll<HTMLElement>('[role="option"]')].find(el => el.textContent === 'Dark')!.click();
    await vi.waitFor(() => expect(browserPreferences.value.theme).toBe('dark'));
    expect(session.savePreferences).not.toHaveBeenCalled();
    expect(field.value).toBe('abcd'); expect(document.body.contains(field)).toBe(true);
  });

  it('saves both authenticated preferences directly from the user menu', async () => {
    const { session } = mount(ClientApp); await nextTick();
    document.querySelector<HTMLButtonElement>('button[aria-label="Действия пользователя"]')!.click();
    await vi.waitFor(() => expect(document.querySelector('.preference-controls-menu')).toBeTruthy());
    const controls = document.querySelectorAll<HTMLElement>('.preference-controls-menu .el-select');
    expect(controls).toHaveLength(2);
    controls[0]!.click();
    await vi.waitFor(() => expect([...document.querySelectorAll('[role="option"]')].some(el => el.textContent === 'English')).toBe(true));
    [...document.querySelectorAll<HTMLElement>('[role="option"]')].find(el => el.textContent === 'English')!.click();
    await vi.waitFor(() => expect(session.savePreferences).toHaveBeenCalledWith({ language: 'en', theme: 'light' }));
    expect(document.querySelector('.el-dialog')).toBeNull();
    expect(session.logout).not.toHaveBeenCalled(); expect(session.rotateRecovery).not.toHaveBeenCalled();
  });

  it('copies configuration content unchanged after switching languages', async () => {
    const session = sessionStub(); session.response.mockResolvedValue(new Response(JSON.stringify({ items: [] }), { headers: { 'Content-Type': 'application/json' } }));
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    const config = { id: 'config', connection_id: 'connection', name: 'Подключение', kind: 'amnezia_conf', client: 'amnezia', config: '# Скопировать\n[Interface]\nPrivateKey = unchanged' };
    const { language } = mount(ConfigDetails, { config, connectionID: 'connection' }, session);
    await vi.waitFor(() => expect(button('Скопировать')).toBeTruthy());
    await language('en'); button('Copy').click();
    await vi.waitFor(() => expect(writeText).toHaveBeenCalledWith(config.config));
    expect(button('Download .conf')).toBeTruthy();
    expect(session.response).toHaveBeenCalledTimes(1);
  });

  it('translates locally generated configuration errors reactively', async () => {
    const { language } = mount(ConfigDetails, { config: { id: 'bad', import_url: 'invalid', config: '', name: 'name' }, connectionID: 'connection' });
    await vi.waitFor(() => expect(document.body.textContent).toContain('Некорректная ссылка импорта'));
    await language('en'); expect(document.body.textContent).toContain('Invalid import URL');
  });

  it('downloads Apple relay profiles through the authenticated endpoint without requesting a QR code', async () => {
    const session = sessionStub();
    const config = { id: 'profile-id', connection_id: 'connection', name: 'Phone', kind: 'apple_relay', client: 'apple-relay', config: '<plist>identity</plist>' };
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      expect(this.getAttribute('href')).toBe('/client/v1/session/configs/profile-id/download');
    });
    const { language } = mount(ConfigDetails, { config, connectionID: 'connection' }, session);
    await language('en');
    await vi.waitFor(() => expect(button('Download .mobileconfig')).toBeTruthy());
    button('Download .mobileconfig').click();
    expect(click).toHaveBeenCalledTimes(1);
    expect(session.response).not.toHaveBeenCalled();
    expect(document.querySelector('.client-qr')).toBeNull();
    click.mockRestore();
  });

  it('preserves partial creation state and translates the failure on a language change', async () => {
    const { session, language } = mount(ClientDialog, { mode: 'create' }); await nextTick();
    session.json.mockResolvedValue({ partial: true });
    const field = input('connection_name', 'My-connection'); submit();
    await vi.waitFor(() => expect(document.body.textContent).toContain('Часть подключений не создана.'));
    await language('en');
    expect(document.body.textContent).toContain('Successfully created connections have been saved.');
    expect(field.readOnly).toBe(true); expect(field.value).toBe('My-connection');
    expect(session.json).toHaveBeenCalledTimes(1);
  });

  it('translates an open sign-out confirmation without triggering the action', async () => {
    const { session, language } = mount(ClientApp); await nextTick();
    document.querySelector<HTMLButtonElement>('button[aria-label="Действия пользователя"]')!.click();
    await vi.waitFor(() => expect([...document.querySelectorAll('[role="menuitem"]')].some(el => el.textContent === 'Выйти')).toBe(true));
    [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')].find(el => el.textContent === 'Выйти')!.click();
    await vi.waitFor(() => expect(document.querySelector('.el-dialog__title')?.textContent).toBe('Выйти?'));
    await language('en');
    expect(document.querySelector('.el-dialog__title')?.textContent).toBe('Sign out?');
    expect(button('Sign out')).toBeTruthy(); expect(session.logout).not.toHaveBeenCalled();
  });

  it('keeps a pending password submission and its inputs through language switching', async () => {
    const { session, language } = mount(ClientDialog, { mode: 'login' }); await nextTick();
    let finish!: () => void;
    session.authorize.mockReturnValue(new Promise<void>(resolve => { finish = resolve }));
    const field = input('password', 'Keep_123!'); submit();
    await vi.waitFor(() => expect(session.authorize).toHaveBeenCalledTimes(1));
    await language('en');
    expect(field.value).toBe('Keep_123!'); expect(field.disabled).toBe(true);
    expect(button('Sign in').classList.contains('is-loading')).toBe(true);
    finish(); await nextTick();
    expect(session.authorize).toHaveBeenCalledTimes(1);
  });
});
