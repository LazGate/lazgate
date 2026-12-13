import { expect, it, vi } from 'vitest';
import { createApp, h, nextTick, ref } from 'vue';
import { createAppI18n } from '@shared/i18n';
import TrafficChart from '@shared/TrafficChart.vue';

vi.mock('vue-echarts', () => ({default:{
  props:['option'],
  template:'<output>{{ option.series.map(line => line.id).join(",") }}</output>',
}}));

it('toggles equal server names independently, preserves selection after reordering and allows recovery from all hidden', async()=>{
  const buckets=[{bucket_start_ms:1000,bucket_label:'',rx_bytes:1,tx_bytes:2,total_bytes:3}];
  const servers=ref(['a','b'].map(node_id=>({node_id,name:'Fi',buckets})));
  const host=document.createElement('div');
  const app=createApp(()=>h(TrafficChart,{buckets,bucket:'hour',servers:servers.value}));
  app.use(createAppI18n('ru'));
  app.mount(host);
  try {
    const buttons=()=>host.querySelectorAll('button');
    buttons()[0]!.click();
    await nextTick();
    expect(host.querySelector('output')?.textContent).toBe('b');
    servers.value.reverse();
    await nextTick();
    expect(buttons()[1]!.getAttribute('aria-pressed')).toBe('false');
    buttons()[0]!.click();
    await nextTick();
    expect(host.querySelector('[role=status]')).not.toBeNull();
    buttons()[1]!.click();
    await nextTick();
    expect(host.querySelector('output')?.textContent).toBe('a');
  } finally {app.unmount()}
});
