import { expect, it } from 'vitest';
import { createApp, h, nextTick, ref } from 'vue';
import IPv4ListInput from './IPv4ListInput.vue';

it('composes strict IPv4 entry with DNS tags and rejects a mixed paste', async () => {
  const value = ref('');
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp(() => h(IPv4ListInput, { label: 'DNS', modelValue: value.value, 'onUpdate:modelValue': next => { value.value = next } }));
  app.mount(host);
  try {
    const input = host.querySelector('input')!;
    input.value = '1.1.1.1';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await nextTick();
    input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    await nextTick();
    expect(value.value).toBe('1.1.1.1');
    async function paste(text: string) {
      const event = new Event('paste', { bubbles: true, cancelable: true });
      Object.defineProperty(event, 'clipboardData', { value: { getData: () => text } });
      input.dispatchEvent(event);
      await nextTick();
    }
    await paste('8.8.8.8, ::1');
    expect(value.value).toBe('1.1.1.1');
    await paste('8.8.8.8, 9.9.9.9');
    expect(value.value).toBe('1.1.1.1, 8.8.8.8, 9.9.9.9');
    const tag = host.querySelector<HTMLElement>('.el-tag--info')!;
    expect(tag.compareDocumentPosition(input) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    tag.click(); await nextTick();
    expect(document.activeElement).toBe(input);
    expect(host.querySelector('.token-set-examples')?.textContent).toBe('[0-9]');
    input.blur(); await nextTick();
    tag.querySelector<HTMLElement>('.el-tag__close')!.click(); await nextTick();
    expect(document.activeElement).not.toBe(input);
    expect(value.value).toBe('8.8.8.8, 9.9.9.9');
  } finally { app.unmount(); host.remove() }
});
