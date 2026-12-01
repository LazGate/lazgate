<script setup lang="ts">
import { message } from '@shared/uiText';

import { uiText } from '@shared/uiText';
import { passwordInputAttributes } from '@shared/passwordInput';
import { regionOptions } from '@shared/region';
import { computed, inject, onUnmounted, ref, watch } from 'vue';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElCheckbox, ElFormItem, ElInput, ElInputNumber, ElOption, ElSelect, ElTooltip } from 'element-plus';
import { Delete, Plus, RefreshRight, TopRight } from '@element-plus/icons-vue';
import { adminContext } from '../context';
import { publicError } from '@shared/error';
import { network, randomSecret, type SettingsModel } from './model';
import { amneziaObfuscationGroups, amneziaSections } from './amnezia';
import { hysteriaSections, hysteriaSpeedFields, outboundFields } from './hysteria';
import SettingField from './SettingField.vue';
import MasqueradeFiles from './MasqueradeFiles.vue';
import FieldHelp from '@shared/FieldHelp.vue';
import { hysteriaHelp } from './hysteriaHelp';
import { sectionDocumentation } from './documentation';
const props = defineProps<{ awg: boolean; model: SettingsModel; errors: Record<string, string>; active: string; disabled?: boolean; attempted?: boolean; install?: boolean; customEndpoint?: boolean }>();
const emit = defineEmits<{ busy: [value: boolean] }>();
const documentation = computed(() => sectionDocumentation(props.awg, props.active));
const draft = computed(() => props.model);
const brutalEnabled = computed({ get: () => !props.model.settings?.ignoreClientBandwidth, set: enabled => { props.model.settings.ignoreClientBandwidth = !enabled } });
const sections = computed(() => (props.awg ? amneziaSections.map(section=>({...section,fields:section.fields.filter(field=>!((props.install||props.customEndpoint)&&section.id==='main'&&field.path.startsWith('endpoint_')))})) : hysteriaSections.map(section => ({ ...section, fields: section.fields
  .filter(field => !((props.install||props.customEndpoint) && section.id === 'main' && field.path.startsWith('endpoint_')))
  .map(field => field.path === 'settings.obfs.password' ? { ...field, label: "Obfuscation password", required: props.install }
    : field.path === 'settings.masquerade.type' ? { ...field, wide: props.model.settings.masquerade.type !== 'string' } : field) }))).filter(section => section.id === props.active));
