<script setup lang="ts">
import { message } from '@shared/uiText';
import { messages } from '@shared/messages';

import { computed } from 'vue';
import { uiText } from '@shared/uiText';
import { ElTooltip } from 'element-plus';
import { useI18n } from '@shared/i18n';
import { formatBytes } from '../dashboard/model';
import { formatDateTime } from '@shared/datetime';
import { runtimeLabelKey, runtimeTone, type NodeDetails } from './model';

const props = defineProps<{ details: NodeDetails }>();
const { t, locale } = useI18n();
const online = computed(() => props.details.totals.active_connection_count);
const bytes = (value: number) => formatBytes(value, locale.value);
const date = (value?: string | null) => formatDateTime(value, locale.value);
</script>

<template>
  <div class="node-overview">
    <section class="node-state-details" :aria-label="t('Server state')">
      <h2>{{ t("Server state") }}</h2>
      <dl>
        <div v-if="['maintenance','resuming'].includes(details.node.status)"><dt>{{ uiText("Server mode") }}</dt><dd>{{ uiText(details.node.status === 'maintenance' ? "In maintenance" : message("Returning to service", "server-state")) }}</dd></div>
        <div><dt>{{ t("VPN status") }}</dt><dd :class="`tone-${runtimeTone(details.runtime.service_status)}`">{{ t(messages[runtimeLabelKey(details.runtime.service_status)] ?? (runtimeLabelKey(details.runtime.service_status))) }}</dd></div>
        <div><dt>{{ t("Status") }}</dt><dd :class="`tone-${runtimeTone(details.runtime.agent_status)}`">{{ t(messages[runtimeLabelKey(details.runtime.agent_status)] ?? (runtimeLabelKey(details.runtime.agent_status))) }}</dd></div>
        <div><dt>{{ t("Active connections") }}</dt><dd data-testid="active-connections">{{ online }}</dd></div>
        <div v-if="details.runtime.certificate_status">
          <dt>{{ t("QUIC certificate") }}</dt>
          <dd :class="details.runtime.certificate_status === 'ok' ? 'tone-good' : ['error','unavailable'].includes(details.runtime.certificate_status) ? 'tone-danger' : 'tone-warning'">
            <template v-if="details.runtime.certificate_status === 'unavailable'">{{ t("Certificate information unavailable") }}</template>
            <template v-else-if="details.runtime.certificate_status === 'pending'">{{ t("Waiting for certificate issuance") }}</template>
            <template v-else-if="details.runtime.certificate_expires_at != null">
              <span v-if="details.runtime.certificate_status === 'warning'">{{ t("Expires within 72 hours") }} · </span>
              <span v-if="details.runtime.certificate_status === 'error'">{{ t("Certificate expired") }} · </span>
              {{ date(new Date(details.runtime.certificate_expires_at * 1000).toISOString()) }}
            </template>
          </dd>
        </div>
        <div><dt>{{ t("Last heartbeat") }}</dt><dd>{{ date(details.runtime.last_heartbeat_at) }}</dd></div>
        <div><dt>{{ t("Agent") }}</dt><dd>{{ [details.runtime.protocol_version, details.runtime.agent_version].filter(Boolean).join('/') || '—' }}</dd></div>
        <div v-if="details.node.status === 'deleted'"><dt>{{ t(message("Deleted", "record")) }}</dt><dd>{{ date(details.node.updated_at) }}</dd></div>
      </dl>
    </section>
    <section class="node-traffic" :aria-label="t('Traffic today')">
      <h2>{{ t("Traffic today") }}</h2>
      <ElTooltip :content="t('TX: sent by the server to clients. RX: received by the server from clients. Total: TX plus RX.')"><div class="traffic-total" data-testid="traffic-total" tabindex="0">{{ bytes(details.totals.total_bytes) }}</div></ElTooltip>
      <dl class="traffic-directions">
        <div><dt><ElTooltip :content="t('Received by server')"><span tabindex="0">RX</span></ElTooltip></dt><dd>{{ bytes(details.totals.rx_bytes) }}</dd></div>
        <div><dt><ElTooltip :content="t('Sent by server')"><span tabindex="0">TX</span></ElTooltip></dt><dd>{{ bytes(details.totals.tx_bytes) }}</dd></div>
      </dl>
    </section>
  </div>
</template>

<style scoped>
.node-overview { display: grid; grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr); gap: 48px; margin-bottom: 24px; padding-bottom: 24px; }
.node-overview section { min-width: 0; }
.node-overview h2 { font-size: 15px; font-weight: 600; margin: 0; }
.node-overview dl { margin: 14px 0 0; }
.node-state-details dl > div { display: flex; flex-wrap: wrap; align-items: baseline; gap: 3px 12px; padding: 9px 0; }
.node-state-details dt { flex: 0 0 auto; min-width: calc((100% - 12px) / 2); max-width: 100%; overflow-wrap: anywhere; }
.node-overview dt { color: var(--el-text-color-secondary); }
.node-overview dd { margin: 0; min-width: 0; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
.node-state-details dd { flex: 1 0 auto; max-width: 100%; }
.traffic-total { font-size: 30px; font-weight: 500; line-height: 1.4; margin: 18px 0 16px; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
.node-overview .traffic-directions { display: flex; flex-wrap: wrap; gap: 12px 36px; margin: 0; }
.traffic-directions > div { display: flex; gap: 14px; align-items: baseline; }
@media (max-width: 760px) {
  .node-overview { grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); gap: 16px; }
  .node-overview h2 { font-size: 14px; line-height: 1.5; }
  .node-state-details dl > div { padding: 7px 0; }
  .node-state-details dt { font-size: 12px; }
  .traffic-total { font-size: 26px; margin: 14px 0; }
  .node-overview .traffic-directions { flex-direction: column; gap: 10px; }
  .traffic-directions > div { flex-wrap: wrap; gap: 4px 10px; }
}
</style>
