<script setup lang="ts">
import { uiText, uiLanguage } from '@shared/uiText';
import { computed, inject, nextTick, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElForm, ElSkeleton, ElStep, ElSteps, type FormInstance } from 'element-plus';
import { ArrowLeft, ArrowRight } from '@element-plus/icons-vue';
import { adminContext } from '../context';
import type { Node } from '../models';
import { publicError } from '@shared/error';
import { APIError } from '@shared/api';
import serverDiagnostics from '@shared/locales/serverDiagnostics.json';
import { amneziaDraft, amneziaPayload, hysteriaDraft, hysteriaPayload, type SettingsModel } from './model';
import { amneziaErrors, amneziaSections } from './amnezia';
import { hysteriaErrors, hysteriaSections, outboundFields } from './hysteria';
import SettingsEditor from './SettingsEditor.vue';
import MasqueSettings from './MasqueSettings.vue';
import { masqueSections, masqueErrors } from './masque';
import SectionSteps from './SectionSteps.vue';
import { sectionValidation } from './validation';
import { useWizardEnter } from './wizardEnter';
import { clientProfilesChanged, settingsChanges, type Change } from './review';
import PageHeader from '../PageHeader.vue';
import NetworkFields from './NetworkFields.vue';
import { addressErrors, type DDNSChoice } from '../install/publicAddress';
import PreflightReport, {type CheckReport} from './PreflightReport.vue';

