<script setup lang="ts">
import PreferenceControls from '@shared/PreferenceControls.vue';
import SSHTrustDialog from '../nodes/SSHTrustDialog.vue';
import { uiText, uiLanguage } from '@shared/uiText';
import { passwordInputAttributes } from '@shared/passwordInput';
import { computed, inject, nextTick, onBeforeUnmount, reactive, ref, toRef, watch } from 'vue';
import { onBeforeRouteLeave, useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElForm, ElFormItem, ElInput, ElInputNumber, ElOption, ElSelect, ElRadio, ElRadioGroup, ElStep, ElSteps, type FormInstance } from 'element-plus';
import { ArrowLeft, ArrowRight } from '@element-plus/icons-vue';
import { adminContext } from '../context';
import { publicError } from '@shared/error';
import { APIError } from '@shared/api';
import serverDiagnostics from '@shared/locales/serverDiagnostics.json';
import installDefaults from '../../../agent/operations/configview/installation-defaults.json';
import ConfigurationView from '../settings/ConfigurationView.vue';
import {reviewValues} from '../settings/configuration';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import SettingsEditor from '../settings/SettingsEditor.vue';
import MasqueSettings from '../settings/MasqueSettings.vue';
import { shoesDraft, shoesSections, shoesErrors } from '../settings/shoes';
import LinuxSettings from '../settings/LinuxSettings.vue';
import type {Inspection} from '../settings/linux';
import ShoesSettings from '../settings/ShoesSettings.vue';
import { masqueErrors, masqueSections } from '../settings/masque';
import SectionSteps from '../settings/SectionSteps.vue';
import PageHeader from '../PageHeader.vue';
import { sectionForPath, sectionValidation } from '../settings/validation';
import { useWizardEnter } from '../settings/wizardEnter';
import FieldHelp from '@shared/FieldHelp.vue';
import { hysteriaHelp } from '../settings/hysteriaHelp';
import { amneziaErrors, amneziaSections } from '../settings/amnezia';
import { hysteriaErrors, hysteriaSections } from '../settings/hysteria';
import { fieldError, amneziaDraft, hysteriaDraft } from '../settings/model';
import { defaults, identityErrors, installPayload, parseIP, type Identity, type Protocol } from './model';
import { useCountry } from './geo';

import { settingsSteps } from './steps';
import PublicAddressFields from './PublicAddressFields.vue';
import { usePublicAddress, ddnsPayload } from './publicAddress';
import PreflightReport, {type CheckReport} from '../settings/PreflightReport.vue';

const route = useRoute(), session = inject(adminContext)!;
const sshTrust = ref<InstanceType<typeof SSHTrustDialog>>();
let checkingSSHTrust = false;
async function ensureSSHTrust(target: { host: string; port: number }) {
  if (checkingSSHTrust || !sshTrust.value) return false;
  checkingSSHTrust = true;
  try { return await sshTrust.value.ensure(target) }
  finally { checkingSSHTrust = false }
}
const router = useRouter();
const { t, locale } = useI18n();
const installationID = typeof route.query.installation === 'string' ? route.query.installation : '';
const inputAttempt = ref('');
const bootstrapEditable = ref(!installationID);
const registeredInstallation = ref(false);
const protocol: Protocol = route.params.protocol === 'shoes' ? 'shoes' : route.params.protocol === 'masque' ? 'masque' : route.params.protocol === 'amnezia' ? 'amnezia' : 'hysteria';
const shoes = protocol === 'shoes';
const masque = protocol === 'masque';
const awg = protocol === 'amnezia';
const title = computed(() => shoes ? `${uiText("Install")} Shoes (Hysteria2)` : masque ? `${uiText("Install")} MASQUE` : uiText(awg ? "Install AmneziaWG" : "Install Hysteria2"));
const identity = reactive<Identity>({ node_name: '', region: '', ssh_host: '', ssh_port: 22, bootstrap_user: 'root', bootstrap_password: '' });
const draft = ref(defaults(protocol, JSON.parse(document.getElementById('hysteria-defaults')!.textContent!)));
draft.value.outgoing_ipv6 ??= 'auto';
const geo = useCountry(toRef(identity, 'ssh_host'), locale);
const step = ref(0), active = ref('main'), visited = reactive(new Set<number>()), form = ref<FormInstance>(), pending = ref(false), busy = ref(false), attempted = ref(false), error = ref<string | (() => string)>(''), allowUpgrade = ref<boolean>(), confirm = ref(false), leaving = ref(false);

