import { afterEach, describe, expect, it, vi } from 'vitest';
import { readFileSync, readdirSync } from 'node:fs';
import { createRequire } from 'node:module';
import { resolve } from 'node:path';
import type * as TypeScript from 'typescript';
import type { RootNode, TemplateChildNode } from '@vue/compiler-dom';
import { computed, createApp, h, nextTick, reactive, ref } from 'vue';
import { ElForm, type FormInstance } from 'element-plus';
import { uiLanguage, uiText } from '@shared/uiText';
import settingsRussian from '@shared/locales/ru.json';
const settingsEnglish: Record<string,string> = Object.fromEntries(Object.keys(settingsRussian).map(key => [key,key.slice(key.indexOf('\u0004') + 1)]));
import ddnsRussian from '@shared/locales/ru.json';
const ddnsEnglish: Record<string,string> = Object.fromEntries(Object.keys(ddnsRussian).map(key => [key,key.slice(key.indexOf('\u0004') + 1)]));
import preflightRussian from '@shared/locales/ru.json';
const preflightEnglish: Record<string,string> = Object.fromEntries(Object.keys(preflightRussian).map(key => [key,key.slice(key.indexOf('\u0004') + 1)]));
import { createAppI18n } from '@shared/i18n';
import { amneziaErrors, amneziaObfuscationGroups, amneziaSections, cpsError } from './amnezia';
import { hysteriaErrors, hysteriaSections, outboundFields } from './hysteria';
import { hysteriaHelp } from './hysteriaHelp';
import { sectionDocumentation } from './documentation';
import { bandwidthUnits, durationUnits } from './quantity';
import { fieldError, hysteriaPayload, type Field } from './model';
import { settingsChanges } from './review';
import SettingField from './SettingField.vue';
import SectionSteps from './SectionSteps.vue';

const require = createRequire(resolve(process.cwd(), 'package.json'));
const ts: typeof TypeScript = require('typescript');
const { parse, NodeTypes }: typeof import('@vue/compiler-dom') = require('@vue/compiler-dom');

afterEach(() => { uiLanguage.value = 'ru'; vi.unstubAllGlobals() });

