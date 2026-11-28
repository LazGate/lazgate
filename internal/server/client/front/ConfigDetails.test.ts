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
      representation: { id: 'amnezia-conf', name: 'Amnezia', client: 'amnezia', kind: 'amnezia_conf', routing: false, subscription: false, qr: true, download: true, import_scheme: 'vpn' },
    }));
    app.provide(clientContext, { strong: ref(true), response, json: vi.fn().mockResolvedValue({ body: "configuration", import_url: importURL, content_type: "text/plain" }) } as unknown as ClientSession);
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

it.each([false, true])('downloads the selected Apple profile (strong session: %s)', async (strong) => {
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  const host = document.createElement('div'); document.body.append(host);
  const json = vi.fn().mockResolvedValue({ body: '<plist/>', content_type: 'application/x-apple-aspen-config' });
  const app = createApp(() => h(ConfigDetails, {
    connectionID: 'connection', profile: 'blocked-tg',
    representation: { id: 'apple-relay', client: 'apple-relay', name: 'Apple Network Relay', kind: 'apple_relay', routing: true, subscription: false, qr: false, download: true },
  }));
  app.provide(clientContext, { strong: ref(strong), json, response: vi.fn() } as unknown as ClientSession);
  app.use(createAppI18n('en')).mount(host);
  try {
    await vi.waitFor(() => expect(host.querySelector('.client-config-actions button:not([disabled])')).not.toBeNull());
    const buttons = host.querySelectorAll('.client-config-actions button');
    (buttons[buttons.length - 1] as HTMLButtonElement).click();
    expect(click).toHaveBeenCalledOnce();
    expect((click.mock.instances[0] as HTMLAnchorElement).getAttribute('href')).toBe(`/client/v1${strong ? '/session' : ''}/representations/connection/apple-relay/download?profile=blocked-tg`);
  } finally { app.unmount(); host.remove(); click.mockRestore() }
});

it('does not start QR generation when an export resolves after unmount', async () => {
  let resolve!: (value: unknown) => void;
  const json = vi.fn(() => new Promise(done => { resolve = done }));
  const response = vi.fn();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(ConfigDetails, { connectionID: 'connection', representation: { id: 'hy2-uri', name: 'Hysteria URI', client: 'hysteria', kind: 'hy2_uri', routing: false, subscription: false, qr: true, download: false } }));
  app.provide(clientContext, { strong: ref(false), json, response } as unknown as ClientSession);
  app.use(createAppI18n('en')).mount(host);
  await nextTick(); app.unmount(); host.remove();
  resolve({ body: 'test configuration', content_type: 'text/plain' });
  await Promise.resolve(); await nextTick();
  expect(response).not.toHaveBeenCalled();
});

it.each([
  ['sing-box-config', 'sing-box', 'singbox_json', ''],
 ['clash-mi-config', 'clash-mi', 'mihomo_yaml', 'clashmi://install-config?url=https%3A%2F%2Fexample.com'],
 ['karing-config', 'karing', 'singbox_json', 'karing://install-config?url=https%3A%2F%2Fexample.com'],
 ['v2box-config', 'v2box', 'xray_json', 'v2box://install-sub?url=https%3A%2F%2Fexample.com'],
  ['hiddify-awg', 'hiddify', 'singbox_json', 'hiddify://import/https://example.com/sub?a=1&b=2'],
  ['hiddify-subscription', 'hiddify', 'hy2_uri', 'hiddify://import/https://example.com/sub?a=1&b=2'],
  ['v2box-subscription', 'v2box', 'hy2_uri', 'v2box://install-sub?url=https%3A%2F%2Fexample.com'],
])('copies the URL but downloads the body for %s', async (id, client, kind, import_url) => {
  const subscription_url = 'https://example.com/sub?a=1&b=2';
  const body = ['singbox_json','xray_json'].includes(kind) ? '{"outbounds":[]}' : kind === 'mihomo_yaml' ? 'proxies: []\n' : kind === 'amnezia_conf' ? '[Interface]\n' : 'hy2://test@example.com';
  const writeText = vi.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
  const createURL = vi.fn().mockReturnValue('blob:test');
  vi.stubGlobal('URL', Object.assign(URL, { createObjectURL: createURL, revokeObjectURL: vi.fn() }));
  const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(ConfigDetails, { connectionID: 'connection', representation: { id, client, name: client, kind, routing: ['singbox_json','xray_json'].includes(kind), subscription: true, qr: false, download: true } }));
  app.provide(clientContext, { strong: ref(false), json: vi.fn().mockResolvedValue({ body, subscription_url, import_url, content_type: 'application/json' }) } as unknown as ClientSession);
  app.use(createAppI18n('en')).mount(host);
  try {
    await vi.waitFor(() => expect(host.querySelector('.client-config-actions .el-button:not([disabled])'), host.innerHTML).not.toBeNull());
    const buttons = [...host.querySelectorAll('.client-config-actions .el-button:not(a)')];
    (buttons[0] as HTMLButtonElement).click();
    expect(writeText).toHaveBeenCalledWith(subscription_url);
    (buttons[1] as HTMLButtonElement).click();
    const blob = createURL.mock.calls[0]?.[0] as Blob;
    expect(blob.size).toBe(new Blob([body]).size);
    expect(click).toHaveBeenCalledOnce();
    if (kind === 'mihomo_yaml') expect((click.mock.instances[0] as HTMLAnchorElement).download).toBe('vpn.yaml');
    if (kind === 'amnezia_conf') expect((click.mock.instances[0] as HTMLAnchorElement).download).toBe('vpn.conf');
    expect(host.querySelector('.el-alert')).toBeNull();
  } finally { app.unmount(); host.remove(); click.mockRestore(); vi.unstubAllGlobals() }
});
