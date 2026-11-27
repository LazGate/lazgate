import { beforeEach as selectTestLocale } from 'vitest';
import { uiLanguage as testLanguage } from '@shared/uiText';
selectTestLocale(() => { testLanguage.value = 'ru' });
import { describe, expect, it } from 'vitest';
import { createApp, h, nextTick, ref } from 'vue';
import TokenSetInput from './TokenSetInput.vue';
import { numberTokenRules, type Token } from './tokenRules';
describe('token input interactions', () => {
  it('reports an empty required set after deleting the last token', async () => {
    const value = ref<Token[]>([{ kind: 'value', value: '443' }]);
    const host = document.createElement('div'); document.body.append(host);
    const app = createApp(() => h(TokenSetInput, { modelValue: value.value, required: true, rules: numberTokenRules(1, 65535, true), label: 'Ports', 'onUpdate:modelValue': v => { value.value = v } }));
    app.mount(host);
    try {
      host.querySelector<HTMLElement>('.el-tag__close')!.click(); await nextTick();
      expect(value.value).toEqual([]);
      expect(host.querySelector('[role=alert]')?.textContent).toBe('Добавьте значение');
    } finally { app.unmount(); host.remove() }
  });
  it('commits separators, paste and blur, retains invalid input and replaces with all', async () => {
    const value = ref<Token[]>([]);
    const rules = numberTokenRules(1, 65535, true);
    rules.specials = [{ value: 'all', label: 'Все', aliases: ['all', 'все'], exclusive: true }];
    const host = document.createElement('div'); document.body.append(host);
    const app = createApp(() => h(TokenSetInput, { modelValue: value.value, rules, label: 'Ports', 'onUpdate:modelValue': v => { value.value = v } }));
    app.mount(host);
    const input = () => host.querySelector('input')!;
    const type = async (text: string) => { input().value = text; input().dispatchEvent(new Event('input', { bubbles: true })); await nextTick() };
    const key = async (key: string) => { input().dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true })); await nextTick() };
    try {
      expect((host.querySelector('.token-set-hint') as HTMLElement).style.display).toBe('none');
      input().focus(); await nextTick();
      expect((host.querySelector('.token-set-hint') as HTMLElement).style.display).not.toBe('none');
      expect(host.querySelector('.token-set-hint')?.textContent).toBe(',  Все');
      await type('12');
      expect(host.querySelector('.token-set-hint')?.textContent).toBe('–  ,  Все');
      await type('80'); await key(' ');
      await type('443,8000-9000,');
      expect(value.value).toHaveLength(3);
      await type('443'); await key(','); expect(value.value).toHaveLength(3);
      await type('100-90'); input().dispatchEvent(new FocusEvent('blur')); await nextTick();
      expect(input().value).toBe('100-90'); expect(host.querySelector('[role=alert]')).not.toBeNull();
      await type('53'); input().dispatchEvent(new FocusEvent('blur')); await nextTick(); expect(value.value).toHaveLength(4);
      expect((host.querySelector('.token-set-hint') as HTMLElement).style.display).toBe('none');
      await type('All'); await key('Enter');
      expect(value.value).toEqual([{ kind: 'special', value: 'all' }]); expect(host.querySelector('input')).toBeNull();
      const tags = [...host.querySelectorAll<HTMLElement>('.el-tag')];
      tags.find(tag => tag.textContent?.includes('Все'))!.querySelector<HTMLElement>('.el-tag__close')!.click();
      await nextTick(); expect(input()).not.toBeNull();
    } finally { app.unmount(); host.remove() }
  });
});