describe('settings localization', () => {
  it('uses clear English terminology and distinguishes credentials from users', () => {
    uiLanguage.value = 'en';
    expect(uiText("Server domain name")).toBe('Server domain name');
    expect(uiText("Detect destination domain (sniffing)")).toBe('Detect destination domain (sniffing)');
    expect(uiText("HTTP listen address")).toBe('HTTP listen address');
    expect(uiText("Initial stream receive window, bytes")).toBe('Initial stream receive window, bytes');
    expect(uiText('Username')).toBe('Username');
    expect(uiText("User")).toBe('User');
    uiLanguage.value = 'ru';
    expect(uiText('Username')).toBe('Пользователь');
  });
  it('keeps every Russian source literal covered and translates static template text at render time', () => {
    const root = resolve(process.cwd(), '../../admin/front/settings');
    const check = (source: string) => {
      const ast = ts.createSourceFile('source.ts', source, ts.ScriptTarget.Latest, true);
      const visit = (node: TypeScript.Node) => {
        if ((ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) && /[А-Яа-яЁё]/.test(node.text)) {
          expect(settingsEnglish[node.text] || ddnsEnglish[node.text] || preflightEnglish[node.text], node.text).toBeTruthy();
        }
        ts.forEachChild(node, visit);
      };
      visit(ast);
    };
    for (const name of readdirSync(root).filter(name => /\.(ts|vue)$/.test(name) && !name.endsWith('.test.ts'))) {
      const source = readFileSync(resolve(root, name), 'utf8');
      if (name.endsWith('.ts')) { check(source); continue }
      check(source.match(/<script[^>]*>([\s\S]*?)<\/script>/)![1]!);
      const template = source.slice(source.indexOf('<template>') + 10, source.lastIndexOf('</template>'));
      const walk = (node: RootNode | TemplateChildNode) => {
        if (node.type === NodeTypes.TEXT) expect(node.content, name).not.toMatch(/[А-Яа-яЁё]/);
        if (node.type === NodeTypes.INTERPOLATION) check(node.content.loc.source);
        for (const prop of node.type === NodeTypes.ELEMENT ? node.props : []) {
          if (prop.type === NodeTypes.ATTRIBUTE && prop.value) expect(prop.value.content, name).not.toMatch(/[А-Яа-яЁё]/);
          if (prop.type === NodeTypes.DIRECTIVE && prop.exp) check(prop.exp.loc.source);
        }
        if (node.type === NodeTypes.ELEMENT || node.type === NodeTypes.ROOT) for (const child of node.children) walk(child);
      };
      walk(parse(template));
    }
  });
  it('covers every schema label, generated description, option, group, unit and documentation link', () => {
    uiLanguage.value = 'en';
    const sections = [...amneziaSections, ...hysteriaSections];
    const fields = [...sections.flatMap(section => section.fields), ...outboundFields(0)];
    const sources = [
      ...sections.map(section => section.title),
      ...fields.flatMap(field => [field.label, field.description, ...field.options?.map(option => option.label) || []]),
      ...Object.values(amneziaObfuscationGroups), ...Object.values(hysteriaHelp),
      ...[...bandwidthUnits, ...durationUnits].map(unit => unit.label),
      ...sections.flatMap(section => [true, false].flatMap(awg => sectionDocumentation(awg, section.id).map(link => link.label))),
    ].filter((source): source is string => Boolean(source));
    for (const source of sources) {
      if (/[А-Яа-яЁё]/.test(source)) expect(settingsEnglish[source], source).toBeTruthy();
      expect(uiText(source), source).not.toMatch(/[А-Яа-яЁё]/);
    }
    for (const [source, translation] of Object.entries(settingsEnglish)) {
      expect(translation, source).not.toMatch(/[А-Яа-яЁё]/);
      expect(translation.match(/\{\w+\}/g) || []).toEqual(source.match(/\{\w+\}/g) || []);
    }
  });

  it('updates mounted labels, help, options, steps and units without changing input data', async () => {
    vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }));
    vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} });
    const model = reactive({ name: 'Сеть', route_mode: 'include', speed: '10 mbps' });
    const field = ref<Field>({ path: 'name', label: "Public address", description: hysteriaHelp.endpoint_host });
    const i18n = createAppI18n('ru');
    const host = document.createElement('div'); document.body.append(host);
    const app = createApp(() => h('div', [
      h(ElForm, { model }, () => h(SettingField, { field: field.value, model, errors: {} })),
      h(SectionSteps, { sections: amneziaSections, active: 'main', errors: new Map() }),
    ]));
    app.use(i18n).mount(host);
    try {
      expect(host.textContent).toContain('Публичный адрес');
      i18n.global.locale.value = 'en'; await nextTick(); await nextTick();
      expect(host.textContent).toContain('Public address');
      expect(host.textContent).toContain('General settings');
      expect(host.querySelector('[aria-label="Help: Public address"]')).not.toBeNull();
      expect(host.querySelector('input')?.value).toBe('Сеть');
      field.value = amneziaSections.find(section => section.id === 'routes')!.fields[0]!;
      await nextTick();
      expect(host.textContent).toContain('Only specified networks');
      expect(model.route_mode).toBe('include');
      field.value = { path: 'speed', label: "Download limit per client", type: 'bandwidth' };
      await nextTick();
      expect(host.textContent).toContain('Mbps');
      expect(host.querySelector('[aria-label="Unit: Download limit per client"]')).not.toBeNull();
      i18n.global.locale.value = 'ru'; await nextTick(); await nextTick();
      expect(host.textContent).toContain('Мбит/с');
      expect(model).toEqual({ name: 'Сеть', route_mode: 'include', speed: '10 mbps' });
    } finally { app.unmount(); host.remove() }
  });

  it('refreshes an already visible validation error when switching languages', async () => {
    const model = reactive({ host: '' });
    const field: Field = { path: 'host', label: "Public address", required: true };
    const form = ref<FormInstance>();
    const i18n = createAppI18n('ru');
    const host = document.createElement('div'); document.body.append(host);
    const app = createApp(() => h(ElForm, { ref: form, model }, () => h(SettingField, { field, model, errors: {} })));
    app.use(i18n).mount(host);
    try {
      await form.value!.validate().catch(() => false);
      await vi.waitFor(() => expect(host.textContent).toContain('Заполните поле'));
      i18n.global.locale.value = 'en';
      await nextTick();
      await vi.waitFor(() => expect(host.textContent).toContain(uiText("This field is required")));
      i18n.global.locale.value = 'ru';
      await vi.waitFor(() => expect(host.textContent).toContain('Заполните поле'));
    } finally { app.unmount(); host.remove() }
  });

  it('reactively translates validation and leaves interpolated invalid values intact', () => {
    const field: Field = { path: 'port', label: "Public UDP port", type: 'number', min: 1, max: 65535 };
    const message = computed(() => fieldError(field, { port: 0 }));
    expect(message.value).toBe('Введите целое число от 1 до 65535');
    uiLanguage.value = 'en';
    expect(message.value).toBe('Enter an integer from 1 to 65535');
    expect(fieldError({ ...field, required: true }, { port: '' })).toBe(uiText("This field is required"));
    expect(cpsError('<b 0x123>')).toBe('The hex string must contain an even number of characters');
    const invalid = 'Сеть';
    const errors = amneziaErrors({ endpoint_host: '', server_ipv4: '', prefix: 24, timings: {}, route_mode: 'include', route_networks: invalid, ipv6_mode: 'off' });
    expect(errors.route_networks).toBe(`Invalid network: ${invalid}`);
    expect(errors.endpoint_host).toBe('Enter an IP address or domain without a scheme, port or path');
    const hysteria = hysteriaErrors({ endpoint_host: '', settings: { obfs: { type: 'off' }, quic: {}, resolver: { type: 'system' }, sniff: {}, bandwidth: {}, masquerade: { type: 'off', headers: '{}' }, outbounds: [] } });
    for (const error of Object.values(hysteria)) expect(error).not.toMatch(/[А-Яа-яЁё]/);
    expect(() => hysteriaPayload({ settings: { acl_rules: '', masquerade: { headers: '[]' } } })).toThrow('HTTP headers must be a JSON object');
  });

  it('updates existing review states but never translates user strings that match catalog keys', () => {
    const changes = settingsChanges({ name: 'Да', enabled: false, password: 'secret', empty: '' }, { name: 'Нет', enabled: true, password: 'new-secret', empty: 'Не задано' });
    const display = computed(() => changes.map(change => [change.before, change.after]));
    expect(display.value[1]).toEqual(['Нет', 'Да']);
    uiLanguage.value = 'en';
    expect(display.value).toEqual([['Да', 'Нет'], ['No', 'Yes'], ['Set', 'Changed'], ['Not set', 'Не задано']]);
    uiLanguage.value = 'ru';
    expect(display.value[2]).toEqual(['Задано', 'Изменено']);
  });
});
