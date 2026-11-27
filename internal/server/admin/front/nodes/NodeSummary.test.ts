import { describe, expect, it } from 'vitest';
import { createSSRApp, h } from 'vue';
import { renderToString } from 'vue/server-renderer';
import { createAppI18n } from '@shared/i18n';
import { type NodeDetails } from './model';
import NodeSummary from './NodeSummary.vue';

describe('server summary', () => {

  it('renders state, connection count and daily RX/TX separately', async () => {
    const details = {
      node: { status: 'active' },
      runtime: { agent_status: 'online', service_status: 'active', last_heartbeat_at: null, agent_version: 'v1', protocol_version: 'hy2' },
      totals: { online_count: 7, active_connection_count: 1, tx_bytes: 2048, rx_bytes: 1024, total_bytes: 3072 },
      online: [{ connection_id: 'one', count: 7, first_seen_at: '', last_seen_at: '' }],
    } as NodeDetails;
    const app = createSSRApp(() => h(NodeSummary, { details }));
    app.use(createAppI18n('ru'));
    const doc = new DOMParser().parseFromString(await renderToString(app), 'text/html');
    expect(doc.querySelector('[data-testid="active-connections"]')?.textContent).toBe('1');
    expect([...doc.querySelectorAll('h2')].map(el => el.textContent)).toEqual(['Состояние сервера', 'Трафик за сегодня']);
    expect(doc.querySelector('[data-testid="traffic-total"]')?.textContent).toContain('3');
    expect([...doc.querySelectorAll('.traffic-directions dt')].map(el => el.textContent)).toEqual(['RX', 'TX']);
    expect(doc.body.textContent).toContain('hy2/v1');
    expect(doc.querySelector('.status-dot')).toBeNull();
  });
});
