<script setup lang="ts">
import { componentLanguage } from '@shared/languages';
import { uiText } from '@shared/uiText';
import { computed, inject, onMounted, onUnmounted, ref, watch } from 'vue';
import { ElAlert, ElBadge, ElButton, ElCollapse, ElCollapseItem, ElConfigProvider, ElDialog, ElDropdown, ElDropdownItem, ElDropdownMenu, ElEmpty, ElPopover, ElRadioButton, ElRadioGroup, ElSkeleton, ElTimeline, ElTimelineItem } from 'element-plus';
import PreferenceControls from '@shared/PreferenceControls.vue';
import { browserPreferences, saveBrowserPreferences, type UserPreferences } from '@shared/preferences';
import { Bell, CopyDocument, Delete, Plus, User } from '@element-plus/icons-vue';
import { useI18n } from '@shared/i18n';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import { formatDateTime } from '@shared/datetime';
import { profileDescription, useClientError } from './localization';
import { serviceName } from '@shared/serviceName';
import { eventText } from '@shared/eventText';
import { clientContext } from './context';
import { profiles } from './model';
import AccessForm from './AccessForm.vue';
import ClientDialog from './ClientDialog.vue';
import ConfigDetails from './ConfigDetails.vue';
import type { ClientDialogMode } from './ClientDialog.vue';

