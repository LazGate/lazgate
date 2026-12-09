<script setup lang="ts">
import { inject, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { ElAlert, ElButton, ElOption, ElSelect, ElTable, ElTableColumn } from 'element-plus';
import { adminContext } from '../context';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { useI18n } from '@shared/i18n';
import PageHeader from '../PageHeader.vue';

interface Component { stops: string[]; installed: { component: string; version: string }; target: { version: string; stops: string[] } }
interface Plan { id: string; release: { version: string }; inventory: { host_id: string }; components: Component[]; node_ids: string[] }
const session = inject(adminContext)!;
const { t } = useI18n();
const route = useRoute(), router = useRouter();
const target = ref(String(route.query.node_id || ''));
const releases = ref<string[]>([]), version = ref(''), busy = ref(false), error = ref('');
const nodes = ref<{id: string; name: string}[]>([]), plan = ref<Plan>();
watch([target, version], () => { plan.value = undefined });
async function load() {
  busy.value = true; error.value = '';
  try {
    const [available, response] = await Promise.all([
      session.json<{releases: string[]}>('/updates'),
      session.json<{items: {id: string; name: string}[]}>('/nodes'),
    ]);
    releases.value = available.releases || []; nodes.value = response.items || [];
  } catch (e) { error.value = publicError(e, t) }
  finally { busy.value = false }
}
async function prepare() {
  busy.value = true; error.value = ''; plan.value = undefined;
  try { plan.value = await session.json<Plan>('/updates', { method: 'POST', body: {node_id: target.value || null, version: version.value} }) }
  catch (e) { error.value = publicError(e, t) }
  finally { busy.value = false }
}
async function start() {
  if (!plan.value) return;
  busy.value = true; error.value = '';
  try {
    const result = await session.json<{operation_id: string}>('/updates', {method: 'POST', body: {node_id: target.value || null, version: version.value, plan: plan.value}});
    await router.push(`/nodes/operations/${result.operation_id}`);
  } catch (e) { error.value = publicError(e, t) }
  finally { busy.value = false }
}
onMounted(load);
</script>
<template>
  <PageHeader :title="uiText('Updates')" />
  <ElAlert v-if="error" :title="error" type="error" :closable="false" />
  <div class="update-controls">
    <label>{{ uiText('Update target') }}
      <ElSelect v-model="target" :disabled="busy" :aria-label="uiText('Update target')">
        <ElOption label="LazGate" value="" />
        <ElOption v-for="node in nodes" :key="node.id" :label="`VPS — ${node.name}`" :value="node.id" />
      </ElSelect>
    </label>
    <label>{{ uiText('Target release') }}
      <ElSelect v-model="version" :disabled="busy" :aria-label="uiText('Target release')">
        <ElOption v-for="release in releases" :key="release" :label="release" :value="release" />
      </ElSelect>
    </label>
    <ElButton :loading="busy" :disabled="!version" @click="prepare">{{ uiText('Inspect and prepare plan') }}</ElButton>
  </div>
  <p v-if="target">{{ uiText('Components on this VPS are updated together.') }}</p>
  <p v-else>{{ uiText('LazGate is updated separately. The interface will temporarily disconnect during restart.') }}</p>
  <p v-if="!busy && !releases.length && !error">{{ uiText('No releases supporting managed updates have been published yet.') }}</p>
  <template v-if="plan">
    <ElTable :data="plan.components">
      <ElTableColumn prop="installed.component" :label="uiText('Component')" />
      <ElTableColumn prop="installed.version" :label="uiText('Current version')" />
      <ElTableColumn prop="target.version" :label="uiText('Target version')" />
      <ElTableColumn :label="uiText('Services to stop')"><template #default="{row}">{{ row.stops.join(', ') || uiText('Not required') }}</template></ElTableColumn>
    </ElTable>
    <p>{{ uiText('Related nodes:') }} {{ (plan.node_ids || []).map(id => nodes.find(n => n.id === id)?.name || id).join(', ') || uiText('None') }}</p>
    <p>{{ uiText('VPN may be interrupted. Steps, commands and results will appear in the operation log.') }}</p>
    <ElButton type="primary" :loading="busy" @click="start">{{ uiText('Start update') }}</ElButton>
  </template>
</template>
<style scoped>
.update-controls {display:flex;gap:16px;flex-wrap:wrap;align-items:end;margin:24px 0}
label {display:grid;gap:8px;min-width:240px}
</style>
