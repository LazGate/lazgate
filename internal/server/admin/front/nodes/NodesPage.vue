<script setup lang="ts">
import { message } from '@shared/uiText';
import { messages } from '@shared/messages';

import { uiText } from '@shared/uiText';
import { formatDateTime } from '@shared/datetime';
import { formatRegion } from '@shared/region';
import { computed, inject, onUnmounted, ref, watch } from 'vue';
import { useI18n } from '@shared/i18n';
import { useRoute, useRouter } from 'vue-router';
import { ElAlert, ElButton, ElInput, ElSkeleton, ElTableColumn } from 'element-plus';
import { Plus, Search } from '@element-plus/icons-vue';
import AppTable from '@shared/AppTable';
import { publicError } from '@shared/error';
import { adminContext } from '../context';
import { nodeProtocolLabel, type Node } from '../models';
import StatusLabel from '../StatusLabel.vue';
import PageHeader from '../PageHeader.vue';
import { publicIPs, runtimeLabelKey, runtimeTone } from './model';

const session = inject(adminContext)!;
const route = useRoute(), router = useRouter();
if (['install-hysteria', 'install-amnezia'].includes(String(route.query.dialog))) void router.replace(`/nodes/install/${route.query.dialog === 'install-amnezia' ? 'amnezia' : 'hysteria'}`);
const { t, locale } = useI18n();
const nodes = ref<Node[]>([]), search = ref(''), loading = ref(false), error = ref('');
const loaded = ref(false);
const rows = computed(() => nodes.value.filter(node => [
  node.name, node.region, formatRegion(node.region, locale.value), nodeProtocolLabel(node), node.endpoint_host, publicIPs(node),
].join(' ').toLocaleLowerCase().includes(search.value.toLocaleLowerCase())));
const date = (value?: string | number | null) => formatDateTime(value, locale.value);
let controller: AbortController | undefined, timer: ReturnType<typeof setTimeout> | undefined;
async function load() {
  controller?.abort(); controller = new AbortController(); const { signal } = controller;
  loading.value = true; error.value = '';
  try { const result = await session.json<{ items: Node[] }>('/nodes', { signal }); if (!signal.aborted) { nodes.value = result.items || []; loaded.value = true } }
  catch (reason) { if (!signal.aborted) error.value = publicError(reason, t) }
  finally { if (!signal.aborted) loading.value = false }
}
watch(session.revision, () => { clearTimeout(timer); timer = setTimeout(load, 400) });
onUnmounted(() => { controller?.abort(); clearTimeout(timer) });
void load();
</script>

<template>
  <PageHeader :title="t('Servers')" back="/" refresh :loading="loading" @refresh="load" />
  <div v-if="session.can('nodes:write')" class="action-bar">
    <RouterLink to="/nodes/install/hysteria"><ElButton :icon="Plus">{{ t("Install Hysteria2") }}</ElButton></RouterLink>
    <RouterLink to="/nodes/install/amnezia"><ElButton :icon="Plus">{{ t("Install AmneziaWG") }}</ElButton></RouterLink>
    <RouterLink to="/nodes/install/masque"><ElButton :icon="Plus">{{ uiText("Install") }} MASQUE</ElButton></RouterLink>
    <RouterLink to="/nodes/install/shoes"><ElButton :icon="Plus">{{ uiText("Install") }} Shoes (Hysteria2)</ElButton></RouterLink>
  </div>
  <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon class="form-error"><ElButton @click="load">{{ t("Retry") }}</ElButton></ElAlert>
  <div class="table-toolbar"><ElInput v-model="search" :prefix-icon="Search" :placeholder="t('Search servers')" :aria-label="t('Search servers')" clearable class="table-search" /><span class="helper">{{ t("Records: {count}", { count: rows.length }) }}</span></div>
  <ElSkeleton v-if="!loaded && loading" :rows="5" animated />
  <AppTable v-else-if="loaded" :data="rows" row-key="id">
    <ElTableColumn :label="t(message('Name', 'user'))" min-width="160"><template #default="{ row }"><RouterLink :to="row.installing ? `/nodes/operations/${encodeURIComponent(row.operation.id)}` : `/nodes/${encodeURIComponent(row.id)}`">{{ row.name }}</RouterLink><span v-if="row.cascade_exit" class="subline">{{ uiText("Exit server") }}</span></template></ElTableColumn>
    <ElTableColumn :label="uiText('VPN address')" min-width="185"><template #default="{ row }">{{ row.endpoint_host || '—' }}</template></ElTableColumn>
    <ElTableColumn :label="uiText('Public IPv4/IPv6')" min-width="245"><template #default="{ row }">{{ publicIPs(row as Node) || '—' }}</template></ElTableColumn>
    <ElTableColumn :label="t('Protocol')" min-width="110"><template #default="{ row }">{{ nodeProtocolLabel(row as Node) || t("Unknown") }}</template></ElTableColumn>
    <ElTableColumn :label="t('VPN status')" min-width="145"><template #default="{ row }"><span v-if="row.status === 'deleted'">—</span><span v-else :class="`tone-${runtimeTone(row.service_status)}`">{{ t(messages[runtimeLabelKey(row.service_status)] ?? (runtimeLabelKey(row.service_status))) }}</span></template></ElTableColumn>
    <ElTableColumn :label="t('Status')" min-width="145"><template #default="{ row }"><RouterLink v-if="row.operation" :to="`/nodes/operations/${encodeURIComponent(row.operation.id)}`">{{ row.operation.state === 'restore_failed' ? uiText("Restore failed") : row.operation.state === 'restoring' ? uiText("Restoring") : row.operation.kind === 'node.resume' ? uiText(message("Returning to service", "server-state")) : row.operation.kind.endsWith('.restart') ? uiText("Restarting VPN") : row.operation.kind.endsWith('.update') ? uiText("Updating") : uiText("Installing") }}</RouterLink><span v-else-if="['maintenance','resuming'].includes(row.status)">{{ uiText(row.status === 'maintenance' ? "In maintenance" : message("Returning to service", "server-state")) }}</span><StatusLabel v-else-if="row.status === 'deleted'" status="deleted" /><span v-else :class="`tone-${runtimeTone(row.agent_status)}`">{{ t(messages[runtimeLabelKey(row.agent_status)] ?? (runtimeLabelKey(row.agent_status))) }}</span></template></ElTableColumn>
    <ElTableColumn :label="t('Region')" min-width="160"><template #default="{ row }">{{ formatRegion(row.region, locale) }}</template></ElTableColumn>
    <ElTableColumn :label="t(message('Created', 'record'))" min-width="165"><template #default="{ row }">{{ date(row.created_at) }}</template></ElTableColumn>
  </AppTable>
</template>