const enableUFW=ref(false);
const savedUFW=ref(false), ufwEditable=ref(false);
const editReview=ref<CheckReport>();
let reviewedEdit="";
const observedUFW=ref<string>();
const errorMessage = computed(() => typeof error.value === 'function' ? error.value() : uiText(error.value));
async function inspectLinux(name:string){
  if(Object.keys(serverErrors.value).length||!await ensureSSHTrust({host:identity.ssh_host,port:identity.ssh_port}))throw Error();
  return session.json<Inspection>('/nodes/install-shoes?inspect_linux=1&interface='+encodeURIComponent(name),{method:'POST',body:{...identity,settings:{global:draft.value.settings.global}}});
}
watch(()=>[identity.ssh_host,identity.ssh_port,identity.bootstrap_user],()=>{if(shoes)delete draft.value.linux});
const sections = shoes ? [...shoesSections,...(installationID?[]:[{id:'linux',title:'Linux',fields:[]}])] : masque ? masqueSections : awg ? amneziaSections : hysteriaSections;
const errors = computed(() => ({...(shoes ? shoesErrors(draft.value) : masque ? masqueErrors(draft.value) : awg ? amneziaErrors(draft.value) : hysteriaErrors(draft.value)), ...(Object.keys(address.errors.value).length ? {endpoint_host:Object.values(address.errors.value)[0]!}: {})}));
const sectionErrors = computed(() => sectionValidation(sections, draft.value, errors.value));
function sectionValid(id: string) { return !sectionErrors.value.get(id) }
const serverErrors = computed(() => { const errors = identityErrors(identity); if (installationID) delete errors.bootstrap_password; return errors });
const controller = new AbortController();
const address=usePublicAddress(protocol,identity,draft,session,controller.signal);
const baseline = defaults(protocol, JSON.parse(document.getElementById('hysteria-defaults')!.textContent!));
const reviewProtocol = shoes ? 'shoes' : awg ? 'amneziawg' : masque ? 'masque' : 'hysteria2';
const configuration = computed(() => ({
 version:1, kind:reviewProtocol+'.install', name:identity.node_name,
 requested:reviewValues(reviewProtocol,{...installPayload(protocol, identity, draft.value, allowUpgrade.value), region:geo.region.value, enable_ufw:enableUFW.value, ddns:ddnsPayload(address.value)}),
 defaults:{...reviewValues(reviewProtocol,installPayload(protocol,identity,baseline,undefined)),...installDefaults}
}));
async function loadInstallationInput() {
 if (!installationID) return;
 try {
  const saved = await session.json<{attempt_id: string; bootstrap_editable: boolean; ufw_editable?: boolean; registered?: boolean; config?: Record<string, any>; input: Record<string, any>}>('/nodes/installations/'+encodeURIComponent(installationID), {signal: controller.signal});
  if (controller.signal.aborted) return;
  inputAttempt.value = saved.attempt_id;
  bootstrapEditable.value = saved.bootstrap_editable;
  registeredInstallation.value = saved.registered === true;
  const input = saved.input;
  Object.assign(identity, Object.fromEntries(Object.keys(identity).filter(key => key in input).map(key => [key, input[key]])));
  if (awg) Object.assign(draft.value, input.settings || (saved.config ? amneziaDraft(saved.config) : {}));
  else if (shoes) draft.value=shoesDraft({endpoint_host:input.public_domain,endpoint_port:input.settings.port,obfs_enabled:!!input.obfs_enabled,obfs_password_set:!!input.obfs_enabled,settings:input.settings});
  else { if(input.settings) draft.value.settings = masque ? input.settings : hysteriaDraft({settings:input.settings}).settings; draft.value.endpoint_host = input.public_domain || ''; draft.value.endpoint_port = input.hysteria_port || 443; draft.value.file_set_id = input.file_set_id; }
  if (input.ddns) Object.assign(address.value,input.ddns,{mode:'ddns'}); else Object.assign(address.value,{mode:'manual',manual:input.public_domain || input.settings?.endpoint_host || input.endpoint_host || ''});
  draft.value.outgoing_ipv6 = input.outgoing_ipv6 || 'auto'; draft.value.obfs_password_set = true; draft.value.header_protection_key_set = true;
  allowUpgrade.value = input.allow_package_upgrade === true;
  enableUFW.value=input.enable_ufw===true;
  savedUFW.value=enableUFW.value; ufwEditable.value=saved.ufw_editable===true;
 } catch (cause) { if (!controller.signal.aborted) error.value = publicError(cause, t) }
}
void loadInstallationInput();
async function saveInstallationInput() {
 if (pending.value || leaving.value || !installationID || !inputAttempt.value || controller.signal.aborted) return;
 pending.value = true; error.value = '';
 try {
  const input = {...installPayload(protocol, identity, draft.value, allowUpgrade.value), enable_ufw:enableUFW.value, ddns: ddnsPayload(address.value)};
  const path='/nodes/installations/'+encodeURIComponent(installationID);
  const body={attempt_id:inputAttempt.value,input};
  const fingerprint=JSON.stringify(body);
  const changed=enableUFW.value!==savedUFW.value;
  if (changed && (!editReview.value?.ok || reviewedEdit!==fingerprint || Date.now()>=Date.parse(editReview.value.expires_at || ''))) {
    editReview.value=await session.json<CheckReport>(path+'?check=1',{method:'PUT',body,signal:controller.signal});
    reviewedEdit=fingerprint;
    return;
  }
  await session.json(path,{method:'PUT',body,installationCheck:changed?editReview.value?.check_id:undefined,signal:controller.signal});
  if (controller.signal.aborted) return;
  pending.value = false; leaving.value = true; await router.push('/nodes/operations/'+encodeURIComponent(installationID));
 } catch (cause) { if (!controller.signal.aborted) error.value = publicError(cause, t) } finally { pending.value = false }
}
const settingStages = shoes || masque ? [{ title: "Settings", sections: sections.map(section => section.id) }] : settingsSteps(awg);
const reviewStep = settingStages.length + 1, checkStep = reviewStep + 1, progressStep = checkStep + 1;
const stages = ["Server", ...settingStages.map(stage => stage.title), "Confirmation", "Review", "Installation"];
const checkReport=ref<CheckReport>();
let checkedBody='';
const clock = ref(Date.now());
const checkTimer = setInterval(() => { clock.value = Date.now() }, 1000);
const checkValid = computed(() => Boolean(checkReport.value?.ok && checkReport.value.check_id && clock.value < Date.parse(checkReport.value.expires_at || '')));
watch(()=>[identity.ssh_host, identity.ssh_port, identity.bootstrap_user],()=>{ if (!installationID) enableUFW.value=false; observedUFW.value=undefined },{flush:"sync"});
watch([identity,draft,allowUpgrade,enableUFW],()=>{checkReport.value=undefined;checkedBody='';visited.delete(checkStep)}, {deep:true});
const currentSettings = computed(() => settingStages[step.value - 1]);
const sectionIndex = computed(() => sections.findIndex(section => section.id === active.value));
watch(step, () => { active.value = currentSettings.value?.sections[0] || 'main'; attempted.value = false; void nextTick(()=>document.querySelectorAll<HTMLElement>('.install-navigation .el-step')[step.value]?.scrollIntoView?.({block:'nearest',inline:'center'})) });
const rules = Object.fromEntries(['node_name', 'ssh_host', 'ssh_port', 'bootstrap_user', 'bootstrap_password'].map(key => [key, [{ validator: (_rule: unknown, _value: unknown, done: (error?: Error) => void) => done(serverErrors.value[key] ? new Error(serverErrors.value[key]) : undefined), trigger: ['blur', 'change'] }]]));
watch(uiLanguage, async () => {
  const invalid = form.value?.fields.filter(field => field.validateState === 'error').map(field => field.prop).filter((prop): prop is string => typeof prop === 'string') || [];
  await nextTick();
  if (invalid.length) await form.value?.validateField(invalid).catch(() => false);
});
let leaveTarget = '/nodes';
const portError = computed(() => fieldError({ path: 'endpoint_port', label: "Public UDP port", type: 'number', min: 1, max: 65535, required: true }, draft.value));
async function validate(index: number, all = false) {
  if (index === 0) {
    const valid = await form.value?.validate().catch(() => false); if (!valid) return false;
    identity.ssh_host = parseIP(identity.ssh_host)!.toString(); return true;
  }
  if (index > 0 && index < reviewStep) {
    attempted.value = true;
    const currentSections = sections.filter(section => all || section.id === active.value);
    const invalid = currentSections.find(section => !sectionValid(section.id));
    if (invalid) {
      active.value = invalid.id;
      await nextTick(); await form.value?.validate().catch(() => false);
      await focusError();
      error.value = () => sectionErrors.value.get(invalid.id) || ''; return false;
    }
    return Boolean(await form.value?.validate().catch(() => false));
  }
  return true;
}
async function focusError() {
  await nextTick();
  const element = document.querySelector<HTMLElement>('.protocol-form .is-error');
  element?.scrollIntoView({ block: 'center', behavior: 'smooth' });
  element?.querySelector<HTMLElement>('input, textarea, [tabindex="0"]')?.focus({ preventScroll: true });
}
function selectSection(id: string) { if (!busy.value && !pending.value) { active.value = id; attempted.value = false; error.value = '' } }
async function finishSettings() {
  if (pending.value || busy.value) return;
  error.value = '';
  if (await validate(step.value, true)) { visited.add(step.value); step.value = reviewStep }
}
async function next() {
  if (pending.value || busy.value) return;
  if (step.value === 1 && sectionIndex.value === sections.length - 1) return finishSettings();
  error.value = '';
  if (await validate(step.value)) {
    if (step.value === 1) selectSection(sections[sectionIndex.value + 1]!.id);
    else { visited.add(step.value); step.value++ }
  }
}
function backSettings() {
  if (sectionIndex.value > 0) selectSection(sections[sectionIndex.value - 1]!.id);
  else void go(step.value - 1);
}
const enterNext = useWizardEnter(() => session.can('nodes:write') && step.value < reviewStep && !confirm.value && !pending.value && !busy.value, next);
async function go(index: number) { if (pending.value || busy.value || index === step.value || index > reviewStep) return; if (step.value === 1 && index === reviewStep) return finishSettings(); error.value = ''; if (index < step.value) step.value = index; else if (await validate(step.value)) { visited.add(step.value); step.value = visited.has(index) ? index : Math.min(index, step.value + 1) } }

