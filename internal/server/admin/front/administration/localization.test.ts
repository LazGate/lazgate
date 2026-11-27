import { afterEach, expect, it, vi } from 'vitest';
import { computed, createApp, h, nextTick } from 'vue';
import { readFileSync, readdirSync } from 'node:fs';
import { resolve } from 'node:path';
import { createRequire } from 'node:module';
import { createMemoryHistory, createRouter } from 'vue-router';
import { createAppI18n } from '@shared/i18n';
import adminRussian from '@shared/locales/ru.json';
const adminEnglish: Record<string,string> = Object.fromEntries(Object.keys(adminRussian).map(key => [key,key.slice(key.indexOf('\u0004') + 1)]));
import { uiLanguage, uiText } from '@shared/uiText';
import { serviceName, setServiceName } from '@shared/serviceName';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { auditActions, auditEntities, auditActionLabel, auditEntityLabel } from './auditModel';
import PoliciesPage from './PoliciesPage.vue';

const require = createRequire(resolve(process.cwd(), 'package.json'));
const { parse: parseSFC } = require('@vue/compiler-sfc') as typeof import('@vue/compiler-sfc');
const { parse: parseTemplate, NodeTypes } = require('@vue/compiler-dom') as typeof import('@vue/compiler-dom');

afterEach(() => { uiLanguage.value = 'ru'; });

it('catalogs every fixed label and leaves no untranslated template text or attributes', () => {
  uiLanguage.value = 'en';
  for (const [source, english] of Object.entries(adminEnglish)) expect(uiText(source), source).toBe(english);
  const root = resolve(process.cwd(), '../../admin/front') + '/';
  const files = ['Navigation.vue', ...['administration', 'users', 'dashboard'].flatMap(dir =>
    readdirSync(root + dir).filter(name => name.endsWith('.vue')).map(name => `${dir}/${name}`))];
  for (const file of files) {
    const source = readFileSync(root + file, 'utf8');
    for (const match of source.matchAll(/uiText\('([^']+)'[),]/g)) {
      expect(adminEnglish[match[1]!], `${file}: ${match[1]}`).toBeTruthy();
    }
    const { descriptor } = parseSFC(source);
    const ast = parseTemplate(descriptor.template!.content);
    function visit(node: typeof ast | (typeof ast.children)[number]) {
      if (node.type === NodeTypes.TEXT) expect(node.content, file).not.toMatch(/[А-Яа-яЁё]/);
      if (node.type === NodeTypes.ELEMENT) {
        for (const prop of node.props) {
          if (prop.type === NodeTypes.ATTRIBUTE) expect(prop.value?.content || '', file).not.toMatch(/[А-Яа-яЁё]/);
        }
      }
      if (node.type === NodeTypes.ROOT || node.type === NodeTypes.ELEMENT) node.children.forEach(visit);
    }
    visit(ast);
  }
});

it('localizes static audit catalogs reactively without translating service names or unknown values', () => {
  const original = serviceName.value;
  setServiceName('Политики доступа');
  try {
    const action = computed(() => auditActionLabel('admin.login'));
    const settings = computed(() => auditActionLabel('application.settings.update'));
    expect(action.value).toBe('Вход администратора');
    uiLanguage.value = 'en';
    expect(action.value).toBe('Administrator signed in');
    expect(settings.value).toBe('Settings updated for Политики доступа');
    expect(auditEntityLabel('application')).toBe('Политики доступа');
    expect(auditActionLabel('Политики доступа')).toBe('Политики доступа');
    expect(auditEntityLabel('Политики доступа')).toBe('Политики доступа');
    for (const key of Object.keys(auditActions).filter(key => key !== 'application.settings.update')) {
      expect(auditActionLabel(key)).toBe(adminEnglish[auditActions[key]!]);
    }
    for (const key of Object.keys(auditEntities).filter(key => key !== 'application')) {
      expect(auditEntityLabel(key)).toBe(adminEnglish[auditEntities[key]!]);
    }
    uiLanguage.value = 'ru';
    expect(action.value).toBe('Вход администратора');
  } finally { setServiceName(original); }
});

it('switches policy labels in place and preserves policy, server, and user names', async () => {
  const name = 'Сохранить';
  const json = vi.fn(async (path: string) => path === '/access-policies'
    ? { items: [{ id: 'p', name, allowed_node_ids: ['n'], connection_limit: -1, user_ids: ['u'] }] }
    : { nodes: [{ id: 'n', name }], users: [{ id: 'u', name }] });
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: PoliciesPage }] });
  await router.push('/');
  const host = document.createElement('div'); document.body.append(host);
  const i18n = createAppI18n('ru');
  const app = createApp(() => h(PoliciesPage));
  app.use(router); app.use(i18n);
  app.provide(adminContext, { json, can: () => true } as unknown as AdminSession);
  app.mount(host);
  try {
    await vi.waitFor(() => expect(host.textContent).toContain('Без ограничения'));
    i18n.global.locale.value = 'en';
    await nextTick();
    expect(host.textContent).toContain('Access policies');
    expect(host.textContent).toContain('Unlimited');
    expect(host.textContent).not.toContain('Без ограничения');
    expect(host.querySelector('tbody')?.textContent?.match(/Сохранить/g)).toHaveLength(3);
    expect(uiText("Policy \"{name}\" will be deleted and will no longer allow new connections. Existing connections will be preserved.", { name })).toContain('Policy "Сохранить"');
    i18n.global.locale.value = 'ru';
    await nextTick();
    expect(host.textContent).toContain('Без ограничения');
  } finally { app.unmount(); host.remove(); }
});
