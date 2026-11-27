import { describe, expect, it } from 'vitest';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createMemoryHistory, createRouter } from 'vue-router';
import Navigation from './Navigation.vue';
import { adminContext } from './context';
import { createAdminSession } from './session';
import { createAppI18n } from '@shared/i18n';

describe('server navigation menu', () => {
  async function render(path: string, privileged: boolean, mode: 'horizontal' | 'vertical') {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }] });
    await router.push(path);
    const session = createAdminSession('/admin');
    if (privileged) session.principal.value = { identity_id: 'admin-1', name: 'Admin', role: 'owner', permissions: ['audit:read', 'settings:write'] };
    const app = createSSRApp(() => h(Navigation, { mode }));
    app.provide(adminContext, session);
    app.use(router).use(createAppI18n('ru'));
    return renderToString(app);
  }
  it('offers the same working sections on desktop and mobile', async () => {
    for (const mode of ['horizontal', 'vertical'] as const) {
      const html = await render('/nodes/node-1/settings', true, mode);
      for (const label of ['Обзор', 'Пользователи', 'Серверы', 'Каскады', 'Журнал', 'Администрирование']) expect(html).toContain(label);
      expect(html).not.toContain('Конфигурации');
      expect(new DOMParser().parseFromString(html, 'text/html').querySelector('.el-menu-item.is-active')?.textContent).toBe('Серверы');
    }
  });
  it('selects the journal on deep operation routes and hides restricted administration', async () => {
    const html = await render('/nodes/operations/op-1', false, 'vertical');
    expect(new DOMParser().parseFromString(html, 'text/html').querySelector('.el-menu-item.is-active')?.textContent).toBe('Журнал');
    expect(html).not.toContain('Администрирование');
  });
  it.each([
    ['/cascades','Каскады'],['/cascades/new','Каскады'],['/cascades/cascade-1/edit','Каскады'],
    ['/', 'Обзор'], ['/users', 'Пользователи'], ['/user/user-1/deleted-connections', 'Пользователи'],
    ['/users/deleted', 'Пользователи'], ['/administration', 'Администрирование'], ['/administration/admins', 'Администрирование'], ['/administration/invites', 'Администрирование'],
    ['/administration/settings', 'Администрирование'], ['/administration/policies', 'Администрирование'], ['/administration/audit', 'Администрирование'],
  ])('selects the section for %s', async (path, label) => {
    const html = await render(path, true, 'vertical');
    expect(new DOMParser().parseFromString(html, 'text/html').querySelector('.el-menu-item.is-active')?.textContent).toBe(label);
  });
});