async function install(check=false) {
  if (pending.value || !session.can('nodes:write')) return;
  if (allowUpgrade.value === undefined) { error.value = 'Choose whether to allow system package upgrades'; return }
  if (Object.keys(serverErrors.value).length) { step.value = 0; await nextTick(); await form.value?.validate().catch(() => false); return }
  const invalidField = sections.flatMap(section => section.fields).find(field => (!field.when || field.when(draft.value)) && fieldError(field, draft.value));
  const invalidPath = invalidField?.path || Object.keys(errors.value)[0];
  if (invalidPath) { step.value = 1 + settingStages.findIndex(stage => stage.sections.includes(sectionForPath(sections, invalidPath))); await nextTick(); await validate(step.value, true); return }
  pending.value = true; error.value = '';
  try {
    if (!await ensureSSHTrust({ host: identity.ssh_host, port: identity.ssh_port })) return;
    await geo.lookup(); identity.region = geo.region.value;
    const body = {...installPayload(protocol, identity, draft.value, allowUpgrade.value, enableUFW.value),ddns:ddnsPayload(address.value)};
    const path=shoes ? '/nodes/install-shoes' : masque ? '/nodes/install-masque' : awg ? '/nodes/install-amneziawg' : '/nodes/install-hysteria2';
    if(check){
      visited.add(reviewStep);visited.delete(checkStep);step.value=checkStep;checkReport.value=undefined;checkedBody='';
      const result=await session.json<CheckReport>(`${path}?check=1`,{method:'POST',body,signal:controller.signal});
      if(!controller.signal.aborted){checkReport.value=result;observedUFW.value=result.checks.find(c=>c.id==='ufw-policy')?.values?.mode;if(result.ok){checkedBody=JSON.stringify(body);visited.add(checkStep)}}
      return;
    }
    if(!checkValid.value||Date.now()>=Date.parse(checkReport.value?.expires_at || '')||checkedBody!==JSON.stringify(body)){checkReport.value=undefined;checkedBody='';step.value=reviewStep;error.value="Run checks again for the changed settings";return}
    const result = await session.json<{ operation_id: string }>(path, { method: 'POST', body, installationCheck: checkReport.value!.check_id!, signal: controller.signal });
    if (controller.signal.aborted) return;
    if (!result.operation_id) throw Error('Missing installation ID');
    identity.bootstrap_password = ''; draft.value.header_protection_key = ''; if (shoes) draft.value.settings.salamander=''; else if (!masque && draft.value.settings) { draft.value.settings.obfs.password = ''; draft.value.settings.outbounds.forEach((v: { password?: string }) => v.password = '') }
    visited.add(reviewStep); step.value = progressStep;
    pending.value = false; leaving.value = true;
    await router.replace(`/nodes/operations/${encodeURIComponent(result.operation_id)}`);
  } catch (reason) { if (!controller.signal.aborted) error.value = reason instanceof APIError&&Object.hasOwn(serverDiagnostics.ddns,reason.detail)?uiText(reason.detail):publicError(reason, t) }
  finally { pending.value = false }
}
onBeforeRouteLeave(to => { if (pending.value) { error.value = "Wait for the installation request to complete."; return false } if (!leaving.value && (identity.bootstrap_password || identity.node_name)) { leaveTarget = to.fullPath; confirm.value = true; return false } return true });
onBeforeUnmount(() => { clearInterval(checkTimer); controller.abort(); identity.bootstrap_password = ''; draft.value = {}; });
async function leave() { leaving.value = true; await router.push(leaveTarget) }
</script>

