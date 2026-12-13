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
import type { ClientEvent, ClientProfile, ClientSummary } from './model';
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
    connection_groups: [{ id: 'group', name: 'Подключение', connection_ids: ['connection'] }],
    user: { id: 'user', username: 'username', display_name: 'Пользователь' },
    connections: [{ connection: { id: 'connection', node_id: 'node', name: 'Подключение', protocol: 'hysteria2', desired_status: 'active', applied_status: 'active', pending: true }, node: { id: 'node', name: 'Серверы' } }],
    profiles: [{ id: 'profile', client: 'happ', status: 'active', slug: 'all', name: 'Подписки', description: "All internet traffic through VPN; local networks directly" }],
    nodes: [{ id: 'node', name: 'Серверы', status: 'active' }],
    policy: { connection_limit: 3, allowed_node_ids: ['node'] }, pin_enabled: true,
  };
}
function sessionStub() {
  const language = ref<LanguagePreference>('ru'), theme = ref<ThemePreference>('light');
  return {
    language, theme, preferences: computed(() => ({ language: language.value, theme: theme.value })), savePreferences: vi.fn(), saveLanguage: vi.fn(), summary: ref<ClientSummary | undefined>(summary()),
    strong: ref(true), challenge: ref({ start: 6, length: 8, expires_at: 9999999999, signature: 's' }),
    loading: ref(false), events: ref<ClientEvent[]>([]), start: vi.fn(), stop: vi.fn(), unlock: vi.fn(), resetChallenge: vi.fn(),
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
    for (const override of [{ slug: 'custom' }, { description: "Copy" }]) {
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
    const field = mode === 'create' || mode === 'delete' ? undefined : input('password', 'Keep_123!');
    if (mode === 'create') expect(document.querySelector('.connection-name-select [role="combobox"]')).toBeTruthy();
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
    session.summary.value!.representations = { [session.summary.value!.connections[0]!.connection.id]: [{ id: 'happ-subscription', client: 'happ', name: 'Happ', kind: 'hy2_uri', routing: true, subscription: true, qr: true, download: false }] };
    await language('en');
    expect(document.querySelector('h1')?.textContent).toBe('Configurations');
    expect(document.title).toBe('Configurations · Пользователь');
    expect(document.querySelector('.user-menu-name')?.textContent).toBe('Пользователь');
    expect(document.body.textContent).toContain('The change has been saved');
    expect(document.body.textContent).toContain('Серверы');
    expect(document.body.textContent).toContain('Подписки');
    expect(document.body.textContent).toContain('All internet traffic through VPN; local networks directly');
    const previous = location.href;
    history.replaceState(null,'','#management');
    window.dispatchEvent(new Event('hashchange'));
    await nextTick();
    history.replaceState(null,'',previous);
    expect(document.body.textContent).toContain('You can create 2 more. Used: 1 of 3.');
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
    session.json.mockResolvedValue({ body: config.config, content_type: 'text/plain' });
    const { language } = mount(ConfigDetails, { representation: { id: config.kind === 'apple_relay' ? 'apple-relay' : 'amnezia-native-conf', kind: config.kind, download: true, qr: false }, connectionID: 'connection' }, session);
    await vi.waitFor(() => expect(button('Скопировать')).toBeTruthy());
    await language('en'); await vi.waitFor(() => expect(button('Copy')).toBeTruthy()); button('Copy').click();
    await vi.waitFor(() => expect(writeText).toHaveBeenCalledWith(config.config));
    expect(button('Download .conf')).toBeTruthy();
    expect(session.response).not.toHaveBeenCalled();
  });

  it('translates locally generated configuration errors reactively', async () => {
    const session = sessionStub(); session.json.mockResolvedValue({ body: 'configuration', import_url: 'invalid' });
    const { language } = mount(ConfigDetails, { representation: { id: 'amnezia-vpn', download: true, qr: true }, connectionID: 'connection' }, session);
    await vi.waitFor(() => expect(document.body.textContent).toContain('Некорректная ссылка импорта'));
    await language('en'); expect(document.body.textContent).toContain('Invalid import URL');
  });

  it('downloads Apple relay profiles through the authenticated endpoint without requesting a QR code', async () => {
    const session = sessionStub();
    const config = { id: 'profile-id', connection_id: 'connection', name: 'Phone', kind: 'apple_relay', client: 'apple-relay', config: '<plist>identity</plist>' };
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      expect(this.getAttribute('href')).toBe('/client/v1/session/representations/connection/apple-relay/download');
    });
    session.json.mockResolvedValue({ body: config.config, content_type: 'text/plain' });
    const { language } = mount(ConfigDetails, { representation: { id: config.kind === 'apple_relay' ? 'apple-relay' : 'amnezia-native-conf', kind: config.kind, download: true, qr: false }, connectionID: 'connection' }, session);
    await language('en');
    await vi.waitFor(() => expect(button('Download .mobileconfig')).toBeTruthy());
    button('Download .mobileconfig').click();
    expect(click).toHaveBeenCalledTimes(1);
    expect(session.response).not.toHaveBeenCalled();
    expect(document.querySelector('.client-qr')).toBeNull();
    click.mockRestore();
  });

  it('preserves the selected group and retries a saved server after a queue failure across a language change', async () => {
    const stub = sessionStub();
    const data = stub.summary.value!;
    data.connection_groups![0]!.name = 'Phone';
    data.connections[0]!.connection.name = 'Phone';
    data.nodes.push({ id: 'two', name: 'Second', status: 'active' }, { id: 'three', name: 'Third', status: 'active' });
    data.policy.allowed_node_ids.push('two', 'three');
    stub.json.mockResolvedValueOnce({ partial: true, connections: [
      { node: { id: 'two', name: 'Second' }, status: 'created' },
      { node: { id: 'three', name: 'Third' }, status: 'error' },
    ] }).mockResolvedValueOnce({ partial: false });
    stub.loadSummary.mockImplementationOnce(async () => {
      for (const [id, name] of [['two', 'Second'], ['three', 'Third']]) {
        data.connections.push({
          connection: { ...data.connections[0]!.connection, id: 'connection-' + id, node_id: id!, pending: true },
          node: { id: id!, name: name! },
        });
      }
    });
    const { session, language } = mount(ClientDialog, { mode: 'create' }, stub);
    await nextTick();
    document.querySelector<HTMLElement>('.connection-name-select .el-select__wrapper')!.click();
    const getOption = () => [...document.querySelectorAll<HTMLElement>('.el-select-dropdown__item')].find(item => item.textContent?.trim() === 'Phone');
    await vi.waitFor(() => expect(getOption()).toBeDefined());
    getOption()!.click();
    await nextTick();
    submit();
    await vi.waitFor(() => expect(document.body.textContent).toContain('Часть подключений не создана.'));
    await language('en');
    expect(document.body.textContent).toContain('Successfully created connections have been saved.');
    expect(document.querySelector('.form-error li')?.textContent).toBe('Third');
    expect(document.querySelector<HTMLInputElement>('.connection-name-select input')?.disabled).toBe(true);
    expect(session.json.mock.calls[0]?.[1].body).toMatchObject({ group_id: 'group', connection_name: 'Phone', node_ids: ['two', 'three'] });
    const options = [...document.querySelectorAll<HTMLLabelElement>('.node-option-list label')];
    expect(options.map(option => option.textContent?.trim())).toEqual(['Third']);
    expect(options[0]?.querySelector('input')?.checked).toBe(true);
    submit();
    await vi.waitFor(() => expect(session.json.mock.calls[1]?.[1].body)
      .toMatchObject({ group_id: 'group', connection_name: 'Phone', node_ids: ['three'] }));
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

it('puts All servers first and selects it before alphabetized individual servers', async () => {
  const stub = sessionStub();
  const first = stub.summary.value!.connections[0]!;
  first.node.name = 'Zebra';
  stub.summary.value!.connections.push({ ...first, node: { id: 'second-node', name: 'Alpha' }, connection: { ...first.connection, id: 'second' } });
  stub.summary.value!.connection_groups = [{ id: 'group', name: 'Devices', connection_ids: ['connection', 'second'] }];
  const { host } = mount(ClientApp, {}, stub);
  await nextTick();
  const connections = [...host.querySelectorAll<HTMLInputElement>('input[type="radio"]')].filter(input => ['all', 'connection', 'second'].includes(input.value));
  expect(connections.map(input => input.value)).toEqual(['all', 'second', 'connection']);
  expect(connections[0]!.checked).toBe(true);
  const help = host.querySelector<HTMLButtonElement>('.client-server-label button')!;
  expect(help.classList.contains('field-help')).toBe(true);
  help.click();
  await nextTick();
  expect(document.body.textContent).toContain('Для протокола MASQUE и для приложений «Hysteria: ручная настройка» и AmneziaVPN');
  await vi.waitFor(() => expect(document.body.textContent).toContain('«Все серверы» — это подписка'));
  expect(document.body.textContent).toContain('При обновлении подписки на конкретный сервер обновляются только его настройки.');
});

it('loads representations only on expansion and reuses them within the same selection', async () => {
  const stub = sessionStub();
  const manual = { id: 'hy2-uri', client: 'hysteria', name: 'Hysteria URI', kind: 'hy2_uri', routing: false, subscription: false, qr: true, download: true };
  const happ = { ...manual, id: 'happ-subscription', client: 'happ', name: 'Happ', routing: true, subscription: true };
  stub.summary.value!.connections.push({ ...stub.summary.value!.connections[0]!, connection: { ...stub.summary.value!.connections[0]!.connection, id: 'second', name: 'Second' } });
  stub.summary.value!.connection_groups![0]!.connection_ids.push('second');
  stub.summary.value!.representations = { connection: [manual, happ], second: [manual, happ] };
  stub.json.mockResolvedValue({ body: 'test configuration', content_type: 'text/plain' });
  stub.response.mockImplementation(async () => new Response(JSON.stringify({ items: [] }), { headers: { 'Content-Type': 'application/json' } }));
  const { host } = mount(ClientApp, {}, stub);
  await nextTick();
  const disclosure = () => host.querySelector<HTMLButtonElement>('.client-subscriptions .el-collapse-item__header')!;
  const choose = async (value: string) => { host.querySelector<HTMLInputElement>(`input[type="radio"][value="${value}"]`)!.click(); await nextTick() };
  await choose('connection');
  await choose('hy2-uri');
  expect(disclosure().getAttribute('aria-expanded')).toBe('false');
  expect(stub.json).not.toHaveBeenCalled(); expect(stub.response).not.toHaveBeenCalled();
  disclosure().click();
  await vi.waitFor(() => expect(stub.response).toHaveBeenCalledTimes(1));
  expect(stub.json).toHaveBeenCalledTimes(1);
  expect(host.querySelector('.client-config-actions')?.textContent).toContain('.txt');
  disclosure().click(); await nextTick(); disclosure().click(); await nextTick();
  expect(stub.json).toHaveBeenCalledTimes(1); expect(stub.response).toHaveBeenCalledTimes(1);
  await choose('happ-subscription');
  expect(disclosure().getAttribute('aria-expanded')).toBe('false');
  expect(host.querySelector('.client-config-details')).toBeNull();
  expect(stub.json).toHaveBeenCalledTimes(1);
  disclosure().click(); await vi.waitFor(() => expect(stub.response).toHaveBeenCalledTimes(2));
  expect(host.querySelector('.client-config-actions')?.textContent).not.toContain('.txt');
  expect(stub.json.mock.calls[1]?.[1].body).toMatchObject({ representation: 'happ-subscription', profile: 'all', connection_id: 'connection' });
  await choose('second');
  expect(disclosure().getAttribute('aria-expanded')).toBe('false');
  expect(host.querySelector('.client-config-details')).toBeNull();
  expect(stub.json).toHaveBeenCalledTimes(2);
  disclosure().click(); await vi.waitFor(() => expect(stub.response).toHaveBeenCalledTimes(3));
  expect(stub.json.mock.calls[2]?.[1].body.connection_id).toBe('second');
});

it('shows localized Apple Relay installation and removal instructions without app downloads', async () => {
  const stub = sessionStub();
  stub.summary.value!.representations = { connection: [{
    id: 'apple-relay', client: 'apple-relay', name: 'Apple Network Relay', kind: 'apple_relay', routing: false, subscription: false, qr: false, download: true,
  }] };
  const { host, language } = mount(ClientApp, {}, stub);
  await nextTick();
  host.querySelector<HTMLButtonElement>('.client-app-help .el-collapse-item__header')!.click();
  await nextTick();
  expect(host.querySelector('.apple-relay-help')?.textContent).toContain('Профиль загружен');
  expect(host.querySelector('.apple-relay-help')?.textContent).toContain('удалите его профиль');
  expect(host.querySelector('a[href*="apps.apple.com"]')).toBeNull();
  expect(stub.json).not.toHaveBeenCalled();
  await language('en');
  expect(host.querySelector('.apple-relay-help')?.textContent).toContain('Profile Downloaded');
  expect(host.querySelector('.apple-relay-help')?.textContent).toContain('remove its profile');
  expect(host.querySelector('.apple-relay-help')?.textContent).not.toContain('Профиль загружен');
});

it('keeps download links specific to the selected application', async () => {
  const stub = sessionStub();
  stub.summary.value!.representations = { connection: ['happ', 'amnezia', 'hiddify'].map(client => ({
    id: ({ happ: 'happ-subscription', amnezia: 'amnezia-vpn', hiddify: 'hiddify-subscription' } as Record<string, string>)[client]!, client, name: client, kind: 'hy2_uri', routing: false, subscription: true, qr: true, download: true,
  })) };
  const { host } = mount(ClientApp, {}, stub);
  await nextTick();
  const links = () => [...host.querySelectorAll<HTMLAnchorElement>('.client-app-links a')].map(a => a.href);
  expect(links()).toEqual([
    'https://happ.su/',
    'https://apps.apple.com/us/app/happ-proxy-utility/id6504287215',
    'https://play.google.com/store/apps/details?id=com.happproxy',
    'https://github.com/Happ-proxy/happ-desktop/releases',
    'https://github.com/Happ-proxy/happ-android/releases',
  ]);
  host.querySelector<HTMLInputElement>('input[type="radio"][value="amnezia-vpn"]')!.click();
  await nextTick();
  expect(links()).toEqual([
    'https://amnezia.org/',
    'https://apps.apple.com/us/app/amneziavpn/id1600529900',
    'https://play.google.com/store/apps/details?id=org.amnezia.vpn',
    'https://github.com/amnezia-vpn/amnezia-client/releases',
    'https://amnezia.org/downloads',
  ]);
  host.querySelector<HTMLInputElement>('input[type="radio"][value="hiddify-subscription"]')!.click();
  await nextTick();
  expect(links()).toEqual([
    'https://hiddify.com/app/',
    'https://apps.apple.com/us/app/hiddify-proxy-vpn/id6596777532',
    'https://play.google.com/store/apps/details?id=app.hiddify.com',
    'https://app.hiddify.com/windows',
    'https://github.com/hiddify/hiddify-app/releases',
  ]);
});

it.each([
  ['hiddify', 'hiddify-subscription', 'https://hiddify.com/app/', false],
  ['sing-box', 'sing-box-config', 'https://sing-box.sagernet.org/clients/', true],
 ['v2box', 'v2box-config', 'https://v2box.app/', true],
])('shows the selected client website and its own profiles: %s', async (client, id, website, routing) => {
  const stub = sessionStub();
  stub.summary.value!.representations = { connection: [{ id, client, name: client, kind: 'hy2_uri', routing, subscription: true, qr: true, download: true }] };
  stub.summary.value!.profiles.push({ ...stub.summary.value!.profiles[0]!, id: 'own-profile', client, slug: 'own', name: 'Own profile' });
  const { host } = mount(ClientApp, {}, stub);
  await nextTick();
  expect(host.querySelector(`a[href="${website}"]`)).not.toBeNull();
  expect(host.querySelector('a[href="https://happ.su/"]')).toBeNull();
  const titles = host.querySelector('.client-subscriptions')!.textContent;
  if (routing) { expect(titles).toContain('Own profile'); expect(host.querySelectorAll('.client-profile-title')).toHaveLength(1) }
  else { expect(host.querySelectorAll('.client-profile-title')).toHaveLength(0) }
});

it('opens a group subscription for one server and clears it when switching to that server', async () => {
  const stub = sessionStub();
  const choice = { id: 'happ-subscription', client: 'happ', name: 'Happ', kind: 'hy2_uri', routing: true, subscription: true, qr: true, download: false, import_scheme: 'happ' };
  const subscription_url = 'https://example.test/export-group/fixture?protocol=hysteria2';
  stub.summary.value!.representations = { connection: [{ ...choice, group: choice }] };
  stub.json.mockResolvedValue({ body: '', subscription_url, import_url: 'happ://add/' + subscription_url });
  stub.response.mockImplementation(async () => new Response(JSON.stringify({ items: ['data:image/png;base64,AAAA'] }), { headers: { 'Content-Type': 'application/json' } }));
  const writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
  const { host, language } = mount(ClientApp, {}, stub);
  await language('en');
  host.querySelector<HTMLInputElement>('input[value="all"]')!.click();
  await nextTick();
  host.querySelector<HTMLButtonElement>('.client-subscriptions .el-collapse-item__header')!.click();
  await vi.waitFor(() => expect(host.querySelector('a[href^="happ:"]')).not.toBeNull());
  expect(stub.json.mock.calls[0]?.[1].body).toMatchObject({ group_id: 'group', protocol: 'hysteria2' });
  expect(stub.response.mock.calls[0]?.[1].body).toEqual(stub.json.mock.calls[0]?.[1].body);
  expect(host.querySelector('.client-config-actions')?.textContent).not.toContain('Download');
  button('Copy').click();
  expect(writeText).toHaveBeenCalledWith(subscription_url);
  host.querySelector<HTMLInputElement>('input[value="connection"]')!.click();
  await nextTick();
  expect(host.querySelector('.client-config-actions')).toBeNull();
  expect(host.querySelector('.client-qr')).toBeNull();
});

it('switches from all servers to the first MASQUE server and keeps the shared help', async () => {
  const stub = sessionStub();
  const data = stub.summary.value!;
  const first = data.connections[0]!;
  for (const id of ['Zebra', 'Alpha']) {
    data.connections.push({ node: { id, name: id }, connection: { ...first.connection, id, node_id: id, protocol: 'masque' } });
    data.connection_groups![0]!.connection_ids.push(id);
  }
  const { host } = mount(ClientApp, {}, stub);
  await nextTick();
  const radio = (value: string) => host.querySelector<HTMLInputElement>(`input[type="radio"][value="${value}"]`);
  radio('all')!.click();
  await nextTick();
  expect(radio('all')!.checked).toBe(true);
  radio('masque')!.click();
  await nextTick();
  expect(radio('all')).toBeNull();
  expect(radio('Alpha')!.checked).toBe(true);
  expect(host.querySelector('.client-server-label button')).not.toBeNull();
  radio('hysteria2')!.click();
  await nextTick();
  expect(radio('all')).not.toBeNull();
});

it('requires full access even for a direct statistics or management fragment', async () => {
  const stub = sessionStub();
  stub.strong.value=false;
  const previous = location.href;
  try {
    history.replaceState(null,'','#statistics');
    const {host}=mount(ClientApp,{},stub);
    await nextTick();
    expect(host.querySelector('nav')?.querySelectorAll('a')).toHaveLength(1);
    expect(host.querySelector('h1')?.textContent).toBe('Конфигурации');
    history.replaceState(null,'','#management');
    window.dispatchEvent(new Event('hashchange'));
    await nextTick();
    expect(host.querySelector('h1')?.textContent).toBe('Конфигурации');
    expect(stub.json).not.toHaveBeenCalled();
  } finally { history.replaceState(null,'',previous) }
});

it('loads a rolling day only after opening statistics and moves by a whole period', async () => {
  const stub=sessionStub();
  const day=86400000, to=Date.now();
  stub.json.mockImplementation(async (path:string)=>{
    const end=Number(new URL(path,'https://example.test').searchParams.get('to_ms'))||to;
    return {from_ms:end-day,to_ms:end,width_ms:3600000,cutoff_ms:to-30*day,detail_cutoff_ms:to-14*day,points:[]};
  });
  const previous=location.href;
  try {
    const {host}=mount(ClientApp,{},stub);
    await nextTick();
    expect(stub.json).not.toHaveBeenCalled();
    history.replaceState(null,'','#statistics');
    window.dispatchEvent(new Event('hashchange'));
    await nextTick();await nextTick();
    expect(stub.json).toHaveBeenCalledWith('/session/traffic?range=24h',expect.anything(),'strong');
    const click=async (label:string)=>{
      host.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`)!.click();
      await nextTick();await nextTick();
    };
    await click('Предыдущий период');
    expect(stub.json.mock.calls.at(-1)?.[0]).toBe('/session/traffic?range=24h&to_ms='+(to-day));
    await click('Следующий период');
    expect(stub.json.mock.calls.at(-1)?.[0]).toBe('/session/traffic?range=24h');
    stub.strong.value=false; await nextTick();
    expect(host.querySelector('h1')?.textContent).toBe('Конфигурации');
  } finally { history.replaceState(null,'',previous) }
});

it.each([[true, 'Полный доступ'], [false, 'Задать пароль']] as const)('opens the appropriate access dialog from the basic user menu (password set: %s)', async (enabled, label) => {
  const stub = sessionStub();
  stub.strong.value = false;
  stub.summary.value!.pin_enabled = enabled;
  const { host } = mount(ClientApp, {}, stub);
  await nextTick();
  expect(host.querySelector('main')?.textContent).not.toContain(label);
  expect(host.querySelector('.client-app-header .preference-controls')).toBeNull();
  expect(host.querySelectorAll('.user-menu .el-icon svg')).toHaveLength(2);
  host.querySelector<HTMLButtonElement>('button[aria-label="Действия пользователя"]')!.click();
  const menuItem = () => [...document.querySelectorAll<HTMLElement>('[role="menuitem"]')].find(item => item.textContent === label);
  await vi.waitFor(() => expect(menuItem()).toBeTruthy());
  expect(document.querySelectorAll('.preference-controls-menu .el-select')).toHaveLength(2);
  menuItem()!.click();
  await vi.waitFor(() => expect(document.querySelector('.el-dialog__title')?.textContent).toBe(label));
});

it('counts actual unread events, ignoring empty session resets and events read while open', async () => {
  const { host, session } = mount(ClientApp);
  const badge = () => host.querySelector<HTMLElement>('.el-badge__content');
  const event = (id: string) => ({ id, message:'Test', created_at_ms:1000 });
  session.events.value = [];
  await nextTick();
  await vi.waitFor(() => expect(badge()).toBeNull());
  session.events.value = [event('1'), event('2')];
  await nextTick();
  expect(badge()?.textContent).toBe('2');
  const bell = host.querySelector<HTMLButtonElement>('button[aria-label="События"]')!;
  bell.click();
  await vi.waitFor(() => expect(badge()).toBeNull());
  session.events.value = [...session.events.value,event('3')];
  await nextTick();
  bell.click();
  await vi.waitFor(() => expect(bell.getAttribute('aria-expanded')).toBe('false'));
  session.events.value = [...session.events.value,event('4')];
  await nextTick();
  expect(badge()?.textContent).toBe('1');
  session.events.value = [];
  await nextTick();
  await vi.waitFor(() => expect(badge()).toBeNull());
});

it.each(['statistics', 'management'])('keeps configurations after upgrading access with an old #%s link', async section => {
  const previous = location.href;
  try {
    history.replaceState(null, '', '#' + section);
    const stub = sessionStub();
    stub.strong.value = false;
    const { host } = mount(ClientApp, {}, stub);
    await nextTick();
    expect(location.hash).toBe('#configurations');
    stub.strong.value = true;
    await nextTick();
    expect(host.querySelector('h1')?.textContent).toBe('Конфигурации');
    expect(stub.json).not.toHaveBeenCalled();
  } finally { history.replaceState(null, '', previous) }
});

it('preserves a private link when restoring an existing full session', async () => {
  const previous = location.href;
  try {
    history.replaceState(null, '', '#management');
    const stub = sessionStub();
    stub.strong.value = false;
    const summary = stub.summary.value;
    stub.summary.value = undefined;
    const { host } = mount(ClientApp, {}, stub);
    await nextTick();
    stub.summary.value = summary;
    stub.strong.value = true;
    await nextTick();
    expect(location.hash).toBe('#management');
    expect(host.querySelector('h1')?.textContent).toBe('Управление');
  } finally { history.replaceState(null, '', previous) }
});
