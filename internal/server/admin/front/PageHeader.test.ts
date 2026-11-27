import { describe, expect, it, vi } from 'vitest';
import { createApp, h, nextTick } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import PageHeader from './PageHeader.vue';
import { createAppI18n } from '@shared/i18n';

describe('page header', () => {
  it('has no breadcrumb, refreshes the page and preserves the parent operation filter', async () => {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/:pathMatch(.*)*', component: { template: '<div />' } }] });
    await router.push('/nodes/operations/op-1?node=node-1');
    const journal = { path: '/nodes/operations', query: { node: 'node-1' } };
    const refresh = vi.fn();
    const host = document.createElement('div');
    document.body.append(host);
    const app = createApp(() => h(PageHeader, {
      title: 'Обновление Hysteria2', back: journal, refresh: true, onRefresh: refresh,
    }));
    app.use(router).use(createAppI18n('ru')).mount(host);
    try {
      expect(host.querySelector('h1')?.textContent).toBe('Обновление Hysteria2');
      expect(host.querySelector('.el-breadcrumb')).toBeNull();
      expect(host.querySelectorAll('button[aria-label="Обновить"]')).toHaveLength(1);
      host.querySelector<HTMLButtonElement>('button[aria-label="Обновить"]')!.click();
      expect(refresh).toHaveBeenCalledOnce();
      host.querySelector('.el-page-header__back')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
      await vi.waitFor(() => expect(router.currentRoute.value.fullPath).toBe('/nodes/operations?node=node-1'));
      await nextTick();
    } finally {
      app.unmount(); host.remove();
    }
  });
});
