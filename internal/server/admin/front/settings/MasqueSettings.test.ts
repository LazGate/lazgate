import { expect, it } from 'vitest';
import { createApp, h, nextTick, reactive } from 'vue';
import { createAppI18n } from '@shared/i18n';
import MasqueSettings from './MasqueSettings.vue';

it.each(['ru', 'en'] as const)('hides dependent proxy fields and retains their values (%s)', async language => {
  const model = reactive({ settings: {
    tcp: { enabled: true, connect_timeout_secs: 10 },
    udp: { enabled: true, connect_timeout_secs: 15 },
    ip: { enabled: true, ipv4_pool: '10.80.0.0/24', ipv6_pool: 'fd80::/64', mtu: 1280, offload: true },
  } });
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(MasqueSettings, { model, active: 'proxy', errors: {} }));
  app.use(createAppI18n(language)); app.mount(host);
  try {
    const count = () => host.querySelectorAll('.el-form-item').length;
    expect(count()).toBe(9);
    model.settings.tcp.enabled = false; await nextTick();
    expect(count()).toBe(8);
    model.settings.udp.enabled = false; await nextTick();
    expect(count()).toBe(7);
    model.settings.ip.enabled = false; await nextTick();
    expect(count()).toBe(3);
    model.settings.tcp.enabled = model.settings.udp.enabled = model.settings.ip.enabled = true;
    await nextTick();
    expect(count()).toBe(9);
    expect(model.settings.tcp.connect_timeout_secs).toBe(10);
    expect(model.settings.udp.connect_timeout_secs).toBe(15);
    expect(model.settings.ip).toEqual({ enabled: true, ipv4_pool: '10.80.0.0/24', ipv6_pool: 'fd80::/64', mtu: 1280, offload: true });
  } finally { app.unmount(); host.remove() }
});
