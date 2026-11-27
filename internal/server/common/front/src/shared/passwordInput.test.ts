import { createApp, h, nextTick, ref } from 'vue';
import { ElInput } from 'element-plus';
import { expect, it } from 'vitest';
import { passwordInputAttributes } from './passwordInput';

it('puts opt-out hints on the actual input and restores login autocomplete', async () => {
  const login = ref(false);
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp({ setup: () => () => h(ElInput, {
    type: 'password', showPassword: true, ...passwordInputAttributes(login.value),
  }) });
  app.mount(host);
  try {
    const input = host.querySelector('input')!;
    expect(input.type).toBe('password');
    expect(input.autocomplete).toBe('off');
    for (const key of ['data-lpignore', 'data-1p-ignore', 'data-bwignore']) {
      expect(input.getAttribute(key)).toBe('true');
    }
    login.value = true;
    await nextTick();
    expect(input.autocomplete).toBe('current-password');
    for (const key of ['data-lpignore', 'data-1p-ignore', 'data-bwignore']) {
      expect(input.hasAttribute(key)).toBe(false);
    }
  } finally { app.unmount(); host.remove() }
});
