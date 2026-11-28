import { expect, it, vi } from 'vitest';
import { createApp, h, nextTick } from 'vue';
import { uiLanguage } from '@shared/uiText';
import UserDialog from './UserDialog.vue';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import type { Summary } from '../models';
import { createAppI18n } from '@shared/i18n';

it('defaults to no policies and hides servers until a policy is chosen', async () => {
  const json = vi.fn(async () => ({ items: [{ id: 'p', name: 'Basic',allowed_node_ids:['node'],connection_limit:1 }] }));
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(UserDialog, {nodes: [{id:'node',name:'Server',type:'native_hysteria',status:'active'}]}));
  app.use(createAppI18n('ru'));
  app.provide(adminContext, {json} as unknown as AdminSession);
  app.mount(host);
  try {
    await vi.waitFor(() => expect(document.body.textContent).toContain('Без политик'));
    expect(document.body.textContent).toContain('Политики доступа');
    expect(document.querySelector('.el-select .el-tag')?.textContent).toContain('Без политик');
    expect(document.querySelectorAll('.node-option-list input')).toHaveLength(0);
    const labels=[...document.querySelectorAll('.el-form-item__label')].map(el=>el.textContent);
    expect(labels).toEqual(['Имя','Логин пользователя','Название подключения','Политики доступа','Серверы']);
    expect(document.querySelector('.el-divider')).toBeNull();
    expect(json.mock.calls).toHaveLength(1);
    uiLanguage.value = 'en';
    await nextTick();
    expect(document.body.textContent).toContain('Connection name');
    expect(document.body.textContent).toContain('Selected connections: 0. Total limit: 0.');
    expect(document.body.textContent).toContain('The user will be created without connections.');
    expect(document.querySelector('.el-select .el-tag')?.textContent).toContain('No policies');
    expect(document.querySelector<HTMLInputElement>('input[name="connection_name"]')?.value).toBe('Default');
    uiLanguage.value = 'ru';
    await nextTick();
    expect(document.querySelector('.el-select .el-tag')?.textContent).toContain('Без политик');
  } finally { uiLanguage.value = 'ru'; app.unmount(); host.remove() }
});

it.each([0, 2, 3])('uses assigned nodes and remaining capacity with %i existing connections', async (used) => {
 const json=vi.fn(async()=>({allowed_node_ids:['one','two'],connection_limit:3,used_connections:used,creation_allowed:true}));
 const host=document.createElement('div');document.body.append(host);
 const app=createApp(()=>h(UserDialog,{nodes:['one','two','denied'].map(id=>({id,name:id,type:'native_hysteria',status:'active'})),summary:{user:{id:'u'},connections:[]} as unknown as Summary}));
 app.use(createAppI18n('ru'));app.provide(adminContext,{json} as unknown as AdminSession);app.mount(host);
 try{
  await vi.waitFor(()=>expect(document.querySelectorAll('.node-option-list input')).toHaveLength(2));
  const inputs=[...document.querySelectorAll<HTMLInputElement>('.node-option-list input')];
  expect(inputs.filter(i=>i.checked)).toHaveLength(Math.min(2,3-used));
  expect(document.querySelector('.node-option-list')?.textContent).not.toContain('denied');
  expect(document.body.textContent).toContain(`Можно добавить: ${3-used}`);
  expect(document.querySelector<HTMLButtonElement>('button[type="submit"]')?.disabled).toBe(used===3);
 }finally{app.unmount();host.remove()}
});

it('does not select servers after choosing a policy and submits a user without connections', async () => {
  const json = vi.fn(async (path: string, _options?: { body?: unknown }) => path === '/access-policies/choices'
    ? { items: [{ id: 'p', name: 'Basic', allowed_node_ids: ['node'], connection_limit: 1 }] }
    : { user: { id: 'user' }, results: [] });
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(UserDialog, { nodes: [{ id: 'node', name: 'Main', type: 'native_hysteria', status: 'active' }] }));
  app.use(createAppI18n('en')); app.provide(adminContext, { json } as unknown as AdminSession); app.mount(host);
  try {
    await vi.waitFor(() => expect(document.querySelector('.el-select.is-disabled')).toBeNull());
    (document.querySelector('.el-select__wrapper') as HTMLElement).click();
    await vi.waitFor(() => expect([...document.querySelectorAll('.el-select-dropdown__item')].some(item => item.textContent === 'Basic')).toBe(true));
    ([...document.querySelectorAll('.el-select-dropdown__item')].find(item => item.textContent === 'Basic') as HTMLElement).click();
    await vi.waitFor(() => expect(document.querySelectorAll('.node-option-list input')).toHaveLength(1));
    expect(document.querySelector<HTMLInputElement>('.node-option-list input')?.checked).toBe(false);
    expect(document.querySelector<HTMLInputElement>('input[name="connection_name"]')?.disabled).toBe(true);
    const name = document.querySelector<HTMLInputElement>('input[name="display_name"]')!;
    name.value = 'John'; name.dispatchEvent(new Event('input', { bubbles: true }));
    await nextTick();
    document.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await vi.waitFor(() => expect(json.mock.calls.some(([path]) => path === '/enrollments')).toBe(true));
    expect(json.mock.calls.find(([path]) => path === '/enrollments')?.[1]?.body).toMatchObject({ node_ids: [], connection_name: '', policy_ids: ['p'] });
  } finally { app.unmount(); host.remove(); uiLanguage.value = 'ru' }
});
