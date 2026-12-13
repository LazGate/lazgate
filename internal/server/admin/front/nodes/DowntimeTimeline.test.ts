import { expect, it } from 'vitest';
import { createApp, defineComponent, h, nextTick, ref } from 'vue';
import { createAppI18n } from '@shared/i18n';
import DowntimeTimeline from './DowntimeTimeline.vue';
import { localDowntimeDay, type DowntimeWindow } from './model';

it.each([3600000, 86400000, 86400001, 90000000])('keeps time labels for a short range of %i ms', span => {
  const previousZone = document.body.dataset.timezone;
  document.body.dataset.timezone = 'Europe/Moscow';
  const host = document.createElement('div'); document.body.append(host);
  const from = Date.parse('2026-11-12T12:00:00+03:00');
  const window: DowntimeWindow = { from_ms: from, to_ms: from + span, observed: true, intervals: [], states: [] };
  const app = createApp(() => h(DowntimeTimeline, { window, loading: false, navigation: false }));
  app.use(createAppI18n('ru')); app.mount(host);
  try {
    const labels = [...host.querySelectorAll('.downtime-tick-label')].map(item => item.textContent);
    expect(labels).toHaveLength(5);
    expect(labels.every(label => /^\d{2}:\d{2}$/.test(label || ''))).toBe(true);
    expect(labels[0]).toBe('12:00');
    const dates = [...host.querySelectorAll('.downtime-tick-date')].map(item => item.textContent);
    expect(dates).toEqual(span < 86400000 ? ['12.11'] : ['12.11', '13.11']);
  } finally {
    app.unmount(); host.remove();
    if (previousZone === undefined) delete document.body.dataset.timezone;
    else document.body.dataset.timezone = previousZone;
  }
});

it('shares the axis and legend across servers and keeps all outage rows scrollable', async () => {
  const host = document.createElement('div');
  document.body.append(host);
  const from = new Date(2026, 10, 1).getTime(), to = from + 86400000;
  const window: DowntimeWindow = { from_ms: from, to_ms: to, observed: true,
    intervals: Array.from({ length: 6 }, (_, i) => ({ start_ms: from + i * 10000, end_ms: from + i * 10000 + 1000, ongoing: false })),
    states: [{ start_ms: from, end_ms: to, state: 'online' }],
  };
  const app = createApp(() => h(DowntimeTimeline, { window, loading: false, navigation: false,
    rows: [{ node_id: '', name: 'One', window }, { node_id: 'two', name: 'Two', window: { ...window, intervals: [] } }],
  }));
  app.component('RouterLink', defineComponent({ props: ['to'], setup: (_, { slots }) => () => h('a', slots.default?.()) }));
  app.use(createAppI18n('ru'));
  app.mount(host);
  await nextTick();
  try {
    expect(host.querySelectorAll('.downtime-row')).toHaveLength(2);
    expect(host.querySelectorAll('.downtime-axis')).toHaveLength(1);
    expect(host.querySelectorAll('.state-legend')).toHaveLength(1);
    expect(host.querySelectorAll('.el-table__body .el-table__row')).toHaveLength(6);
    const buttons = [...host.querySelectorAll<HTMLButtonElement>('.state-legend button')];
    expect(buttons).toHaveLength(4);
    expect(host.querySelectorAll('.downtime-segment')).toHaveLength(2);
    for (const button of buttons) { button.click(); await nextTick() }
    await nextTick();
    expect(host.querySelectorAll('.downtime-segment')).toHaveLength(0);
    expect(host.querySelector('.helper[role=status]')).not.toBeNull();
    expect(host.querySelectorAll('.el-table__body .el-table__row')).toHaveLength(6);
    buttons[0]!.click();
    await nextTick();
    expect(buttons[0]!.getAttribute('aria-pressed')).toBe('true');
    expect(host.querySelectorAll('.downtime-segment')).toHaveLength(2);
    expect(host.querySelector<HTMLElement>('.downtime-reports')?.style.maxHeight).toBe('240px');
  } finally { app.unmount(); host.remove() }
});

it('uses the dashboard range without daily paging', () => {
  const host = document.createElement('div');
  document.body.append(host);
  const from = new Date(2026, 10, 1, 14, 30).getTime();
  const to = from + 7 * 86400000;
  const window: DowntimeWindow = { from_ms: from, to_ms: to, observed: true, intervals: [], states: [{ start_ms: from, end_ms: to, state: 'online' }] };
  const app = createApp(() => h(DowntimeTimeline, { window, loading: false, navigation: false }, { heading: () => 'Test server' }));
  app.use(createAppI18n('ru'));
  app.mount(host);
  try {
    expect(host.textContent).toContain('Test server');
    expect(host.querySelector('.downtime-controls')).toBeNull();
    const ticks = host.querySelectorAll('.downtime-tick');
    expect(ticks[0]?.textContent).toBe('01.11');
    expect(ticks[4]?.textContent).toBe('08.11');
    expect(host.querySelector<HTMLElement>('.downtime-segment')?.style.width).toBe('100%');
  } finally { app.unmount(); host.remove() }
});

it('uses local midnights when paging across a month boundary', () => {
  const now = new Date(2026, 10, 1, 14, 30);
  expect(localDowntimeDay(1, now)).toEqual({
    from: new Date(2026, 9, 31).getTime(),
    to: new Date(2026, 10, 1).getTime(),
  });
});

it('clips intervals to the axis and pages by one day', async () => {
  const host = document.createElement('div');
  document.body.append(host);
  const { from, to } = localDowntimeDay(0, new Date(2026, 0, 15, 14));
  const window = ref<DowntimeWindow>({
    from_ms: from, to_ms: to, observed: true,
    intervals: [{ start_ms: from - 1000, end_ms: from + (to - from) / 4, ongoing: false }],
    states: [{ start_ms: from, end_ms: from + (to - from) / 4, state: 'offline' }, { start_ms: from + (to - from) / 4, end_ms: to, state: 'unknown' }],
  });
  const daysBack = ref(0);
  const app = createApp(() => h(DowntimeTimeline, { window: window.value, daysBack: daysBack.value, loading: false, onMove: next => { daysBack.value = next } }));
  app.use(createAppI18n('ru'));
  app.mount(host);
  try {
    const ticks = host.querySelectorAll('.downtime-tick');
    expect(ticks[0]?.textContent).toBe('00:00');
    expect(ticks[4]?.textContent).toBe('24:00');
    expect(host.querySelector<HTMLButtonElement>('.downtime-segment')?.style.width).toBe('25%');
    const previous = host.querySelector<HTMLButtonElement>('[aria-label="На сутки раньше"]')!;
    const next = host.querySelector<HTMLButtonElement>('[aria-label="На сутки позже"]')!;
    expect(next.disabled).toBe(true);
    previous.click();
    await nextTick();
    expect(daysBack.value).toBe(1);
    expect(next.disabled).toBe(false);
    next.click();
    expect(daysBack.value).toBe(0);
    expect(host.querySelectorAll('.downtime-segment')).toHaveLength(2);
    expect(host.querySelector('.state-unknown')).not.toBeNull();
    window.value = { ...window.value, observed: false, intervals: [], states: [{ start_ms: from, end_ms: to, state: 'unknown' }] };
    await nextTick();
    expect(host.textContent).toContain('Нет данных за этот период');
  } finally { app.unmount(); host.remove() }
});
