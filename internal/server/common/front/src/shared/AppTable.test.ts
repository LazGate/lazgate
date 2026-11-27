import { describe, expect, it } from 'vitest';
import { createSSRApp, Fragment, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { ElTableColumn } from 'element-plus';
import AppTable, { tableColumns } from './AppTable';
import { createAppI18n } from './i18n';

describe('shared table defaults', () => {
  it('renders a localized empty state without table headers', async () => {
    for (const [locale, text] of [['ru', 'Нет данных'], ['en', 'No data']]) {
      const app = createSSRApp(() => h(AppTable, { data: [] }, () => h(ElTableColumn, { label: 'Hidden header' })));
      app.use(createAppI18n(locale));
      const html = await renderToString(app);
      expect(html).toContain(text);
      expect(html).not.toContain('Hidden header');
      expect(html).not.toContain('<table');
    }
  });
  it('fixes only the first column without mutating source nodes', () => {
    const columns = [h(ElTableColumn), h(ElTableColumn)];
    const result = tableColumns(columns, true);
    expect(result[0]?.props?.fixed).toBe('left');
    expect(result[1]?.props?.fixed).toBeUndefined();
    expect(columns[0]?.props?.fixed).toBeUndefined();
  });
  it('allows empty tables and callers to disable fixing', () => {
    expect(tableColumns([h(ElTableColumn)], false)[0]?.props?.fixed).toBe(false);
    expect(tableColumns([h(ElTableColumn, { fixed: false })], true)[0]?.props?.fixed).toBe(false);
  });
  it('handles conditional and repeated columns in fragments', () => {
    const result = tableColumns([h(Fragment, [h(ElTableColumn), h(ElTableColumn)]), h(ElTableColumn)], true);
    const children = result[0]?.children as ReturnType<typeof h>[];
    expect(children[0]?.props?.fixed).toBe('left');
    expect(children[1]?.props?.fixed).toBeUndefined();
    expect(result[1]?.props?.fixed).toBeUndefined();
  });
});
