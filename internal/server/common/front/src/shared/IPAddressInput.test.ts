import { expect, it } from 'vitest';
import { createApp, h, nextTick, ref } from 'vue';
import IPAddressInput from './IPAddressInput.vue';

it('accepts either address family without automatic detection', async () => {
  const value = ref('192.0.2.1');
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp(() => h(IPAddressInput, {label:'SSH IP', family:'any', allowAuto:false, modelValue:value.value, 'onUpdate:modelValue':next=>{value.value=next}}));
  app.mount(host);
  try {
    const input=host.querySelector('input')!;
    for(const address of ['2001:db8::1', '192.0.2.2']) {
      input.value=address; input.dispatchEvent(new Event('input',{bubbles:true}));await nextTick();
      expect(value.value).toBe(address);
    }
    input.value='auto'; input.dispatchEvent(new Event('input',{bubbles:true}));await nextTick();
    expect(value.value).toBe('192.0.2.2');
    expect(host.textContent).not.toContain('Автоматически');
  } finally {app.unmount();host.remove()}
});
