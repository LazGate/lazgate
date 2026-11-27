import { describe, expect, it } from 'vitest';
import { createApp, h, nextTick, reactive } from 'vue';
import { ElForm } from 'element-plus';
import { createAppI18n } from '@shared/i18n';
import SettingField from './SettingField.vue';
describe('port field validation', () => {
  it('shows each error once and clears it when a range is corrected', async () => {
    const model = reactive({ ports: '' });
    const host = document.createElement('div'); document.body.append(host);
    const app = createApp(() => h(ElForm, { model }, () => h(SettingField, { field: { path: 'ports', label: 'Ports', type: 'ports' }, model, errors: model.ports ? {} : { ports: 'Порты: all, 443 или 8000-9000' } })));
    app.use(createAppI18n('ru')); app.mount(host);
    const settle = async () => { await nextTick(); await new Promise(resolve => setTimeout(resolve, 200)); await nextTick() };
    const input = host.querySelector('input')!;
    const type = async (value: string) => { input.value = value; input.dispatchEvent(new Event('input', { bubbles: true })); await settle() };
    try {
      await type('1-1');
      expect(host.textContent?.match(/Конец диапазона должен быть больше начала/g)).toHaveLength(1);
      await type('1-');
      expect(host.textContent?.match(/Введите целое число от 1 до 65535/g)).toHaveLength(1);
      await type('1-12');
      expect(host.querySelector('.el-form-item__error')).toBeNull();
      input.dispatchEvent(new FocusEvent('blur')); await settle();
      expect(model.ports).toBe('1-12');
      expect(host.querySelector('.el-form-item__error')).toBeNull();
    } finally { app.unmount(); host.remove() }
  });
});
