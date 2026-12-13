import { expect, it, vi } from 'vitest';
import { createApp, h, ref } from 'vue';
import { createMemoryHistory, createRouter } from 'vue-router';
import { adminContext } from '../context';
import type { AdminSession } from '../session';
import { createAppI18n } from '@shared/i18n';
import DashboardPage from './DashboardPage.vue';

vi.mock('@shared/TrafficChart.vue', () => ({ __esModule: true, default: { props: ['buckets'], template: '<div data-testid="traffic-chart">{{ JSON.stringify(buckets) }}</div>' } }));
vi.mock('element-plus', async original => {
  const actual = await original<typeof import('element-plus')>();
  const { defineComponent, h } = await import('vue');
  return { ...actual,
    ElSelect: defineComponent({ props: ['modelValue'], emits: ['update:modelValue'], setup(props, { emit, slots }) {
      return () => h('select', { value: props.modelValue, onChange: (e: Event) => emit('update:modelValue', Number((e.target as HTMLSelectElement).value)) }, slots.default?.());
    } }),
    ElOption: defineComponent({ props: ['label', 'value'], setup: props => () => h('option', { value: props.value }, props.label) }),
  };
});

it('keeps section content mounted during timer, manual and SSE refreshes, including failures', async () => {
  const summary = { summary: { online_nodes: 1, total_nodes: 1, online_users: 1, total_traffic_bytes: 100, availability_percent: 100, offline_duration_ms: 0 }, range: { bucket: 'hour' } };
  const responses: Record<string, object> = {
    summary,
    traffic: { traffic_over_time: [{ bucket_start_ms: 1, rx_bytes: 10, tx_bytes: 20, total_bytes: 30 }] },
    servers: { nodes: [{ node_id: 'one', name: 'VPN One', type: 'native_hysteria', region: 'NL', status: 'online', traffic_bytes: 30, availability_percent: 100, offline_duration_ms: 0 }] },
    top: { top_users_by_traffic: [{ user_id: 'one', display_name: 'Alice', traffic_bytes: 30, online: true }] },
  };
  let delayed = false;
  const pending = new Map<string, { resolve: (data: object) => void; reject: (reason: Error) => void }>();
  const json = vi.fn((path: string) => {
    const section = path.split('/dashboard/')[1]!.split('?')[0]!;
    return delayed ? new Promise<object>((resolve, reject) => pending.set(section, { resolve, reject })) : Promise.resolve(responses[section]);
  });
  const revision = ref(0);
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: DashboardPage }] });
  await router.push('/'); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(DashboardPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, revision } as unknown as AdminSession);
  vi.useFakeTimers(); app.mount(host);
  try {
    await vi.advanceTimersByTimeAsync(0);
    const chart = host.querySelector('[data-testid="traffic-chart"]')!;
    const ranking = host.querySelector('.ranking-row')!;
    const table = host.querySelector('.dashboard-table')!;
    const assertStable = () => {
      expect(host.querySelector('[data-testid="traffic-chart"]')).toBe(chart);
      expect(host.querySelector('.ranking-row')).toBe(ranking);
      expect(host.querySelector('.dashboard-table')).toBe(table);
      expect(host.querySelector('.group-loading')).toBeNull();
      expect(host.querySelector('.el-skeleton')).toBeNull();
      expect(host.textContent).toContain('Alice');
    };
    delayed = true;
    for (const trigger of ['timer', 'manual', 'sse']) {
      if (trigger === 'timer') await vi.advanceTimersByTimeAsync(30000);
      if (trigger === 'manual') host.querySelector<HTMLButtonElement>('button[aria-label="Обновить"]')!.click();
      if (trigger === 'sse') { revision.value++; await vi.advanceTimersByTimeAsync(400) }
      await vi.advanceTimersByTimeAsync(0);
      assertStable();
      pending.get('summary')!.resolve(summary);
      await vi.advanceTimersByTimeAsync(0);
      assertStable();
      expect(chart.textContent).toContain('"total_bytes":30');
      pending.get('traffic')!.resolve(responses.traffic!);
      pending.get('servers')!.resolve(responses.servers!);
      if (trigger === 'sse') pending.get('top')!.reject(new Error('temporarily unavailable'));
      else pending.get('top')!.resolve(responses.top!);
      await vi.advanceTimersByTimeAsync(0);
      assertStable();
      pending.clear();
    }
    expect(host.querySelector('.form-error')).not.toBeNull();
    // A successful empty response must still replace old content.
    host.querySelector<HTMLButtonElement>('button[aria-label="Обновить"]')!.click();
    pending.get('summary')!.resolve(summary);
    await vi.advanceTimersByTimeAsync(0);
    pending.get('traffic')!.resolve(responses.traffic!);
    pending.get('servers')!.resolve(responses.servers!);
    pending.get('top')!.resolve({ top_users_by_traffic: [] });
    await vi.advanceTimersByTimeAsync(0);
    expect(host.querySelector('.ranking-row')).toBeNull();
  } finally { app.unmount(); host.remove(); vi.useRealTimers() }
});

it('defaults to 30 seconds and reschedules or disables dashboard polling', async () => {
  const json = vi.fn(async (path: string) => path.includes('/summary?') ? {
    summary: { online_nodes: 0, total_nodes: 0, online_users: 0, total_traffic_bytes: 0, availability_percent: 0, offline_duration_ms: 0 },
    range: { bucket: 'hour' },
  } : {});
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', component: DashboardPage }] });
  await router.push('/'); await router.isReady();
  const host = document.createElement('div'); document.body.append(host);
  const app = createApp(() => h(DashboardPage));
  app.use(router); app.use(createAppI18n('ru'));
  app.provide(adminContext, { json, revision: ref(0) } as unknown as AdminSession);
  vi.useFakeTimers(); app.mount(host);
  const calls = () => json.mock.calls.filter(([path]) => path.includes('/summary?')).length;
  try {
    await vi.advanceTimersByTimeAsync(0);
    const select = host.querySelector<HTMLSelectElement>('select[aria-label="Автообновление"]')!;
    expect(select.value).toBe('30000');
    expect([...select.options].map(option => option.text)).toEqual(['15 секунд', '30 секунд', '1 минута', '5 минут', 'Не обновлять']);
    await vi.advanceTimersByTimeAsync(29999); expect(calls()).toBe(1);
    await vi.advanceTimersByTimeAsync(1); expect(calls()).toBe(2);
    for (const interval of [15000, 60000, 300000]) {
      select.value = String(interval); select.dispatchEvent(new Event('change', { bubbles: true }));
      await vi.advanceTimersByTimeAsync(0);
      const before = calls();
      await vi.advanceTimersByTimeAsync(interval - 1); expect(calls()).toBe(before);
      await vi.advanceTimersByTimeAsync(1); expect(calls()).toBe(before + 1);
    }
    select.value = '0'; select.dispatchEvent(new Event('change', { bubbles: true }));
    await vi.advanceTimersByTimeAsync(0);
    const before = calls();
    await vi.advanceTimersByTimeAsync(600000); expect(calls()).toBe(before);
  } finally { app.unmount(); host.remove(); vi.useRealTimers() }
});