const session = inject(adminContext)!; const { t, locale } = useI18n();
const uploading = ref(false);
const error = ref('');
const generator = ref(false), generating = ref(false), generatorError = ref('');
const count = ref(1), profile = ref('auto'), service = ref('auto'), serverName = ref('');
let generationRequest = new AbortController();
function resetGenerator() { generationRequest.abort(); generationRequest = new AbortController(); generator.value = false; generating.value = false; count.value = 1; profile.value = 'auto'; service.value = 'auto'; serverName.value = ''; generatorError.value = '' }
async function generate() {
  if (generating.value || !draft.value) return;
  generating.value = true; generatorError.value = '';
  try {
    const body: SettingsModel = { count: count.value, profile: profile.value };
    if (['dns', 'quic'].includes(profile.value)) { body.service = service.value; if (service.value === 'custom') body.server_name = serverName.value.trim() }
    const response = await session.json<{ signatures: string[] }>('/nodes/amneziawg-signatures', { method: 'POST', body, signal: generationRequest.signal });
    if (response.signatures?.length !== count.value || response.signatures.some(s => typeof s !== 'string' || !s)) throw Error('Invalid signatures');
    for (let n = 1; n <= 5; n++) draft.value[`i${n}`] = response.signatures[n - 1] || '';
    resetGenerator();
  } catch (reason) { if (!generationRequest.signal.aborted) generatorError.value = publicError(reason, t) }
  finally { generating.value = false }
}
function regenerateKey() { if (draft.value) { draft.value.header_protection_key = randomSecret(); draft.value.confirm_key_change = false } }
const stringMode = ref('manual');
watch(() => props.model, value => { const m = value.settings?.masquerade; if (!m) return; let headers; try { headers = JSON.parse(m.headers) } catch { headers = {} } const keys = Object.keys(headers); const type = keys.length === 1 && keys[0].toLowerCase() === 'content-type' ? String(headers[keys[0]]).toLowerCase() : ''; stringMode.value = m.statusCode === 200 && type === 'text/plain; charset=utf-8' ? 'text' : m.statusCode === 200 && type === 'text/html; charset=utf-8' ? 'html' : 'manual' }, { immediate: true });
let sonnets: string[] | undefined;
async function sonnet() {
  try {
    sonnets ??= (await import('./sonnets.json')).default;
    const choices = sonnets.filter(s => s !== draft.value!.settings.masquerade.content);
    draft.value!.settings.masquerade.content = choices[crypto.getRandomValues(new Uint32Array(1))[0]! % choices.length];
  } catch { error.value = "Could not load sonnets" }
}
function stringPreset() {
  if (!draft.value || stringMode.value === 'manual') return;
  draft.value.settings.masquerade.statusCode = 200;
  draft.value.settings.masquerade.headers = JSON.stringify({ 'Content-Type': stringMode.value === 'html' ? 'text/html; charset=utf-8' : 'text/plain; charset=utf-8' }, null, 2);
  if (stringMode.value === 'auto') void sonnet();
}
watch(() => props.model.settings?.masquerade.type, type => {
  if (type === 'string' && !props.model.settings.masquerade.content) {
    stringMode.value = 'auto';
    stringPreset();
  }
}, { immediate: true });
const blockedCountries = computed({ get: () => props.awg ? draft.value.blocked_countries : draft.value.settings.blocked_countries, set: value => { if (props.awg) draft.value.blocked_countries = value; else draft.value.settings.blocked_countries = value } });
const countries = computed(() => {
  const codes = JSON.parse(document.getElementById('country-codes')?.textContent || '[]') as string[];
  return regionOptions(codes, locale.value);
});
function addOutbound() { draft.value!.settings.outbounds.push({ name: `exit-${draft.value!.settings.outbounds.length}`, type: 'direct', mode: 'auto', bindIPv4: '', bindIPv6: '', bindDevice: '', fastOpen: false, addr: '', username: '', password: '', url: '', insecure: false }) }

