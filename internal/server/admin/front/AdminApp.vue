<script setup lang="ts">
import { componentLanguage } from '@shared/languages';

import { computed, inject, onMounted, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElBadge, ElButton, ElConfigProvider, ElDrawer, ElDropdown, ElDropdownItem, ElDropdownMenu, ElIcon, ElMessage, ElPopover } from 'element-plus';
import PreferenceControls from '@shared/PreferenceControls.vue';
import { ArrowDown, Bell, Connection, Warning, CircleClose, User } from '@element-plus/icons-vue';
import { Menu as MenuIcon } from '@lucide/vue';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import { publicError } from '@shared/error';
import { serverTone } from './dashboard/model';
import { adminContext } from './context';
import NotificationsPanel from './NotificationsPanel.vue';
import { uiText } from '@shared/uiText';
import Navigation from './Navigation.vue';
import { serviceName } from '@shared/serviceName';

const session = inject(adminContext)!;
const route = useRoute(), router = useRouter();
const { t, locale } = useI18n();
const name = serviceName;
watch(name, value => { document.title = value });
const error = ref(''), activity = ref(false), logout = ref(false);
const mobileMenu = ref(false);
let desktopViewport: MediaQueryList | undefined;
const closeDesktopMenu = (event: MediaQueryListEvent) => { if (event.matches) mobileMenu.value = false };
const live = computed(() => session.connection.value === 'online' && !session.statusError.value && Boolean(session.status.value));
const health = computed(() => live.value && session.status.value ? serverTone(session.status.value.online_nodes, session.status.value.total_nodes) : 'neutral');
const timestamp = computed(() => session.status.value ? new Intl.DateTimeFormat(locale.value, { hour: '2-digit', minute: '2-digit', second: '2-digit' }).format(session.status.value.updated_at_ms) : '—');
async function start() { error.value = ''; try { await session.start() } catch (reason) { error.value = publicError(reason, t) } }
function navigate(key: string) {
  if (key === 'dashboard' || key === 'users' || key === 'nodes') void router.push(key === 'dashboard' ? '/' : `/${key}`);
  else if (key.startsWith('administration/')) void router.push(`/${key}`);
  else if (key === 'logout') logout.value = true;
  else if (key === 'licenses') window.open(`${session.prefix}/assets/vue/THIRD_PARTY_LICENSES.md`, '_blank', 'noopener,noreferrer');
  else window.location.assign(`${session.prefix}/${key}`);
}
watch(session.notification, message => { if (message) ElMessage({ message, type: 'info' }) });
watch(() => route.fullPath, () => { mobileMenu.value = false; activity.value = false });
async function navigateSection(path: string) {
  const failure = await router.push(path);
  if (!failure || route.path === path) mobileMenu.value = false;
}
onMounted(() => {
  document.title = name.value;
  desktopViewport = window.matchMedia('(min-width: 761px)');
  desktopViewport.addEventListener('change', closeDesktopMenu);
  void start();
});
onUnmounted(() => { desktopViewport?.removeEventListener('change', closeDesktopMenu); session.stop() });
</script>

