<script setup lang="ts">
import { computed, inject, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import { ElAlert, ElButton, ElDialog } from 'element-plus';
import { adminContext } from '../context';
import { operationReason, operationTarget, operationState } from '../nodes/operationProgress';
import { serviceName } from '@shared/serviceName';
import { formatDateTime } from '@shared/datetime';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { useI18n } from '@shared/i18n';
import ConfigurationView from '../settings/ConfigurationView.vue';
import PageHeader from '../PageHeader.vue';

interface Target { id: string; name: string }
interface Option { version: string; panels?: string[]; immediate: boolean; installed_panel: boolean }
interface Inspection { current: string; host_id: string; options: Option[] | null; error?: string }
interface Plan {
  ufw_activation?: {
    policies?: Record<string,string>;
    blockers?: string[];
    entries?: { family:number; direction:string; transport?:string; port?:number; reason:string; detail:string; source?:string; destination?:string; input_interface?:string; output_interface?:string }[];
  };
  inventory?: { host_id?:string; ufw_mode?: "absent" | "inactive" | "active" };
  id: string; components: { installed: { component: string; version: string }; target: { version: string }; stops: string[] }[];
  order: { component: string; action: string; label?: string }[]; node_ids: string[];
}
interface Catalog { checked_ms: number; error?: string; check_failed?: boolean; panel?: {current?: string; available?: string; inspection_failed?: boolean} }
interface Choice { enable_ufw?:boolean; node_id: string | null; version: string }
interface Operation { id: string; node_id: string; node_name: string; kind: string; state: string; release_version?: string; finished_at_ms?: number }
const session = inject(adminContext)!;
const canManage = computed(() => session.can('settings:write') && session.can('nodes:write'));
const { t } = useI18n();
const route = useRoute();
const panelID = 'panel';
const targets = ref<Target[]>([]);
const catalog = ref<Catalog>();
const inspections = ref<Record<string, Inspection>>({});
const picks = ref<Record<string, string>>({});
const operations = ref<Operation[]>([]);
const loading = ref(false), busy = ref(false), error = ref(''), journalError = ref('');
const review = ref<{targets: Choice[]; plans: Plan[]; skipped: string[]; names: string[]; ceiling?:string}>();
const dialog = ref(false);
let request: AbortController | undefined;
let journalRequest: AbortController | undefined;
let checkRequest: AbortController | undefined;
const checking = ref(false);
const display = (version?: string) => version?.replace(/^v/, '') || '—';
const host = (id: string) => id === panelID ? panelID : inspections.value[id]?.host_id || id;
function selected(id: string, options: Option[]) {
  if (id === panelID && picks.value[panelID] === '') return undefined;
  return options.find(o => o.version === picks.value[host(id)]) || options[0];
}
const panel = computed(() => active(panelID) ? undefined : selected(panelID, inspections.value[panelID]?.options || []));
function options(id: string) {
  const values = inspections.value[id]?.options || [];
  if (id === panelID) return values;
  const version = panel.value?.version;
  return values.filter(o => version ? o.panels?.includes(version) : o.installed_panel);
}
function pick(id: string, version: string) {
  picks.value[host(id)] = version;
  if (id === panelID) {
    for (const target of targets.value.slice(1)) {
      if (inspections.value[target.id] && !options(target.id).some(o => o.version === picks.value[host(target.id)])) delete picks.value[host(target.id)];
    }
  }
}
function active(id: string) {
  return operations.value.find(o => !o.finished_at_ms && (id === panelID ? o.kind === 'release.lazgate' : host(o.node_id) === host(id)));
}
const eligible = computed(() => {
  const seen = new Set<string>();
  return targets.value.filter(row => {
    if (!selected(row.id,options(row.id)) || active(row.id) || seen.has(host(row.id))) return false;
    seen.add(host(row.id)); return true;
  });
});
async function loadJournal() {
  if (!canManage.value) return;
  journalRequest?.abort();
  journalRequest = new AbortController();
  const { signal } = journalRequest;
  try {
    const data = await session.json<Operation[]>('/nodes/operations?kind=release', {signal});
    if (!signal.aborted) {
      const previous = operations.value;
      operations.value = (data || []).filter(o => o.kind.startsWith('release.'));
      journalError.value = '';
      const activeIDs = new Set(operations.value.filter(op => !op.finished_at_ms).map(op => op.id));
      if (previous.some(op => !op.finished_at_ms && !activeIDs.has(op.id))) void load();
    }
  } catch (e) { if (!signal.aborted) journalError.value = publicError(e,t) }
}
async function checkNow() {
  if (checking.value || busy.value) return;
  checking.value = true;
  checkRequest = new AbortController();
  const {signal} = checkRequest;
  let failure = '';
  try {
    await session.json('/updates?check=1', {method:'POST', signal});
  } catch (e) {
    failure = publicError(e,t);
  }
  if (signal.aborted) return;
  try {
    await load();
    if (failure && !signal.aborted) error.value = failure;
  } finally { checking.value = false }
}
async function load() {
  request?.abort(); request = new AbortController();
  const {signal} = request;
  loading.value = true; error.value = '';
  try {
    const data = await session.json<{catalog: Catalog; nodes: Target[]}>('/updates', {signal});
    if (signal.aborted) return;
    catalog.value = data.catalog;
    if (!canManage.value) return;
    targets.value = [{id:panelID, name:serviceName.value}, ...(data.nodes || [])];
    await nextTick(); focusNode();
    const pending = [...targets.value];
    async function inspect() {
      while (pending.length && !signal.aborted) {
        const row = pending.shift()!;
        try {
          const info = await session.json<Inspection>(`/updates?inspect=${row.id}`, {signal});
          if (!signal.aborted) inspections.value[row.id] = info;
        } catch(e) {
          if (!signal.aborted) inspections.value[row.id] = {host_id:'',current:'',options:[],error:publicError(e,t)};
        }
      }
    }
    await Promise.all(Array.from({length: Math.min(4,pending.length)}, inspect));
    if (signal.aborted) return;
    for (const row of targets.value) {
      const key = host(row.id), choice = picks.value[key];
      if (choice && !inspections.value[row.id]?.error && !options(row.id).some(o => o.version === choice)) {
        delete picks.value[key];
      }
    }
  } catch(e) {
    if (!signal.aborted) error.value = publicError(e,t);
  }
  finally { if (!signal.aborted) loading.value = false }
}
let focusedNode: string | undefined;
function focusNode() {
  const id = route.query.node_id;
  if (typeof id !== 'string') { focusedNode = undefined; return }
  if (focusedNode === id) return;
  const row = document.getElementById('update-'+id);
  if (row) { row.focus(); focusedNode = id } else { focusedNode = undefined }
}
async function prepare(rows: Target[], all = false) {
  busy.value = true; error.value = '';
  const choices = rows.map(r => ({node_id:r.id === panelID ? null : r.id, version:selected(r.id,options(r.id))!.version}));
  try {
    const ceiling = !all && choices[0].node_id && !selected(rows[0].id,options(rows[0].id))?.installed_panel ? panel.value?.version : undefined;
    const plans = await session.json<Plan[]>('/updates',{method:'POST',body:{targets:choices,panel_version:ceiling}});
    const names = rows.map((r,i) => r.id === panelID ? r.name : targets.value.filter(n => plans[i].node_ids?.includes(n.id)).map(n=>n.name).join(', ') || r.name);
    review.value = {targets:choices, plans, names, ceiling, skipped:all ? targets.value.filter(r=>inspections.value[r.id]?.error).map(r=>r.name) : []};
    dialog.value = true;
  } catch(e) { error.value = publicError(e,t) }
  finally { busy.value = false }
}
// A co-located panel updates first. The VPS operation owns the choice after
// both releases have reached their target configuration.
function firewallOwner(plans:Plan[],index:number) {
  const id=plans[index].inventory?.host_id;
  return !id || !plans.slice(index+1).some(plan=>plan.inventory?.host_id===id);
}
async function reviewFirewall(index:number, enabled:boolean) {
  const prior=review.value;
  if (!prior || busy.value) return;
  busy.value=true;
  error.value='';
  const choices=prior.targets.map((c,i)=>i===index?{...c,enable_ufw:enabled}:c);
  try {
    const plans=await session.json<Plan[]>('/updates',{method:'POST',body:{targets:choices,panel_version:prior.ceiling}});
    review.value={...prior,targets:choices,plans};
  } catch(e) { error.value=publicError(e,t); dialog.value=false }
  finally { busy.value=false }
}
async function start() {
  if (!review.value || busy.value) return;
  busy.value = true; error.value = '';
  const {targets,plans,ceiling} = review.value;
  try {
    await session.json('/updates',{method:'POST',body:{apply:true,panel_version:ceiling,targets:targets.map((c,i)=>({...c,plan:plans[i]}))}});
    dialog.value = false;
    await loadJournal();
    void load();
  } catch(e) { dialog.value=false; error.value = publicError(e,t) }
  finally { busy.value = false }
}
watch(()=>route.query.node_id,focusNode);
watch(session.operationsRevision, loadJournal);
onMounted(()=>{void load();void loadJournal()});
onUnmounted(()=>{checkRequest?.abort(); request?.abort(); journalRequest?.abort()});
</script>
<template>
  <PageHeader :title="uiText('Updates')" back="/administration" :refresh="!canManage" :loading="loading" :disabled="busy" @refresh="load" />
  <ElAlert v-if="error || journalError" :title="error || journalError" type="error" :closable="false" />
  <ElButton v-if="canManage" :loading="checking" :disabled="busy" @click="checkNow">{{ uiText('Check now') }}</ElButton>
  <p v-if="catalog">{{ catalog.checked_ms ? uiText('Last successful release check: {time}', {time:formatDateTime(catalog.checked_ms)}) : uiText('No successful release check yet') }}</p>
  <ElAlert v-if="catalog?.error" :title="catalog.error" type="warning" :closable="false" />
  <ElAlert v-if="catalog?.check_failed" :title="uiText('Release catalog check failed')" type="warning" :closable="false" />
  <template v-if="!canManage">
    <p v-if="catalog?.panel?.current">{{ serviceName }} · {{ uiText('Current version') }} {{ display(catalog.panel.current) }}</p>
    <p v-if="catalog?.panel?.available">{{ uiText('New version available') }} <strong>{{ display(catalog.panel.available) }}</strong></p>
    <p v-else-if="catalog?.panel?.inspection_failed || (catalog?.checked_ms && !catalog.panel?.current)">{{ uiText('Panel compatibility could not be verified') }}</p>
    <p v-else-if="catalog?.checked_ms">{{ uiText('No updates available') }}</p>
  </template>
  <template v-else>
  <ElButton type="primary" :disabled="checking || loading || busy || !eligible.length" @click="prepare(eligible,true)">{{ uiText('Update all') }}</ElButton>
  <div class="table-wrap">
    <table>
      <thead><tr><th>{{ uiText('Update target') }}</th><th>{{ uiText('Current version') }}</th><th>{{ uiText('New version') }}</th><th>{{ uiText('Action') }}</th></tr></thead>
      <tbody><tr v-for="row in targets" :id="'update-'+row.id" :key="row.id" tabindex="-1">
        <th scope="row">{{ row.name }}</th><td>{{ display(inspections[row.id]?.current) }}</td>
        <td>
          <span v-if="active(row.id)?.release_version">{{ display(active(row.id)?.release_version) }}</span>
          <span v-else-if="!inspections[row.id]">{{ uiText('Checking…') }}</span>
          <span v-else-if="inspections[row.id].error">{{ operationReason(inspections[row.id].error!) }}</span>
          <select v-else-if="options(row.id).length" :aria-label="uiText('New version for {name}',{name:row.name})" :disabled="busy || !!active(row.id)" :value="selected(row.id,options(row.id))?.version || ''" @change="pick(row.id,($event.target as HTMLSelectElement).value)">
            <option v-if="row.id===panelID" value="">{{ uiText('Do not update') }}</option>
            <option v-for="o in options(row.id)" :key="o.version" :value="o.version">{{ display(o.version) }}</option>
          </select>
          <span v-else-if="catalog?.checked_ms">{{ uiText('No updates available') }}</span>
          <span v-else>—</span>
        </td>
        <td>
          <RouterLink v-if="active(row.id)" :to="'/nodes/operations/'+active(row.id)!.id">{{ operationState(active(row.id)!.state) }}</RouterLink>
          <ElButton v-else-if="inspections[row.id]?.error" :disabled="loading || busy" @click="load">{{ uiText('Check again') }}</ElButton>
          <template v-else-if="selected(row.id,options(row.id))">
            <ElButton :disabled="checking || busy || !selected(row.id,options(row.id))?.immediate" @click="prepare([row])">{{ uiText('Update now') }}</ElButton>
            <small v-if="!selected(row.id,options(row.id))?.immediate">{{ uiText('First update “{name}” to {version}',{name:serviceName,version:display(panel?.version)}) }}</small>
          </template>
        </td>
      </tr></tbody>
    </table>
  </div>
  <ul v-if="operations.length"><li v-for="op in operations" :key="op.id"><RouterLink :to="'/nodes/operations/'+op.id">{{ operationTarget(op) }}<template v-if="op.release_version"> → {{ display(op.release_version) }}</template> — {{ operationState(op.state) }}</RouterLink></li></ul>
  <ElDialog v-model="dialog" :title="uiText('Review updates')" width="min(620px,95vw)">
    <template v-if="review">
      <section v-for="(plan,i) in review.plans" :key="plan.id"><h3>{{ review.names[i] }} → {{ display(review.targets[i].version) }}</h3>
        <label v-if="review.targets[i].node_id && firewallOwner(review.plans,i) && (plan.inventory?.ufw_mode === 'inactive' || plan.inventory?.ufw_mode === 'absent')">
          <input type="checkbox" :checked="!!review.targets[i].enable_ufw" :disabled="busy" @change="reviewFirewall(i,($event.target as HTMLInputElement).checked)" />
          {{ uiText('Enable UFW if it is disabled') }}
        </label>
        <p v-if="!review.targets[i].node_id && firewallOwner(review.plans,i) && ['inactive','absent'].includes(plan.inventory?.ufw_mode || '')">{{ uiText('Enabling UFW requires an external SSH check.') }}</p>
        <template v-if="plan.ufw_activation">
          <p>{{ uiText('UFW activation applies to this entire VPS.') }}</p>
          <p v-if="plan.inventory?.ufw_mode === 'absent'">{{ uiText('UFW will be installed inactive. Its rules and policies will be checked before activation.') }}</p>
          <p v-if="plan.ufw_activation.policies">INPUT {{ plan.ufw_activation.policies.incoming }} · OUTPUT {{ plan.ufw_activation.policies.outgoing }} · FORWARD {{ plan.ufw_activation.policies.routed }}</p>
          <ul v-if="plan.ufw_activation.entries?.length"><li v-for="(entry,n) in plan.ufw_activation.entries" :key="n">IPv{{ entry.family }} {{ entry.direction }} {{ entry.transport }} {{ entry.port }} {{ entry.source }} {{ entry.input_interface }} → {{ entry.destination }} {{ entry.output_interface }} · {{ entry.reason }} · {{ entry.detail }}</li></ul>
          <ElAlert v-for="(reason,n) in plan.ufw_activation.blockers" :key="n" :title="uiText(reason)" type="warning" :closable="false" />
        </template>
        <p v-else-if="!firewallOwner(review.plans,i)">{{ uiText('UFW is reviewed with the other components on this VPS.') }}</p>
        <p v-else-if="plan.inventory?.ufw_mode === 'inactive'">{{ uiText('UFW is disabled. This update requires no UFW rules.') }}</p>
        <p v-else-if="plan.inventory?.ufw_mode === 'absent'">{{ uiText('UFW is not installed. This update requires no UFW rules.') }}</p>
        <p v-else-if="plan.inventory?.ufw_mode === 'active'">{{ uiText('UFW is active.') }}</p>
        <ConfigurationView :view="{version:1,kind:review.targets[i].node_id ? 'release.vps' : 'release.lazgate',name:review.names[i],
          requested:{components:plan.components.map(c=>({component:c.installed.component,from:c.installed.version,target:c.target.version,stops:c.stops})),
            order:plan.order,activate_ufw:!!plan.ufw_activation}}" compact />
      </section>
      <p v-if="review.skipped.length">{{ uiText('Inspection failed: {names}',{names:review.skipped.join(', ')}) }}</p>
    </template>
    <template #footer><ElButton @click="dialog=false">{{ uiText('Cancel') }}</ElButton><ElButton type="primary" :loading="busy" :disabled="busy || review?.plans.some(p=>!!p.ufw_activation?.blockers?.length)" @click="start">{{ uiText('Start update') }}</ElButton></template>
  </ElDialog>
  </template>
</template>
<style scoped>
.table-wrap { overflow-x:auto; margin:16px 0 }
table { width:100%; border-collapse:collapse; text-align:start }
th,td { text-align:start; padding:12px; border-bottom:1px solid var(--el-border-color-lighter) }
thead { color:var(--el-text-color-secondary) }
tr:focus { outline:2px solid var(--el-color-primary); outline-offset:-2px }
select { font:inherit; color:inherit; background:var(--el-fill-color-blank); border:1px solid var(--el-border-color); padding:6px; border-radius:4px }
small { display:block; margin-top:4px }
</style>