const session = inject(adminContext)!; const route = useRoute(), router = useRouter(); const { t } = useI18n();
const id = computed(() => String(route.params.id));
const node = ref<Node>(), draft = ref<SettingsModel>(), loading = ref(false), pending = ref(false), uploading = ref(false), error = ref(''), active = ref('main'), form = ref<FormInstance>();
const attempted = ref(false);
const stage = ref(0), changes = ref<Change[]>([]);
const checkReport = ref<CheckReport>(), checking = ref(false);
const managedCascade = ref<{ exit_id: string; exit_name: string; outbound: string; rules: string[] }>();
const cascadeServers = ref<string[]>([]);
let checkRequest = new AbortController();
function backToSettings() {
  checkRequest.abort(); checking.value = false; checkReport.value = undefined;
  stage.value = 0; reviewed = undefined; error.value = '';
}
async function checkSettings() {
  if (!reviewed || pending.value || checking.value || readonly.value) return;
  checkRequest.abort(); checkRequest = new AbortController(); const { signal } = checkRequest;
  stage.value = 2; checking.value = true; checkReport.value = undefined; error.value = '';
  try { const result = await session.json<CheckReport>(path.value, { method: 'POST', body: reviewed, signal }); if (!signal.aborted) checkReport.value = result }
  catch (reason) { if (!signal.aborted) error.value = publicError(reason, t) }
  finally { if (!signal.aborted) checking.value = false }
}
const updateClientProfiles = ref(false);
const ddnsChoices=ref<DDNSChoice[]>([]),ddnsLoading=ref(false),ddnsLoadError=ref(false);
async function loadDDNS(){
 const {signal}=request;ddnsLoading.value=true;ddnsLoadError.value=false;
 try{const response=await session.json<{items:DDNSChoice[]}>('/ddns',{signal});if(!signal.aborted)ddnsChoices.value=response.items}
 catch{if(!signal.aborted)ddnsLoadError.value=true}
 finally{if(!signal.aborted)ddnsLoading.value=false}
}
let original: SettingsModel | undefined, reviewed: SettingsModel | undefined;
const awg = computed(() => node.value?.type === 'native_amneziawg');
const masque = computed(() => node.value?.type === 'native_masque');
const sections = computed(() => masque.value ? masqueSections : awg.value ? amneziaSections : hysteriaSections);
const errors = computed(() => {
  const value = draft.value;
  if (!value) return {};
  const issues = masque.value ? masqueErrors(value) : awg.value ? amneziaErrors(value) : hysteriaErrors(value);
  if(value.network?.ddns){
    const binding=value.network.ddns;
    const errors=addressErrors({mode:'ddns',manual:'',...binding},ddnsChoices.value);
    if(Object.keys(errors).length)issues.endpoint_host=Object.values(errors)[0]!;
  }
  if (value.header_protection_key && !value.confirm_key_change) issues.header_protection_key ||= uiText("Confirm the header protection key change");
  return issues;
});
const sectionIndex = computed(() => sections.value.findIndex(section => section.id === active.value));
const sectionErrors = computed(() => draft.value ? sectionValidation(sections.value, draft.value, errors.value) : new Map<string, string | undefined>());
const continuationAttempt = ref('');
const continuationID = typeof route.query.continuation === 'string' ? route.query.continuation : '';
const path = computed(() => `/nodes/${encodeURIComponent(id.value)}/${masque.value ? 'masque-settings' : awg.value ? 'amnezia-settings' : 'hysteria-settings'}${continuationID ? `?continuation=${encodeURIComponent(continuationID)}&attempt_id=${encodeURIComponent(continuationAttempt.value)}` : ''}`);
const readonly = computed(() => !session.can('nodes:write'));
const maintenance = computed(() => node.value?.status === 'maintenance');
let request = new AbortController();
const cloneDraft = (value: SettingsModel) => masque.value ? structuredClone(value) : awg.value ? amneziaDraft(value) : hysteriaDraft(value);
const applyDraft = (value: SettingsModel) => { draft.value = cloneDraft(value) };
async function load() {
  backToSettings(); managedCascade.value = undefined;
  request.abort(); request = new AbortController(); const { signal } = request;
  loading.value = true; error.value = '';
  stage.value = 0; changes.value = []; updateClientProfiles.value = false; reviewed = undefined; attempted.value = false;
  try {
    const details = await session.json<{ node: Node; operation?: { id: string } }>(`/nodes/${encodeURIComponent(id.value)}`, { signal });
    if (signal.aborted) return; node.value = details.node;
    if (details.operation && details.operation.id !== continuationID) { await router.replace(`/nodes/operations/${encodeURIComponent(details.operation.id)}`); return }
    if (!['native_hysteria', 'native_amneziawg', 'native_masque'].includes(node.value.type)) throw Error('Unsupported server type');
    if (continuationID) { const op = await session.json<{attempt_id: string}>(`/nodes/operations/${encodeURIComponent(continuationID)}`, {signal}); continuationAttempt.value = op.attempt_id }
    const value = await session.json<SettingsModel>(path.value, { signal });
    if (!signal.aborted) {
      await loadDDNS();if(signal.aborted)return;
      original = cloneDraft(value);
      managedCascade.value = value.managed_cascade;
      cascadeServers.value = value.cascade_servers || [];
      applyDraft(value);
      if ((continuationID || typeof route.query.retry === 'string') && !readonly.value) {
        const candidate = await session.json<SettingsModel>(`/nodes/operations/${encodeURIComponent(continuationID || String(route.query.retry))}/draft?node_id=${encodeURIComponent(id.value)}`, { signal });
        if (!signal.aborted) applyDraft({ ...candidate, config_version_ms: value.config_version_ms });
      }
    }
  } catch (reason) { if (!signal.aborted) error.value = publicError(reason, t) }
  finally { if (!signal.aborted) loading.value = false }
}
function changeLabel(path: string) {
  const networkLabels:Record<string,string>={'network.outgoing_ipv6':"Allow outbound IPv6",'network.ddns.entry_id':'DDNS','network.ddns.subdomain':"Subdomain",'network.ddns.ip_mode':"IP version",'network.ddns.ipv4':'IPv4','network.ddns.ipv6':'IPv6','network.ddns':'DDNS'};
  if(networkLabels[path])return uiText(networkLabels[path]);
  if (path === 'header_protection_key') return uiText("Header protection key");
  if (path === 'file_set_id') return uiText("Masquerade files");
  if (path.startsWith('settings.blocked_countries') || path.startsWith('blocked_countries')) return uiText("Country blocking");
  const outbound = /^settings\.outbounds\.(\d+)/.exec(path);
  const fields = outbound ? outboundFields(Number(outbound[1])) : sections.value.flatMap(section => section.fields);
  const label = fields.find(field => field.path === path || path.startsWith(field.path + '.'))?.label;
  return outbound ? `${uiText("Outbound")} ${Number(outbound[1]) + 1}: ${label ? uiText(label) : path.split('.').at(-1)}` : label ? uiText(label) : path;
}
function changeValue(change:Change,value:string){
 if(change.path==='network.ddns.entry_id'){
  const entry=ddnsChoices.value.find(e=>e.id===value);if(entry)return `${entry.name} (${entry.subdomain}.${entry.domain})`;
 }
 return value;
}
function selectSection(id: string) {
  if (pending.value || uploading.value) return;
  active.value = id; attempted.value = false; error.value = '';
}
async function validateSettings(all: boolean) {
  attempted.value = true;
  error.value = '';
  const invalid = sections.value.find(section => (all || section.id === active.value) && sectionErrors.value.get(section.id));
  if (invalid) {
    active.value = invalid.id;
    await nextTick();
    await form.value?.validate().catch(() => false);
    error.value = sectionErrors.value.get(invalid.id) || '';
    return false;
  }
  return Boolean(await form.value?.validate().catch(() => false));
}
async function nextSection() {
  if (pending.value || uploading.value || readonly.value) return;
  const next = sections.value[sectionIndex.value + 1];
  if (!next) return review();
  if (await validateSettings(false)) selectSection(next.id);
}
const enterNext = useWizardEnter(() => !!draft.value && stage.value === 0 && !loading.value && !pending.value && !uploading.value && !readonly.value, nextSection);
async function review() {
  if (!draft.value || !original || stage.value !== 0 || pending.value || uploading.value || readonly.value) return;
  if (!await validateSettings(true)) return;
  try {
    const payload = masque.value ? (value: SettingsModel) => JSON.parse(JSON.stringify(value)) as SettingsModel : awg.value ? amneziaPayload : hysteriaPayload;
    reviewed = payload(draft.value);
    const previous = payload(original);
    changes.value = settingsChanges(previous, reviewed);
    updateClientProfiles.value = masque.value ? settingsChanges({endpoint_host:previous.endpoint_host,auth:previous.settings.auth_mode,listeners:previous.settings.listeners,tcp:previous.settings.tcp.enabled,udp:previous.settings.udp.enabled},{endpoint_host:reviewed.endpoint_host,auth:reviewed.settings.auth_mode,listeners:reviewed.settings.listeners,tcp:reviewed.settings.tcp.enabled,udp:reviewed.settings.udp.enabled}).length>0 : clientProfilesChanged(awg.value, previous, reviewed);
    stage.value = 1;
  } catch (reason) { error.value = publicError(reason, t) }
}
async function save() {
  if (!reviewed || stage.value !== 2 || !checkReport.value?.ok || checking.value || !changes.value.length || pending.value || readonly.value) return;
  const { signal } = request;
  pending.value = true; error.value = '';
  try {
    const result = await session.json<{ operation_id?: string; saved?: boolean }>(path.value, { method: 'PUT', body: reviewed, signal });
    if (!signal.aborted) await router.replace(result.saved ? `/nodes/${encodeURIComponent(id.value)}` : `/nodes/operations/${encodeURIComponent(result.operation_id!)}`);
  } catch (reason) { if (!signal.aborted) error.value = reason instanceof APIError && Object.hasOwn(serverDiagnostics.ddns,reason.detail) ? uiText(reason.detail) : publicError(reason, t) }
  finally { if (!signal.aborted) pending.value = false }
}
watch(id, () => { draft.value = undefined; node.value = undefined; pending.value = false; active.value = 'main'; void load() }, { immediate: true });
watch(uiLanguage, async () => {
  if (!attempted.value || stage.value !== 0) return;
  if (error.value) error.value = sectionErrors.value.get(active.value) || '';
  await nextTick();
  await form.value?.validate().catch(() => false);
});
onUnmounted(() => { request.abort(); checkRequest.abort(); draft.value = undefined });
</script>