<template>
  <SSHTrustDialog ref="sshTrust" />
  <ElAlert v-if="installationID" title="Настройки установки. Сохранение не запускает операцию; завершённые этапы не будут повторены." type="info" :closable="false" />
  <PageHeader class="install-page-heading" :title="title" back="/nodes" :disabled="pending">
    <template #actions>
      <PreferenceControls :preferences="session.preferences.value" :save="session.savePreferences" />
    </template>
  </PageHeader>
  <ElAlert v-if="!session.can('nodes:write')" :title="uiText('You do not have permission to install servers')" type="error" :closable="false" />
  <template v-else>
    <ElSteps :active="step" finish-status="success" class="install-navigation" ><ElStep v-for="(name, index) in stages" :key="name" :status="index===checkStep&&checkReport?(checkReport.ok?'success':'error'):index === step ? 'process' : visited.has(index) ? 'success' : 'wait'"><template #title><ElButton link :aria-current="index === step ? 'step' : undefined" :disabled="pending || busy || index === progressStep" @click="go(index)">{{ uiText(name) }}</ElButton></template></ElStep></ElSteps>
    <ElAlert v-if="errorMessage" :title="errorMessage" type="error" :closable="false" show-icon class="form-error" />
    <ElForm autocomplete="off" v-if="step === 0" ref="form" :model="identity" :rules="rules" label-position="left" label-width="180px" class="protocol-form" :disabled="pending" novalidate @submit.prevent="next" @keydown="enterNext">
      <div class="settings-grid"><ElFormItem :label="uiText('Server name')" prop="node_name" required><ElInput :disabled="registeredInstallation" v-model="identity.node_name" autocomplete="off" /></ElFormItem><ElFormItem :label="uiText('Region')"><ElSelect :disabled="registeredInstallation" v-model="geo.choice.value" filterable><ElOption value="auto" :label="geo.autoLabel.value" /><ElOption value="" :label="uiText('Not specified')" /><ElOption v-for="country in geo.countries.value" :key="country.value" :value="country.value" :label="country.label" /></ElSelect></ElFormItem></div>
