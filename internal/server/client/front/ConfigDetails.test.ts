import { describe, expect, it, vi } from 'vitest';
import { createApp, h, nextTick, ref } from 'vue';
import { createAppI18n } from '@shared/i18n';
import ConfigDetails from './ConfigDetails.vue';
import { clientContext } from './context';
import type { ClientSession } from './session';

describe('config import link', () => {
  it.each([
    ['javascript:alert(1)', false],
    ['https://example.com', false],
    ['vpn://config', true],
    ['', true],
  ])('validates %j before rendering a link', async (importURL, valid) => {
    const response = vi.fn().mockResolvedValue(new Response(JSON.stringify({ items: [] }), {
      headers: { 'Content-Type': 'application/json' },
    }));
    const host = document.createElement('div');
    document.body.append(host);
    const app = createApp(() => h(ConfigDetails, {
      connectionID: 'connection-1',
      config: { id: 'config-1', connection_id: 'connection-1', name: 'Config', kind: 'vpn', client: '', config: '', import_url: importURL },
    }));
    app.provide(clientContext, { strong: ref(true), response } as unknown as ClientSession);
    app.use(createAppI18n('ru')).mount(host);
    try {
      await nextTick();
      await vi.waitFor(() => expect(host.querySelector('.client-config-details')).not.toBeNull());
      expect(host.querySelector('a')?.getAttribute('href') ?? null).toBe(valid && importURL ? importURL : null);
      expect(response).toHaveBeenCalledTimes(valid ? 1 : 0);
      expect(host.querySelector('.el-alert') !== null).toBe(!valid);
    } finally {
      app.unmount(); host.remove();
    }
  });
});