<template>
  <PageHeader :title="node ? `${uiText('Settings')} ${masque ? 'MASQUE' : awg ? 'AmneziaWG' : 'Hysteria2'}` : uiText('Server settings')" :back="`/nodes/${encodeURIComponent(id)}`" refresh :loading="loading" :disabled="pending || uploading" @refresh="load" />
  <ElAlert v-if="continuationID" :title="uiText('Saving updates the stopped operation. Completed steps stay completed; continue from the operation log.')" type="info" :closable="false" />
  <ElAlert v-if="error" :title="uiText(error)" type="error" :closable="false" show-icon class="form-error" />
  <ElSkeleton v-if="loading" :rows="8" animated />
  <ElAlert v-if="maintenance" class="form-error" type="info" :closable="false" show-icon :title="uiText('Settings will be saved and applied when the server returns to service')" />
  <ElSteps v-if="!loading && draft" :active="stage" finish-status="success" class="install-navigation">
    <ElStep :title="uiText('Settings')" /><ElStep :title="uiText('Confirmation')" /><ElStep :title="uiText('Review')" :status="stage === 2 && checkReport ? (checkReport.ok ? 'success' : 'error') : undefined" /><ElStep :title="uiText('Applying settings')" />
  </ElSteps>
  <ElForm autocomplete="off" v-if="!loading && draft && stage === 0" ref="form" :model="draft" :disabled="pending" label-position="left" label-width="180px" class="protocol-form" novalidate @submit.prevent="nextSection" @keydown="enterNext">
    <SectionSteps :sections="sections" :active="active" :errors="sectionErrors" :disabled="uploading || pending" @select="selectSection" />
    <div :inert="readonly"><component :is="masque ? MasqueSettings : SettingsEditor" :active="active" :awg="awg" :model="draft" :errors="errors" :disabled="pending || readonly" :attempted="attempted" :custom-endpoint="!!draft.network" @busy="uploading = $event">
      <template v-if="draft.network" #main-endpoint><NetworkFields :hide-port="masque" :model="draft" :choices="ddnsChoices" :loading="ddnsLoading" :load-error="ddnsLoadError" :errors="errors" :attempted="attempted" @reload="loadDDNS"/></template>
    </component></div>
    <section v-if="managedCascade && active === 'routing'" class="managed-cascade">
      <h3>{{ uiText("Managed by the cascade") }}</h3>
      <p>{{ uiText("Outbound") }}: <code>{{ managedCascade.outbound }}</code> → {{ managedCascade.exit_name }}</p>
      <pre v-for="(rule, index) in managedCascade.rules" :key="index">{{ rule }}</pre>
      <RouterLink to="/cascades">{{ uiText("Cascades") }}</RouterLink>
    </section>
    <div class="install-actions">
      <RouterLink :to="`/nodes/${encodeURIComponent(id)}`"><ElButton>{{ uiText("Cancel") }}</ElButton></RouterLink>
      <div class="modal-actions">
        <ElButton :disabled="sectionIndex <= 0 || uploading" :icon="ArrowLeft" @click="selectSection(sections[sectionIndex - 1]!.id)">{{ uiText("Back") }}</ElButton>
        <ElButton v-if="sectionIndex < sections.length - 1" native-type="submit" :disabled="uploading || readonly" :icon="ArrowRight">{{ uiText("Next") }}</ElButton>
        <ElButton type="primary" :disabled="uploading || readonly" @click="review">{{ uiText("Finish configuration") }}</ElButton>
      </div>
    </div>
  </ElForm>
  <section v-if="!loading && draft && stage === 1">
    <div v-if="changes.length" class="settings-review">
      <table><thead><tr><th>{{ uiText("Parameter") }}</th><th>{{ uiText("Before") }}</th><th>{{ uiText("After") }}</th></tr></thead>
        <tbody><tr v-for="change in changes" :key="change.path"><th scope="row">{{ changeLabel(change.path) }}</th><td>{{ changeValue(change,change.before) }}</td><td>{{ changeValue(change,change.after) }}</td></tr></tbody>
      </table>
    </div>
    <p v-else>{{ uiText("No changes") }}</p>
    <ElAlert v-if="!maintenance && changes.length && cascadeServers.length" :title="uiText('This server is part of a cascade. Related settings will be updated automatically; connections may briefly be interrupted on: {servers}.', { servers: cascadeServers.join(', ') })" type="warning" :closable="false" show-icon class="settings-apply-notice" />
    <ElAlert v-if="!maintenance && !awg && changes.length" :title="masque ? uiText('Applying these settings will restart MASQUE and disconnect current sessions.') : uiText('Applying changes will restart Hysteria2 and interrupt active connections.')" type="warning" :closable="false" show-icon class="settings-apply-notice" />
    <ElAlert v-if="updateClientProfiles" :title="uiText('After applying changes, device configurations must be updated.')" type="warning" :closable="false" show-icon class="settings-apply-notice" />
    <div class="modal-actions"><ElButton :disabled="pending" :icon="ArrowLeft" @click="backToSettings">{{ uiText("Back") }}</ElButton><ElButton type="primary" :disabled="!changes.length || readonly" @click="checkSettings">{{ uiText("Run checks") }}</ElButton></div>
  </section>
  <section v-if="!loading && draft && stage === 2" aria-live="polite">
    <ElSkeleton v-if="checking" :rows="3" animated />
    <PreflightReport v-else-if="checkReport" :report="checkReport" />
    <div class="modal-actions">
      <ElButton :disabled="pending" :icon="ArrowLeft" @click="backToSettings">{{ uiText("Back") }}</ElButton>
      <ElButton :disabled="pending || checking" @click="checkSettings">{{ uiText("Run checks again") }}</ElButton>
      <ElButton type="primary" :loading="pending" :disabled="checking || !checkReport?.ok || readonly" @click="save">{{ uiText("Apply") }}</ElButton>
    </div>
  </section>
</template>

<style scoped>
.settings-review { overflow-x: auto; }
.preflight-checks { list-style: none; padding: 0; display: grid; gap: 12px; }
.managed-cascade { padding-block: 16px; }
.managed-cascade pre { white-space: pre-wrap; overflow-wrap: anywhere; color: var(--el-text-color-regular); }
.settings-review table { width: 100%; border-collapse: collapse; }
.settings-review :is(th, td) { padding: 10px; border-bottom: 1px solid var(--el-border-color); text-align: left; vertical-align: top; white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