<template>
  <ElConfigProvider :locale="componentLanguage(locale)">
    <div v-if="session.ready.value" class="admin-layout">
      <header class="admin-header admin-navigation-header">
        <ElButton text class="admin-menu-toggle" :icon="MenuIcon" :aria-label="t('Navigation')" :aria-expanded="mobileMenu" @click="mobileMenu = true" />
        <RouterLink class="brand" to="/">{{ name }}</RouterLink>
        <nav class="desktop-navigation" :aria-label="t('Navigation')"><Navigation @select="navigateSection" /></nav>
        <div class="header-actions">
          <ElPopover v-model:visible="activity" placement="bottom-end" trigger="click" :width="420" :popper-style="{ maxWidth: 'calc(100vw - 24px)' }">
            <template #reference><ElBadge class="notification-badge" :value="session.unread.value" :hidden="!session.unread.value" :max="99"><ElButton text class="notification-bell" :icon="Bell" :aria-label="uiText('Notifications')" :title="uiText('Notifications')" /></ElBadge></template>
            <NotificationsPanel v-if="activity" @navigate="activity=false" />
          </ElPopover>
          <ElDropdown trigger="click" @command="navigate"><ElButton class="user-menu" text :aria-label="session.principal.value?.name || t('Administrator')"><ElIcon class="admin-user-icon"><User /></ElIcon><span class="user-menu-name">{{ session.principal.value?.name || t("Administrator") }}</span><ElIcon><ArrowDown /></ElIcon></ElButton><template #dropdown><ElDropdownMenu><PreferenceControls menu :preferences="session.preferences.value" :save="session.savePreferences" /><ElDropdownItem command="licenses">{{ t("Component licenses") }}</ElDropdownItem><ElDropdownItem command="logout" divided>{{ t("Sign out") }}</ElDropdownItem></ElDropdownMenu></template></ElDropdown>
        </div>
      </header>
      <ElDrawer v-model="mobileMenu" :title="name" direction="ltr" size="min(280px, 85vw)" class="admin-navigation-drawer" :modal-class="'admin-navigation-mask'">
        <nav :aria-label="t('Navigation')"><Navigation mode="vertical" @select="navigateSection" /></nav>
      </ElDrawer>
      <main class="admin-shell"><RouterView /></main>
      <footer class="status-footer" :aria-label="t('Current status')" aria-live="polite">
        <RouterLink to="/nodes" class="footer-health" :class="`tone-${health}`"><ElIcon v-if="health === 'danger'"><CircleClose /></ElIcon><ElIcon v-else-if="health === 'warning'"><Warning /></ElIcon>{{ t("Servers") }}: {{ session.status.value ? `${session.status.value.online_nodes} / ${session.status.value.total_nodes}` : '— / —' }}</RouterLink>
        <span>{{ t("Connections online") }}: {{ session.status.value?.online_connections ?? '—' }}</span>
        <span class="footer-connection" :class="live ? '' : 'warning-text'"><ElIcon><Connection /></ElIcon>{{ t(live ? 'Connected to {serviceName}' : session.connection.value === 'connecting' && !session.statusError.value ? 'Connecting to {serviceName}…' : 'Not connected to {serviceName}', { serviceName: name }) }}</span>
        <span class="footer-timestamp">{{ t(live ? 'Updated' : 'Data as of') }} {{ timestamp }}</span>
      </footer>
      <ConfirmDialog v-if="logout" :title="t('Sign out?')" :confirm="t('Sign out')" :action="session.logout" @close="logout = false" />
    </div>
    <main v-else class="auth-shell"><div v-if="error" class="auth-panel"><ElAlert type="error" :title="error" :closable="false" show-icon /><ElButton @click="start">{{ t("Retry") }}</ElButton></div><p v-else role="status">{{ t("Loading…") }}</p></main>
  </ElConfigProvider>
</template>

<style scoped>
.admin-menu-toggle { display: none; }
.admin-menu-toggle :deep(svg) { width: 18px; height: 18px; }
.admin-navigation-header { min-height: 48px; padding: 0 24px; gap: 16px; flex-wrap: nowrap; }
.admin-navigation-header .brand { font-size: 18px; flex-shrink: 0; }
.admin-navigation-header .desktop-navigation :deep(.el-menu) { height: 48px; --el-menu-horizontal-height: 48px; }
.admin-navigation-header .desktop-navigation :deep(.el-menu-item), .admin-navigation-header .desktop-navigation :deep(.el-sub-menu__title) { padding-left: 14px; padding-right: 14px; }
.admin-navigation-header .desktop-navigation :deep(.el-sub-menu__title) { padding-right: 32px; }
.admin-navigation-header .header-actions { gap: 8px; flex-shrink: 0; }
.admin-navigation-header .header-actions :deep(.el-button) { height: 40px; padding: 8px; }
.notification-badge { flex-shrink: 0; }
.notification-bell { width: 44px; }
.notification-badge :deep(.el-badge__content.is-fixed) { top: 2px; right: 0; transform: none; }
.admin-navigation-header .user-menu-name { max-width: 160px; overflow: hidden; text-overflow: ellipsis; }
.admin-navigation-header .admin-user-icon { margin: 0 8px 0 0; }
@media (max-width: 760px) {
  .admin-navigation-header { padding: 0 12px; }
  .admin-navigation-header .brand, .admin-navigation-header .desktop-navigation { display: none; }
  .admin-menu-toggle { display: inline-flex; width: 44px; height: 48px; padding: 0; }
  .admin-navigation-header .header-actions :deep(.el-button) { min-width: 44px; height: 44px; }
}
@media (min-width: 761px) {
  .admin-navigation-header .desktop-navigation { display: block; }
}
</style>

<style>
.admin-navigation-drawer .el-drawer__header { margin-bottom: 16px; color: var(--el-text-color-primary); }
.admin-navigation-drawer .el-drawer__body { padding: 0 8px 16px; }
.admin-navigation-drawer .el-menu { border: 0; --el-menu-bg-color: transparent; }
</style>
