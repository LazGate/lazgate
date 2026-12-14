<script setup lang="ts">
import { componentLanguage } from '@shared/languages';
import { uiText } from '@shared/uiText';
import { computed, inject, onMounted, onUnmounted, ref, watch } from 'vue';
import { ElTableColumn, ElAlert, ElBadge, ElButton, ElCollapse, ElCollapseItem, ElConfigProvider, ElDialog, ElDropdown, ElDropdownItem, ElDropdownMenu, ElEmpty, ElPopover, ElRadioButton, ElRadioGroup, ElSkeleton, ElTimeline, ElTimelineItem } from 'element-plus';
import AppTable from '@shared/AppTable';
import ClientStatistics from './ClientStatistics.vue';
import FieldHelp from '@shared/FieldHelp.vue';
import UserMenuLabel from '@shared/UserMenuLabel.vue';
import PreferenceControls from '@shared/PreferenceControls.vue';
import { browserPreferences, saveBrowserPreferences, type UserPreferences } from '@shared/preferences';
import { Bell, CopyDocument, Delete, Plus } from '@element-plus/icons-vue';
import { useI18n } from '@shared/i18n';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import { formatDateTime } from '@shared/datetime';
import { profileDescription, profileName, useClientError } from './localization';
import { serviceName } from '@shared/serviceName';
import { eventText } from '@shared/eventText';
import { clientContext } from './context';
import { profiles, orderedRepresentations } from './model';
import { connectionGroups, groupProtocols, matchesProtocol, combinedRepresentations, protocolName } from './groupSelection';
import { clientAppLinks } from './appLinks';
import AppleRelayHelp from './AppleRelayHelp.vue';
import AccessForm from './AccessForm.vue';
import ClientDialog from './ClientDialog.vue';
import ConfigDetails from './ConfigDetails.vue';
import type { ClientDialogMode } from './ClientDialog.vue';

const session = inject(clientContext)!; const { t, locale } = useI18n();
const { error, errorText } = useClientError(t);
async function saveLocalPreferences(preferences: UserPreferences) { saveBrowserPreferences(preferences) }
const brand = serviceName;
const modal = ref<ClientDialogMode>(), recovery = ref(''), recoveryError = ref(false), connectionID = ref(''), expanded = ref(''), opened = ref(new Set<string>()), activity = ref(false);
const confirmation = ref<{ title: string; message?: string; confirm: string; action: () => Promise<void> }>();
const connections = computed(() => session.summary.value?.connections || []);
const groupID = ref(''), protocol = ref('');
const groups = computed(() => connectionGroups(session.summary.value).filter(group => group.connection_ids.length > 0));
watch(groups, items => { if (!items.some(item => item.id === groupID.value)) groupID.value = items[0]?.id || '' }, { immediate: true, flush: 'sync' });
const groupConnections = computed(() => {
  const ids = new Set(groups.value.find(item => item.id === groupID.value)?.connection_ids || []);
  return connections.value.filter(item => ids.has(item.connection.id) && item.connection.desired_status === "active");
});
const protocols = computed(() => groupProtocols(groupConnections.value));
watch(protocols, items => { if (!items.includes(protocol.value)) protocol.value = items[0] || '' }, { immediate: true, flush: 'sync' });
const protocolConnections = computed(() => groupConnections.value.filter(item => matchesProtocol(item, protocol.value)).sort((a, b) => a.node.name.localeCompare(b.node.name, locale.value)));
const showAllServers = computed(() => protocol.value !== 'masque' && protocolConnections.value.length > 0);
watch(protocolConnections, items => {
  if (connectionID.value === 'all' && showAllServers.value) return;
  if (!items.some(item => item.connection.id === connectionID.value)) connectionID.value = showAllServers.value && items.length > 1 ? 'all' : items[0]?.connection.id || '';
}, { immediate: true, flush: 'sync' });
const allConnections = computed(() => connectionID.value === 'all');
const selected = computed(() => connections.value.find(item => item.connection.id === connectionID.value));
const representationID = ref('');
const representations = computed(() => orderedRepresentations(allConnections.value ? combinedRepresentations(protocolConnections.value, session.summary.value?.representations) : session.summary.value?.representations?.[connectionID.value] || []));
const appChoices = computed(() => representations.value.filter(item => item.kind !== 'amnezia_conf'));
const representation = computed(() => appChoices.value.find(item => item.id === representationID.value) || appChoices.value[0]);
const formatChoices = computed(() => representation.value?.client === 'amnezia'
  ? representations.value.filter(item => item.client === 'amnezia') : []);
