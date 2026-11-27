import { afterEach, expect, it, vi } from 'vitest';
import { createApp, nextTick, type App } from 'vue';
import { createAppI18n } from '@shared/i18n';
import { uiLanguage } from '@shared/uiText';
import { adminContext } from '../context';
import SSHTrustDialog from './SSHTrustDialog.vue';

let app: App | undefined;
afterEach(() => { app?.unmount(); document.body.innerHTML = ''; vi.restoreAllMocks(); });
async function flush() { for (let i=0; i<8; i++) { await Promise.resolve(); await nextTick() } }
function setup(expected = '', trusted = false) {
  uiLanguage.value = 'ru';
  const json = vi.fn().mockResolvedValueOnce({ host:'127.0.0.1',port:22,key:'public',expected_key:expected,fingerprint:'SHA256:new',previous_fingerprint:expected ? 'SHA256:old' : '',trusted }).mockResolvedValue({ trusted:true });
  const container = document.createElement('div'); document.body.append(container);
  app = createApp(SSHTrustDialog); app.use(createAppI18n('ru')); app.provide(adminContext, { json } as never);
  const dialog = app.mount(container) as unknown as InstanceType<typeof SSHTrustDialog>;
  return { json, dialog };
}
it('requires explicit consent before persisting a new key', async () => {
  const {json,dialog} = setup();
  const result = dialog.ensure({host:'127.0.0.1',port:22}); await flush();
  expect(document.body.textContent).toContain('Подтвердите SSH-ключ сервера');
  expect(json).toHaveBeenCalledTimes(1);
  const button = [...document.querySelectorAll('button')].find(b=>b.textContent?.includes('Доверять и продолжить'))!;
  button.click(); await flush();
  expect(await result).toBe(true);
  expect(json.mock.calls[1]![1].body).toEqual({host:'127.0.0.1',port:22,key:'public',expected_key:''});
});
it('shows both fingerprints and does not change trust on cancel', async () => {
  const {json,dialog} = setup('previous');
  const result = dialog.ensure({node_id:'id'}); await flush();
  expect(document.body.textContent).toContain('SSH-ключ сервера изменился');
  expect(document.body.textContent).toContain('SHA256:old');
  expect(document.body.textContent).toContain('SHA256:new');
  [...document.querySelectorAll('button')].find(b=>b.textContent?.includes('Отмена'))!.click(); await flush();
  expect(await result).toBe(false); expect(json).toHaveBeenCalledTimes(1);
});
it('continues without another prompt for a pinned key', async () => {
  const {json,dialog} = setup('public',true);
  expect(await dialog.ensure({host:'127.0.0.1',port:22})).toBe(true);
  expect(json).toHaveBeenCalledTimes(1);
});