<section class="install-section"><h2>{{ uiText("SSH access to the server") }}</h2><div class="settings-grid"><ElFormItem label="IP" prop="ssh_host" required><ElInput v-model="identity.ssh_host" autocomplete="off" :spellcheck="false" /></ElFormItem><ElFormItem :label="uiText('Port')" prop="ssh_port" required><ElInputNumber v-model="identity.ssh_port" :min="1" :max="65535" :precision="0" controls-position="right" /></ElFormItem><ElFormItem v-if="bootstrapEditable" :label="uiText('Username')" prop="bootstrap_user" required><ElInput v-model="identity.bootstrap_user" autocomplete="off" /></ElFormItem><ElFormItem v-if="bootstrapEditable" :label="uiText('Password')" prop="bootstrap_password" required><ElInput v-model="identity.bootstrap_password" type="password" show-password v-bind="passwordInputAttributes()" /></ElFormItem></div><ElAlert v-if="!installationID" :title="uiText('SSH credentials (Username and Password) are used only to start installation and are not saved.')" type="warning" :closable="false" show-icon class="form-notice" /></section>
      <ElAlert v-if="awg" :title="uiText('AmneziaWG 3.1: Ubuntu 24.04 or 26.04, amd64 (x86-64), kernel 6.7 or newer. Interface: awg0. The subnet must not overlap with existing networks.')" type="info" :closable="false" class="form-notice" />
      <div class="install-actions"><ElButton :disabled="pending" @click="router.push('/nodes')">{{ uiText("Cancel") }}</ElButton><div class="modal-actions"><ElButton native-type="submit" type="primary" :icon="ArrowRight">{{ uiText("Next") }}</ElButton></div></div>
    </ElForm>
    <ElForm autocomplete="off" v-else-if="currentSettings" ref="form" :model="draft" :disabled="pending" label-position="left" label-width="180px" class="protocol-form" novalidate @submit.prevent="next" @keydown="enterNext">
      <SectionSteps :sections="sections.map(section => ({ ...section, title: uiText(section.title) }))" :active="active" :errors="sectionErrors" :disabled="busy || pending" @select="selectSection" />
      <LinuxSettings v-if="shoes && active==='linux'" :inspect-host="inspectLinux" :saved="draft.linux" @plan="draft.linux=$event" @busy="busy=$event"/>
      <component v-else :is="shoes ? ShoesSettings : masque ? MasqueSettings : SettingsEditor" :active="active" :awg="awg" :model="draft" :errors="errors" :attempted="attempted" install @busy="busy = $event">
        <template #main-endpoint>
          <PublicAddressFields :identity="identity" :ensure-ssh-trust="ensureSSHTrust" :model="address.value" :choices="address.choices.value" :endpoint="address.endpoint.value" :errors="attempted?address.errors.value:{}" :endpoint-error="attempted?errors.endpoint_host:undefined" :loading="address.loading.value" :load-error="address.loadError.value" @reload="address.load" />
          <ElFormItem :label="uiText('Allow outbound IPv6')" required>
            <template #label><span class="field-label-text">{{ uiText("Allow outbound IPv6") }}</span><FieldHelp :label="uiText('Allow outbound IPv6')" :text="uiText('Allows access to IPv6 destinations through the VPN alongside IPv4. Automatic checks the server IPv6 address, route and HTTPS connectivity. Yes allows IPv6 without a connectivity check. The VPN connection address is configured separately.')" /></template>
            <ElSelect v-model="draft.outgoing_ipv6"><ElOption value="off" :label="uiText('No')"/><ElOption value="on" :label="uiText('Yes')"/><ElOption value="auto" :label="uiText('Automatic')"/></ElSelect>
          </ElFormItem>
          <ElFormItem v-if="!masque" :label="uiText('Public UDP port')" required :error="attempted ? portError : undefined"><template #label><span class="field-label-text">{{ uiText("Public UDP port") }}</span><FieldHelp :label="uiText('Public UDP port')" :text="uiText(hysteriaHelp.endpoint_port!)" /></template><ElInputNumber v-model="draft.endpoint_port" :min="1" :max="65535" :precision="0" controls-position="right" /></ElFormItem>
        </template>
      </component>
      <ElAlert v-if="awg && active === 'main'" :title="uiText('Allow incoming UDP traffic on the selected port in your provider’s firewall. VPN availability is checked after installation.')" type="warning" :closable="false" show-icon class="form-notice" />
      <div class="install-actions"><ElButton :disabled="busy" @click="router.push('/nodes')">{{ uiText("Cancel") }}</ElButton><div class="modal-actions"><ElButton :disabled="busy" :icon="ArrowLeft" @click="backSettings">{{ uiText("Back") }}</ElButton><ElButton v-if="sectionIndex < sections.length - 1" native-type="submit" :disabled="busy" :icon="ArrowRight">{{ uiText("Next") }}</ElButton><ElButton type="primary" :disabled="busy" @click="finishSettings">{{ uiText("Finish configuration") }}</ElButton></div></div>
    </ElForm>
    <section v-else-if="step === reviewStep"><h2>{{ uiText("Review before installation") }}</h2><ConfigurationView :view="configuration" />
      <ElForm label-position="top"><ElFormItem :label="uiText('Allow system package upgrades')" required :error="allowUpgrade === undefined && error ? uiText('Choose whether to allow system package upgrades') : undefined">
        <ElRadioGroup v-model="allowUpgrade" :disabled="pending"><ElRadio :value="true">{{uiText('Allow')}}</ElRadio><ElRadio :value="false">{{uiText('Do not allow')}}</ElRadio></ElRadioGroup>
        <p>{{uiText('Without system updates, compatibility and stability may be reduced. Updating packages can disrupt services or SSH access. If allowed, the panel may reboot the server automatically and resume installation. Allow only if these risks are acceptable.')}}</p>
      </ElFormItem></ElForm>
      <label v-if="installationID || observedUFW !== 'active'">
        <input type="checkbox" v-model="enableUFW" :disabled="(!!installationID && !ufwEditable) || pending" @change="editReview=undefined" /> {{uiText('Enable UFW if it is disabled')}}
        <small>{{uiText('UFW activation applies to this entire VPS.')}}</small>
      </label>
      <PreflightReport v-if="installationID && editReview" :report="editReview" />
      <ElAlert v-if="pending" :title="uiText('Connecting to the server. Do not start the installation again.')" type="info" :closable="false" show-icon class="form-notice" />
      <div class="install-actions"><ElButton :disabled="pending" @click="router.push('/nodes')">{{ uiText("Cancel") }}</ElButton><div class="modal-actions"><ElButton :disabled="pending" :icon="ArrowLeft" @click="go(step - 1)">{{ uiText("Back") }}</ElButton><ElButton v-if="installationID" type="primary" :loading="pending" @click="saveInstallationInput">{{ enableUFW!==savedUFW && !editReview?.ok ? uiText('Run checks') : 'Сохранить' }}</ElButton><ElButton v-else type="primary" :loading="pending" @click="install(true)">{{ uiText("Run checks") }}</ElButton></div></div>
    </section>
    <section v-else-if="step===checkStep" aria-live="polite">
      <ConfigurationView v-if="checkReport?.ok" :view="checkReport.configuration ?? configuration" />
      <p v-if="pending">{{uiText("Running checks and refreshing the package index. No packages are installed.")}}</p>
      <PreflightReport v-if="checkReport" :report="checkReport" />

      <p v-if="checkReport?.ok && !checkValid">{{uiText("Run installation checks again (valid for 180 seconds)")}}</p>
      <div class="modal-actions">
        <ElButton :disabled="pending" :icon="ArrowLeft" @click="go(reviewStep)">{{uiText("Back")}}</ElButton>
        <ElButton :disabled="pending" @click="install(true)">{{uiText("Run checks again")}}</ElButton>
        <ElButton type="primary" :loading="pending" :disabled="pending||!checkValid" @click="install()">{{uiText("Install")}}</ElButton>
      </div>
    </section>

  </template>
  <ConfirmDialog v-if="confirm" :title="uiText('Close installation?')" :message="uiText('The entered data will be cleared. Installation has not started yet.')" :confirm="uiText('Close')" :action="leave" @close="confirm = false" />
</template>
<style scoped>
@media (max-width: 760px) {
  .install-page-heading :deep(.el-page-header__header) { flex-wrap: wrap; gap: 16px; }
  .install-page-heading :deep(.el-page-header__left) { flex-basis: 100%; }
  .install-page-heading :deep(.el-page-header__extra) { margin-left: auto; }
}
</style>