watch(appChoices, items => { if (!items.some(item => item.id === representationID.value)) representationID.value = items[0]?.id || '' }, { immediate: true });
const exportSelection = computed(() => `${groupID.value}:${protocol.value}:${connectionID.value}:${representation.value?.id || ''}:${session.strong.value}`);
watch(exportSelection, () => { expanded.value = ''; opened.value = new Set() }, { flush: 'sync' });
watch(expanded, name => { if (name) opened.value.add(name) }, { flush: 'sync' });
const profileRows = computed(() => profiles(session.summary.value, representation.value?.client));
const limit = computed(() => session.summary.value?.policy?.connection_limit || 0);
const canCreate = computed(() => session.strong.value && (limit.value === -1 || limit.value > connections.value.length));
const policy = computed(() => limit.value === -1 ? uiText("You can create unlimited connections. Current count: {count}.", { count: connections.value.length }) : limit.value > 0 ? uiText("You can create {remaining} more. Used: {count} of {limit}.", { remaining: Math.max(0, limit.value - connections.value.length), count: connections.value.length, limit: limit.value }) : uiText("Self-service connection creation is not allowed."));
const appName = computed(() => representation.value?.name || '');
const appLinks = computed(() => clientAppLinks(representation.value?.client || ''));
async function refreshManagement() {
  error.value = '';
  try { await session.loadSummary() } catch (reason) { error.value = reason }
}
async function start() { error.value = ''; try { await session.start() } catch (reason) { error.value = reason } }
function logout() { confirmation.value = { title: "Sign out?", confirm: "Sign out", action: session.logout } }
function rotate() { confirmation.value = { title: "Reset recovery code?", message: "A new recovery code will be created.\nThe old recovery code will no longer work.\nYou will be signed out on all devices.\nVPN connections will not change.", confirm: "Reset", action: async () => { recovery.value = await session.rotateRecovery() } } }
async function copyRecovery() { try { await navigator.clipboard.writeText(recovery.value) } catch { recoveryError.value = true } }
const lastRead = ref<string>();
const unread = computed(() => {
  const events = session.events.value;
  return activity.value ? 0 : events.length - 1 - events.findIndex(event => event.id === lastRead.value);
});
watch([session.events, activity], ([events, open]) => {
  if (open || !events.length) lastRead.value = events.at(-1)?.id;
});
function userAction(command: string) {
  if (session.strong.value) {
    if (command === 'logout') logout();
    if (command === 'recovery') rotate();
  } else if (command === 'access' && session.summary.value) {
    modal.value = session.summary.value.pin_enabled ? 'login' : 'setup';
  }
}
const serverHelp = computed(() => [
  uiText('“All servers” is a subscription that includes all servers for the selected connection and protocol. Refreshing the subscription in the app automatically updates the server list and settings.'),
  uiText('When you refresh a subscription for a specific server, only that server’s settings are updated. New servers are not added.'),
  uiText('MASQUE, “Hysteria URI” and AmneziaVPN use standalone configurations without a subscription. If the settings change, import the configuration again.'),
].join('\n\n'));
const pages = { configurations: 'Configurations', management: 'Management', statistics: 'Statistics' } as const;
type Page = keyof typeof pages;
const fragment = ref(location.hash);
// A basic session displays configurations even when opened from an old
// private link. Keep the URL in sync before the user upgrades access.
watch([session.summary, session.strong, fragment], ([summary, strong, hash]) => {
  if (!summary || strong || !['#statistics', '#management'].includes(hash)) return;
  history.replaceState(history.state, '', '#configurations');
  fragment.value = location.hash;
}, { immediate: true });
const page = computed<Page>(() => {
  const value = fragment.value.slice(1);
  return session.strong.value && (value === 'management' || value === 'statistics') ? value : 'configurations';
});
const userName = computed(() => session.summary.value?.user.display_name || session.summary.value?.user.username);
const deleteID = ref('');
function openDelete(id: string) { deleteID.value = id; modal.value = 'delete' }
function navigate() { fragment.value = location.hash }
onMounted(() => window.addEventListener('hashchange', navigate));
onUnmounted(() => window.removeEventListener('hashchange', navigate));
watch(page, () => { modal.value = undefined; expanded.value = ''; opened.value = new Set() });
watch([page, locale, userName], () => { document.title = userName.value ? uiText(pages[page.value]) + ' · ' + userName.value : brand.value }, { immediate: true });
onMounted(start); onUnmounted(() => { recovery.value = ''; session.stop() });
</script>
<template>
  <ElConfigProvider :locale="componentLanguage(locale)">
    <div class="client-layout">
      <header class="client-app-header">
        <span class="brand">{{ brand }}</span>
        <nav v-if="session.summary.value" :aria-label="uiText('Navigation')">
          <template v-for="(label, key) in pages" :key="key">
            <a v-if="key === 'configurations' || session.strong.value" :href="'#'+key" :aria-current="page === key ? 'page' : undefined">{{ uiText(label) }}</a>
          </template>
        </nav>
        <div class="inline-actions">
          <PreferenceControls v-if="!session.summary.value" :preferences="browserPreferences" :save="saveLocalPreferences" />
          <ElPopover v-if="session.summary.value" v-model:visible="activity" trigger="click" placement="bottom-end" :width="420" :popper-style="{ maxWidth: 'calc(100vw - 24px)' }"><template #reference><ElBadge :value="unread" :hidden="!unread" :max="99"><ElButton text :icon="Bell" :aria-expanded="activity" :title="uiText('Events')" :aria-label="uiText('Events')" /></ElBadge></template><div class="activity-feed"><ElEmpty v-if="!session.events.value.length" :description="uiText('No events during this session')" :image-size="48" /><ElTimeline v-else><ElTimelineItem v-for="event in [...session.events.value].reverse()" :key="event.id" :timestamp="formatDateTime(event.created_at_ms, locale)"><p>{{ eventText(event) }}</p></ElTimelineItem></ElTimeline></div></ElPopover>
          <ElDropdown v-if="session.summary.value" trigger="click" @command="userAction">
            <ElButton class="user-menu" text :title="uiText('User actions')" :aria-label="uiText('User actions')">
              <UserMenuLabel :name="userName || uiText('User')" />
            </ElButton>
            <template #dropdown>
              <ElDropdownMenu>
                <PreferenceControls menu :preferences="session.strong.value ? session.preferences.value : browserPreferences"
                  :save="session.strong.value ? session.savePreferences : saveLocalPreferences" />
                <template v-if="session.strong.value">
                  <ElDropdownItem command="recovery">{{ uiText("Reset recovery code") }}</ElDropdownItem>
                  <ElDropdownItem command="logout" divided>{{ uiText("Sign out") }}</ElDropdownItem>
                </template>
                <ElDropdownItem v-else command="access" divided>
                  {{ session.summary.value.pin_enabled ? uiText("Full access") : uiText("Set password") }}
                </ElDropdownItem>
              </ElDropdownMenu>
            </template>
          </ElDropdown>
        </div>
      </header>
      <main class="client-shell">
        <ElAlert v-if="error" :title="errorText" type="error" :closable="false" show-icon class="form-error"><ElButton @click="start">{{ uiText("Retry") }}</ElButton></ElAlert>
        <ElSkeleton v-if="session.loading.value" :rows="5" animated />
        <ElAlert v-else-if="!session.summary.value && !session.token && !session.challenge.value" type="info" :closable="false" :title="uiText('Open your personal link to sign in.')" />
        <AccessForm v-else-if="!session.summary.value && session.challenge.value" />
        <template v-else-if="session.summary.value">
          <section class="page-header">
            <h1>{{ uiText(pages[page]) }}</h1>
            <div v-if="page === 'management'" class="inline-actions">
              <ElButton :icon="Plus" :disabled="!canCreate" @click="modal = 'create'">{{ uiText('Create connection') }}</ElButton>
              <ElButton @click="refreshManagement">{{ uiText('Refresh') }}</ElButton>
            </div>
          </section>
          <ClientStatistics v-if="page === 'statistics'" />
          <template v-else-if="page === 'management'">
            <p class="muted">{{ policy }}</p>
            <AppTable :data="connections" row-key="connection.id">
              <ElTableColumn prop="connection.name" :label="uiText('Connection')" min-width="160" />
              <ElTableColumn prop="node.name" :label="uiText('Server')" min-width="140" />
              <ElTableColumn :label="uiText('Protocol')" min-width="120"><template #default="{ row }">{{ protocolName(row.connection.protocol) }}</template></ElTableColumn>
              <ElTableColumn :label="uiText('Access')" min-width="160"><template #default="{ row }">{{ uiText(row.connection.pending ? 'Pending' : row.connection.desired_status === 'held' ? 'Blocked' : 'Active') }}</template></ElTableColumn>
              <ElTableColumn :label="uiText('Status')" min-width="110"><template #default="{ row }">{{ uiText(session.summary.value?.sessions?.[row.connection.id] ? 'Online' : 'Offline') }}</template></ElTableColumn>
              <ElTableColumn :label="uiText('Sessions')" min-width="150"><template #default="{ row }">{{ session.summary.value?.sessions?.[row.connection.id] || 0 }}</template></ElTableColumn>
              <ElTableColumn width="64" align="right" fixed="right"><template #default="{ row }">
                <ElButton text type="danger" :icon="Delete" :aria-label="uiText('Delete connection')" :title="uiText('Delete connection')" @click="openDelete(row.connection.id)" />
              </template></ElTableColumn>
            </AppTable>
          </template>
          <template v-else>
          <ElEmpty v-if="!connections.length" :description="uiText('No data')" :image-size="48" />
          <template v-else>
            <div class="client-selection-row"><span>{{ uiText('Connection') }}</span><ElRadioGroup v-model="groupID" :aria-label="uiText('Connection')"><ElRadioButton v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }}</ElRadioButton></ElRadioGroup></div>
            <div class="client-selection-row"><span>{{ uiText('Protocol') }}</span><ElRadioGroup v-model="protocol" :aria-label="uiText('Protocol')"><ElRadioButton v-for="value in protocols" :key="value" :value="value">{{ protocolName(value) }}</ElRadioButton></ElRadioGroup></div>
            <div class="client-selection-row">
              <span class="client-server-label">
                {{ uiText('Server') }}
                <FieldHelp v-if="protocolConnections.length" :label="uiText('Server')" :text="serverHelp" />
              </span>
              <ElRadioGroup v-model="connectionID" :aria-label="uiText('Server')">
                <ElRadioButton v-if="showAllServers" value="all">{{ uiText('All servers') }}</ElRadioButton>
                <ElRadioButton v-for="item in protocolConnections" :key="item.connection.id" :value="item.connection.id">{{ item.node.name }}</ElRadioButton>
              </ElRadioGroup>
            </div>
            <div v-if="representation" class="client-selection-row"><span>{{ uiText("Application") }}</span><ElRadioGroup v-if="appChoices.length > 1" v-model="representationID" :aria-label="uiText('Application')"><ElRadioButton v-for="item in appChoices" :key="item.id" :value="item.id">{{ uiText(item.name) }}</ElRadioButton></ElRadioGroup><strong v-else>{{ uiText(appName) }}</strong></div>
            <ElAlert v-if="selected?.connection.pending" :title="uiText('The change has been saved and will be applied soon. This may take some time.')" type="info" :closable="false" show-icon class="form-notice" />
            <ElCollapse v-if="appLinks.length" class="client-app-help"><ElCollapseItem :title="uiText('About {app}', { app: appName })" name="app"><div class="inline-actions client-app-links"><a v-for="link in appLinks" :key="link.url" :href="link.url" target="_blank" rel="noopener noreferrer">{{ uiText(link.name) }}</a></div><AppleRelayHelp v-if="representation?.client === 'apple-relay'" /></ElCollapseItem></ElCollapse>
            <ElAlert v-if="representation?.client === 'karing'" :title="uiText('Karing 1.2.26.2934 or later: routing setup')" type="info" :closable="false" show-icon class="form-notice karing-setup">
              <ol>
                <li>{{ uiText('When importing, enable “Keep [VPN provider] Diversion Rules”.') }}</li>
                <li>{{ uiText('Open “Diversion Rules”: turn off “Disable [VPN provider] Diversion Rules” and “Custom Diversion Group”, then enable this subscription’s rules.') }}</li>
                <li>{{ uiText('On the Karing home screen, select “Rule” instead of “Global”. Under “Current Profile”, select the connection you added.') }}</li>
              </ol>
              <p>{{ uiText('Configure DNS in Karing. AmneziaWG connections can access only the addresses and IP versions allowed by the server settings.') }}</p>
            </ElAlert>
            <ElAlert v-else-if="representation?.notice && !formatChoices.length" :title="uiText(representation.notice)" type="info" :closable="false" show-icon class="form-notice" />
            <section class="client-subscriptions">
              <h2>{{ representation?.subscription ? uiText('Subscriptions') : uiText('Configurations') }}</h2>
              <ElAlert v-if="representation?.unavailable_reason" :title="uiText(representation.unavailable_reason)" type="error" :closable="false" show-icon />
              <ElCollapse v-else-if="representation" :key="exportSelection" v-model="expanded" accordion>
                <template v-if="representation.routing">
                <ElCollapseItem v-for="profile in profileRows" :key="profile.id" :name="profile.slug">
                  <template #title><div class="client-profile-title"><strong>{{ profileName(profile) }}</strong><span>{{ profileDescription(profile) }}</span></div></template>
                  <ConfigDetails v-if="opened.has(profile.slug)" :key="`${exportSelection}-${profile.slug}`" :connection-i-d="allConnections ? '' : connectionID" :group-i-d="allConnections ? groupID : undefined" :protocol="protocol" :representation="representation" :profile="profile.slug" />
                </ElCollapseItem>
                </template>
                <template v-else-if="formatChoices.length">
                  <ElCollapseItem v-for="format in formatChoices" :key="format.id" :name="format.id" :title="format.kind === 'amnezia_vpn' ? '.vpn' : '.conf'">
                    <p v-if="format.notice">{{ uiText(format.notice) }}</p>
                    <ConfigDetails v-if="expanded === format.id" :connection-i-d="connectionID" :representation="format" />
                  </ElCollapseItem>
                </template>
                <ElCollapseItem v-else name="configuration" :title="uiText(appName)">
                  <ConfigDetails v-if="opened.has('configuration')" :connection-i-d="allConnections ? '' : connectionID" :group-i-d="allConnections ? groupID : undefined" :protocol="protocol" :representation="representation" />
                </ElCollapseItem>
              </ElCollapse>
              <ElAlert v-else-if="session.summary.value?.representation_errors?.[connectionID]" :title="uiText(session.summary.value.representation_errors[connectionID]!)" type="error" :closable="false" />
              <ElEmpty v-else :description="uiText('No compatible representations')" :image-size="48" />
            </section>
          </template>
        </template>
          </template>
      </main>
      <ClientDialog v-if="modal" :key="modal" :mode="modal" :connection-i-d="modal === 'delete' ? deleteID : undefined" @close="modal = undefined" @mode="modal = $event" @recovery="recovery = $event" />
      <ConfirmDialog v-if="confirmation" :title="uiText(confirmation.title)" :message="confirmation.message ? uiText(confirmation.message) : undefined" :confirm="uiText(confirmation.confirm)" :action="confirmation.action" @close="confirmation = undefined" />
      <ElDialog v-if="recovery" :model-value="true" destroy-on-close class="application-dialog" :title="uiText('Recovery code')" :close-on-click-modal="false" @close="recovery = ''; recoveryError = false"><p>{{ uiText("Save your new recovery code. The old code no longer works.") }}</p><pre class="recovery-code">{{ recovery }}</pre><ElAlert v-if="recoveryError" :title="t('Could not copy. Select and copy the link manually.')" type="error" :closable="false" /><template #footer><ElButton :icon="CopyDocument" @click="copyRecovery">{{ uiText("Copy") }}</ElButton><ElButton @click="recovery = ''; recoveryError = false">{{ uiText("Continue") }}</ElButton></template></ElDialog>
    </div>
  </ElConfigProvider>