const session = inject(clientContext)!; const { t, locale } = useI18n();
const { error, errorText } = useClientError(t);
async function saveLocalPreferences(preferences: UserPreferences) { saveBrowserPreferences(preferences) }
const brand = serviceName;
const modal = ref<ClientDialogMode>(), recovery = ref(''), recoveryError = ref(false), connectionID = ref(''), expanded = ref(''), activity = ref(false), unread = ref(0);
const confirmation = ref<{ title: string; message?: string; confirm: string; action: () => Promise<void> }>();
const connections = computed(() => session.summary.value?.connections || []);
const selected = computed(() => connections.value.find(item => item.connection.id === connectionID.value));
const isHysteria = computed(() => selected.value?.connection.protocol === 'hysteria2');
const isMasque = computed(() => selected.value?.connection.protocol === 'masque');
const configs = computed(() => (session.summary.value?.configs || []).filter(config => config.connection_id === connectionID.value && ['amnezia_conf', 'amnezia_vpn', 'masque_json', 'apple_relay'].includes(config.kind)));
const profileRows = computed(() => profiles(session.summary.value));
const limit = computed(() => session.summary.value?.policy?.connection_limit || 0);
const canCreate = computed(() => session.strong.value && (limit.value === -1 || limit.value > connections.value.length));
const policy = computed(() => limit.value === -1 ? uiText("You can create unlimited connections. Current count: {count}.", { count: connections.value.length }) : limit.value > 0 ? uiText("You can create {remaining} more. Used: {count} of {limit}.", { remaining: Math.max(0, limit.value - connections.value.length), count: connections.value.length, limit: limit.value }) : uiText("Self-service connection creation is not allowed."));
const appName = computed(() => isHysteria.value ? 'Happ' : isMasque.value ? 'Apple Network Relay' : 'Amnezia');
const appLinks = computed(() => isHysteria.value ? [{ name: "Website", url: 'https://happ.su/' }, { name: 'App Store', url: 'https://apps.apple.com/us/app/happ-proxy-utility/id6504287215' }, { name: 'Google Play', url: 'https://play.google.com/store/apps/details?id=com.happproxy' }, { name: 'Windows', url: 'https://github.com/Happ-proxy/happ-desktop/releases' }] : [{ name: "Website", url: 'https://amnezia.org/' }, { name: "Download", url: 'https://amnezia.org/downloads' }, { name: 'App Store', url: 'https://apps.apple.com/us/app/amneziavpn/id1600529900' }, { name: 'Google Play', url: 'https://play.google.com/store/apps/details?id=org.amnezia.vpn' }]);
async function start() { error.value = ''; try { await session.start() } catch (reason) { error.value = reason } }
function logout() { confirmation.value = { title: "Sign out?", confirm: "Sign out", action: session.logout } }
function rotate() { confirmation.value = { title: "Reset recovery code?", message: "A new recovery code will be created.\nThe old recovery code will no longer work.\nYou will be signed out on all devices.\nVPN connections will not change.", confirm: "Reset", action: async () => { recovery.value = await session.rotateRecovery() } } }
async function copyRecovery() { try { await navigator.clipboard.writeText(recovery.value) } catch { recoveryError.value = true } }
watch(() => connections.value.map(item => item.connection.id).join(','), () => { if (!connections.value.some(item => item.connection.id === connectionID.value)) connectionID.value = connections.value[0]?.connection.id || '' }, { immediate: true });
watch(connectionID, () => { expanded.value = '' });
watch(session.events, () => { if (!activity.value) unread.value++ });
watch([() => session.summary.value?.user.display_name, locale], ([value]) => { document.title = value ? `${uiText("User")} ${value}` : uiText("User") }, { immediate: true });
onMounted(start); onUnmounted(() => { recovery.value = ''; session.stop() });
</script>
<template>
  <ElConfigProvider :locale="componentLanguage(locale)">
    <div class="client-layout">
      <header class="client-app-header">
        <span class="brand">{{ brand }}</span>
        <div class="inline-actions">
          <PreferenceControls v-if="!session.strong.value" :preferences="browserPreferences" :save="saveLocalPreferences" />
          <ElPopover v-if="session.summary.value" v-model:visible="activity" trigger="click" placement="bottom-end" :width="420" :popper-style="{ maxWidth: 'calc(100vw - 24px)' }" @show="unread = 0"><template #reference><ElBadge :value="unread" :hidden="!unread" :max="99"><ElButton text :icon="Bell" :title="uiText('Events')" :aria-label="uiText('Events')" /></ElBadge></template><div class="activity-feed"><ElEmpty v-if="!session.events.value.length" :description="uiText('No events during this session')" :image-size="48" /><ElTimeline v-else><ElTimelineItem v-for="event in [...session.events.value].reverse()" :key="event.id" :timestamp="formatDateTime(event.created_at_ms, locale)"><p>{{ eventText(event) }}</p></ElTimelineItem></ElTimeline></div></ElPopover>
          <ElDropdown v-if="session.strong.value" trigger="click" @command="command => command === 'logout' ? logout() : command === 'recovery' ? rotate() : undefined"><ElButton text :icon="User" :title="uiText('User actions')" :aria-label="uiText('User actions')" /><template #dropdown><ElDropdownMenu><PreferenceControls menu :preferences="session.preferences.value" :save="session.savePreferences" /><ElDropdownItem command="recovery">{{ uiText("Reset recovery code") }}</ElDropdownItem><ElDropdownItem command="logout" divided>{{ uiText("Sign out") }}</ElDropdownItem></ElDropdownMenu></template></ElDropdown>
        </div>
      </header>
      <main class="client-shell">
        <ElAlert v-if="error" :title="errorText" type="error" :closable="false" show-icon class="form-error"><ElButton @click="start">{{ uiText("Retry") }}</ElButton></ElAlert>
        <ElSkeleton v-if="session.loading.value" :rows="5" animated />
        <AccessForm v-else-if="!session.summary.value && session.challenge.value" />
        <template v-else-if="session.summary.value">
          <section class="page-header"><h1>{{ uiText("User") }} {{ session.summary.value.user.display_name || session.summary.value.user.username }}</h1></section>
          <div class="client-access-bar"><template v-if="session.strong.value"><span>{{ policy }}</span><div class="inline-actions"><ElButton :icon="Plus" :disabled="!canCreate" @click="modal = 'create'">{{ uiText("Create connection") }}</ElButton><ElButton :icon="Delete" :disabled="!connections.length" @click="modal = 'delete'">{{ uiText("Delete connection") }}</ElButton></div></template><template v-else><span>{{ session.summary.value.pin_enabled ? uiText("Basic access is open. Sign in with your password for full access.") : uiText("Basic access is open. Set a password for full access.") }}</span><ElButton @click="modal = session.summary.value.pin_enabled ? 'login' : 'setup'">{{ session.summary.value.pin_enabled ? uiText("Full access") : uiText("Set password") }}</ElButton></template></div>
          <ElEmpty v-if="!connections.length" :description="uiText('No data')" :image-size="48" />
          <template v-else>
            <div class="client-selection-row"><span>{{ uiText("Connection") }}</span><ElRadioGroup v-model="connectionID"><ElRadioButton v-for="item in connections" :key="item.connection.id" :value="item.connection.id">{{ item.connection.name }} · {{ item.node.name }}</ElRadioButton></ElRadioGroup></div>
            <div class="client-selection-row"><span>{{ uiText("Protocol") }}</span><strong>{{ isHysteria ? 'Hysteria2' : isMasque ? 'MASQUE' : 'AmneziaWG' }}</strong></div>
            <div class="client-selection-row"><span>{{ uiText("Application") }}</span><strong>{{ appName }}</strong></div>
            <ElAlert v-if="selected?.connection.pending" :title="uiText('The change has been saved and will be applied soon. This may take some time.')" type="info" :closable="false" show-icon class="form-notice" />
            <ElCollapse v-if="!isMasque" class="client-app-help"><ElCollapseItem :title="uiText('About {app}', { app: appName })" name="app"><div class="inline-actions client-app-links"><a v-for="link in appLinks" :key="link.url" :href="link.url" target="_blank" rel="noopener noreferrer">{{ uiText(link.name) }}</a></div></ElCollapseItem></ElCollapse>
            <section class="client-subscriptions"><h2>{{ isHysteria ? uiText("Subscriptions") : uiText("Configurations") }}</h2><ElCollapse v-model="expanded" accordion>
              <template v-if="isHysteria"><ElCollapseItem v-for="profile in profileRows" :key="profile.id" :name="profile.slug"><template #title><div class="client-profile-title"><strong>{{ profile.name || profile.slug }}</strong><span>{{ profileDescription(profile) }}</span></div></template><ConfigDetails v-if="expanded === profile.slug" :key="`${connectionID}-${profile.slug}-${session.strong.value}`" :connection-i-d="connectionID" :profile="profile.slug" /></ElCollapseItem></template>
              <template v-else><ElCollapseItem v-for="config in configs" :key="config.id" :name="config.id" :title="config.kind === 'apple_relay' ? `${config.name} · Apple Network Relay` : config.kind === 'masque_json' ? `${config.name} · MASQUE JSON` : config.name"><ConfigDetails v-if="expanded === config.id" :key="`${config.id}-${session.strong.value}`" :connection-i-d="connectionID" :config="config" /></ElCollapseItem></template>
            </ElCollapse><ElEmpty v-if="isHysteria ? !profileRows.length : !configs.length" :description="uiText('No data')" :image-size="48" /></section>
          </template>
        </template>
      </main>
      <ClientDialog v-if="modal" :key="modal" :mode="modal" @close="modal = undefined" @mode="modal = $event" @recovery="recovery = $event" />
      <ConfirmDialog v-if="confirmation" :title="uiText(confirmation.title)" :message="confirmation.message ? uiText(confirmation.message) : undefined" :confirm="uiText(confirmation.confirm)" :action="confirmation.action" @close="confirmation = undefined" />
      <ElDialog v-if="recovery" :model-value="true" destroy-on-close class="application-dialog" :title="uiText('Recovery code')" :close-on-click-modal="false" @close="recovery = ''; recoveryError = false"><p>{{ uiText("Save your new recovery code. The old code no longer works.") }}</p><pre class="recovery-code">{{ recovery }}</pre><ElAlert v-if="recoveryError" :title="t('Could not copy. Select and copy the link manually.')" type="error" :closable="false" /><template #footer><ElButton :icon="CopyDocument" @click="copyRecovery">{{ uiText("Copy") }}</ElButton><ElButton @click="recovery = ''; recoveryError = false">{{ uiText("Continue") }}</ElButton></template></ElDialog>
    </div>
  </ElConfigProvider>
</template>

<style scoped>
.client-app-header { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-height: 48px; padding: 0 24px; border-bottom: 1px solid var(--el-border-color); }
.client-app-header .brand { font-size: 18px; }
.client-app-header .el-button { min-width: 40px; height: 40px; padding: 0; }
.client-shell h1 { font-size: 20px; }
@media (max-width: 760px) { .client-app-header { padding: 0 16px; } }
</style>