watch([generating, uploading], () => emit('busy', generating.value || uploading.value));
onUnmounted(() => { generationRequest.abort(); emit('busy', false) });
</script>
<template>
    <ElAlert v-if="error" :title="uiText(error)" type="error" :closable="false" show-icon class="form-error" />
    <div class="install-settings">
      <section v-for="section in sections" :key="section.id" :aria-label="uiText(section.title)">
        <nav v-if="section.id === active && documentation.length" class="settings-documentation" :aria-label="uiText('Section documentation')">
          <a v-for="link in documentation" :key="link.href" :href="link.href" target="_blank" rel="noopener noreferrer">
            {{ uiText(link.label) }} <TopRight aria-hidden="true" />
          </a>
        </nav>
        <div class="settings-grid" :class="{ 'amnezia-obfuscation-grid': awg && section.id === 'protocol' }">
          <slot v-if="section.id === 'main'" name="main-endpoint" />
          <template v-for="field in !awg && section.id === 'speed' ? [...hysteriaSpeedFields.test, ...hysteriaSpeedFields.algorithm] : section.fields" :key="field.path">
            <h3 v-if="awg && section.id === 'protocol' && amneziaObfuscationGroups[field.path]" class="settings-field-wide">{{ uiText(amneziaObfuscationGroups[field.path]!) }}</h3>
            <h2 v-if="!awg && section.id === 'speed' && field.path === 'settings.congestion.type'" class="settings-field-wide">{{ uiText("Speed limit") }}</h2>
            <h2 v-if="!awg && section.id === 'udp' && field.path === 'settings.disableUDP'" class="settings-field-wide">UDP</h2>
            <h2 v-if="!awg && section.id === 'udp' && field.path === 'settings.sniff.enable'" class="settings-field-wide">{{ uiText("Domains") }}</h2>
            <SettingField :field="field" :model="draft" :errors="errors" :class="{ 'settings-row-start': awg && field.path === 'protect_internal' }">
              <template v-if="field.path === 'settings.obfs.password'" #control>
                <div class="password-field-controls"><ElInput v-model="draft.settings.obfs.password" type="password" show-password v-bind="passwordInputAttributes()" :placeholder="!install && draft.obfs_password_set ? '••••••••' : undefined" :aria-label="uiText(field.label)" /><ElTooltip :content="uiText('Generate a new password')" placement="top"><ElButton :icon="RefreshRight" circle :aria-label="uiText('Generate a new password')" @click="draft.settings.obfs.password = randomSecret(24)" /></ElTooltip></div>
              </template>
            </SettingField>
            <div v-if="awg && section.id === 'protocol' && field.path === 'i5'" class="settings-field-wide"><ElButton v-if="!generator" @click="generator = true">{{ uiText("Generate I1–I5") }}</ElButton><template v-else><div class="settings-grid"><ElFormItem :label="uiText('Number to fill')"><ElInputNumber v-model="count" :min="1" :max="5" :precision="0" :disabled="generating" /></ElFormItem><ElFormItem :label="uiText('Profile')"><ElSelect v-model="profile" :disabled="generating"><ElOption v-for="p in ['auto', 'dns', 'stun', 'quic']" :key="p" :value="p" :label="p === 'auto' ? uiText('Random') : p.toUpperCase()" /></ElSelect></ElFormItem><ElFormItem v-if="['dns', 'quic'].includes(profile)" :label="uiText('Service')"><ElSelect v-model="service" :disabled="generating"><ElOption v-for="s in ['auto', 'google', 'apple', 'microsoft', 'custom']" :key="s" :value="s" :label="s === 'auto' ? uiText('Random') : s === 'custom' ? uiText('Custom domain') : s" /></ElSelect></ElFormItem><ElFormItem v-if="['dns', 'quic'].includes(profile) && service === 'custom'" :label="uiText('Domain')"><ElInput v-model="serverName" :disabled="generating" /></ElFormItem></div><ElAlert v-if="generatorError" :title="generatorError" type="error" :closable="false" class="form-error" /><div class="action-bar"><ElButton :disabled="generating" @click="resetGenerator">{{ t("Cancel") }}</ElButton><ElButton :loading="generating" @click="generate">{{ uiText("Generate") }}</ElButton></div></template></div>
            <ElFormItem v-if="field.path === 'settings.masquerade.type' && draft.settings.masquerade.type === 'string'" :label="uiText('Content')">
              <template #label><span class="field-label-text">{{ uiText("Content") }}</span><FieldHelp :label="uiText('Content')" :text="uiText(hysteriaHelp['masquerade.preset']!)" /></template>
              <div class="string-preset-controls"><ElSelect v-model="stringMode" @change="stringPreset"><ElOption v-for="m in [{ value: 'text', label: uiText('Plain text') }, { value: 'html', label: 'HTML' }, { value: 'manual', label: uiText('Manual') }, { value: 'auto', label: uiText('Automatic') }]" :key="m.value" :value="m.value" :label="uiText(m.label)" /></ElSelect>
              <ElButton v-if="stringMode === 'auto'" :icon="RefreshRight" @click="sonnet">{{ uiText("Another sonnet") }}</ElButton></div>
            </ElFormItem>
          </template>
          <ElFormItem v-if="section.id === 'main'" :label="uiText('Block access to IP addresses in selected countries')"><template #label><span class="field-label-text">{{ uiText("Block access to IP addresses in selected countries") }}</span><FieldHelp :label="uiText('Block access to IP addresses in selected countries')" :text="uiText('Blocks access to IP addresses in the selected countries, not users connecting from those countries. The destination IP address country is determined using GeoIP.')" /></template><ElSelect v-model="blockedCountries" multiple filterable clearable><ElOption v-for="country in countries" :key="country.value" :value="country.value" :label="country.label" /></ElSelect></ElFormItem>
        </div>
        <section v-if="!awg && section.id === 'speed'" class="settings-special-panel speed-client-section">
          <div class="section-heading"><h2>{{ uiText("Client-defined speed (Brutal)") }}</h2><span><ElCheckbox v-model="brutalEnabled" :disabled="disabled">{{ uiText("Allow") }}</ElCheckbox><FieldHelp :label="uiText('Allow client-defined speed (Brutal)')" :text="uiText(hysteriaHelp.ignoreClientBandwidth!)" /></span></div>
          <div v-if="brutalEnabled" class="settings-grid"><SettingField v-for="field in hysteriaSpeedFields.brutal" :key="field.path" :field="field" :model="draft" :errors="errors" /></div>
        </section>
        <ElAlert v-if="install && !awg && section.id === 'main'" :title="uiText('Allow inbound TCP 80 for certificate issuance and inbound UDP {port} for clients in your provider firewall.', { port: draft.endpoint_port })" type="warning" :closable="false" show-icon class="form-notice" />
        <template v-if="awg && section.id === 'protocol' && !install">
          <div class="settings-special-panel"><div class="action-bar"><strong>{{ uiText("Header protection key") }}</strong><FieldHelp :label="uiText('Header protection key')" :text="uiText('A shared server and client key that disguises AmneziaWG packet headers. After changing the key, devices with the old configuration cannot connect until they update it.')" /><span :class="draft.header_protection_key ? 'warning-text' : 'helper'">{{ draft.header_protection_key ? uiText("New key, not saved") : draft.header_protection_key_set ? uiText(message("Set", "value-masculine")) : uiText(message("Not set", "value-masculine")) }}</span><ElButton :icon="RefreshRight" @click="regenerateKey">{{ uiText("Regenerate") }}</ElButton></div><template v-if="draft.header_protection_key"><ElAlert :title="uiText('After changing the key, update device configurations.')" type="warning" :closable="false" show-icon /><ElCheckbox v-model="draft.confirm_key_change">{{ uiText("I confirm the key change") }}</ElCheckbox></template></div>
        </template>
        <p v-if="awg && section.id === 'network'" class="helper">{{ uiText("VPN subnet:") }} {{ network(draft.server_ipv4, draft.prefix) }}</p>
        <template v-if="!awg && section.id === 'masquerade'">
          <MasqueradeFiles v-if="draft.settings.masquerade.type === 'file'" :model="draft" :disabled="!!disabled" :install="install" :validation="attempted ? errors['settings.masquerade.dir'] : undefined" @busy="uploading = $event" />
        </template>
        <template v-if="!awg && section.id === 'routing'">
          <section v-for="(_outbound, index) in draft.settings.outbounds" :key="index" class="outbound-section"><div class="section-heading"><h2>{{ uiText("Outbound") }} {{ Number(index) + 1 }}</h2><ElButton :icon="Delete" :aria-label="uiText('Delete outbound {index}', { index: Number(index) + 1 })" @click="draft.settings.outbounds.splice(Number(index), 1)" /></div><div class="settings-grid"><SettingField v-for="field in outboundFields(Number(index))" :key="field.path" :field="field" :model="draft" :errors="errors" /></div></section><ElButton :icon="Plus" @click="addOutbound">{{ uiText("Add outbound") }}</ElButton>
        </template>
      </section>
    </div>
</template>
<style scoped>
.settings-documentation { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 8px 16px; margin: 0 0 16px; font-size: 13px; }
.settings-documentation a { display: inline-flex; align-items: center; gap: 4px; color: var(--el-text-color-secondary); }
.settings-documentation a:hover, .settings-documentation a:focus-visible { color: var(--el-color-primary); }
.settings-documentation svg { width: 14px; height: 14px; flex-shrink: 0; }
</style>