</template>

<style scoped>
.client-app-header { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px 16px; min-height: 48px; padding: 0 24px; border-bottom: 1px solid var(--el-border-color); }
.client-app-header .brand { font-size: 18px; white-space: nowrap; flex-shrink: 0; }
.client-app-header .el-button { min-width: 40px; height: 40px; padding: 0; }
.client-app-header nav { display:flex; flex:1; gap:20px; overflow-x:auto; min-width:0; }
.client-app-header nav a { color:var(--el-text-color-regular); padding:14px 0; border-bottom:2px solid transparent; text-decoration:none; }
.client-app-header nav a[aria-current], .client-app-header nav a:hover { color:var(--el-color-primary); border-color:currentColor; }
.client-app-header .user-menu { padding: 8px; }
@media (max-width: 760px) { .client-app-header .user-menu { min-width: 44px; height: 44px; } }
@media (max-width: 860px) { .client-app-header nav { order:3; flex-basis:100%; } }
.client-shell h1 { font-size: 20px; }
.karing-setup ol { margin: 8px 0; padding-inline-start: 20px; }
.karing-setup li + li { margin-top: 6px; }
.karing-setup p { margin: 8px 0 0; }
.karing-setup { overflow-wrap: anywhere; }
@media (max-width: 760px) { .client-app-header { padding: 0 16px; } }
</style>
