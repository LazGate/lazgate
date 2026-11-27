<script setup lang="ts">
import { message } from '@shared/uiText';
import { messages } from '@shared/messages';

import { formatDateTime } from '@shared/datetime';
import { computed, inject, onUnmounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElInput, ElOption, ElSelect, ElSkeleton, ElTableColumn, ElTooltip } from 'element-plus';
import { Edit, Key, Plus, Search, SwitchButton } from '@element-plus/icons-vue';
import PageHeader from '../PageHeader.vue';
import AppTable from '@shared/AppTable';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import { publicError } from '@shared/error';
import { adminContext } from '../context';
import StatusLabel from '../StatusLabel.vue';
import InviteDialog from './InviteDialog.vue';
import AdminDialog from './AdminDialog.vue';
import { inviteFilters, inviteStatus, isSelf, lastOwner, matchesInvite, type Administrator, type Invite, type InviteFilter } from './model';

const session = inject(adminContext)!;
const route = useRoute(), router = useRouter();
const { t, locale } = useI18n();
const isInvites = computed(() => route.path.endsWith('/invites'));
const owner = computed(() => session.principal.value?.role === 'owner');
const admins = ref<Administrator[]>([]), invites = ref<Invite[]>([]), loading = ref(false), loaded = ref(false), error = ref(''), search = ref(''), now = ref(Date.now());
const inviteDialog = ref(false), editing = ref<{ admin: Administrator; mode: 'edit' | 'password' }>();
const confirmation = ref<{ title: string; message: string; action: () => Promise<void> }>();
const filter = computed<InviteFilter>({ get: () => inviteFilters.includes(String(route.query.status) as InviteFilter) ? String(route.query.status) as InviteFilter : 'active', set: value => { void router.replace({ query: { ...route.query, status: value } }) } });
const inviteRows = computed(() => invites.value.filter(invite => matchesInvite(invite, filter.value, now.value)));
const adminRows = computed(() => admins.value.filter(admin => `${admin.login} ${admin.display_name}`.toLocaleLowerCase().includes(search.value.toLocaleLowerCase())));
const date = (value?: string | number | null) => formatDateTime(value, locale.value);
let controller: AbortController | undefined, debounce: ReturnType<typeof setTimeout> | undefined;
const actionController = new AbortController();
async function load() {
  controller?.abort();
  if (!owner.value) return;
  controller = new AbortController(); const { signal } = controller;
  loading.value = true; error.value = '';
  try {
    if (isInvites.value) { const data = await session.json<{ invites: Invite[] }>('/admin-invites', { signal }); if (!signal.aborted) invites.value = data.invites || [] }
    else { const data = await session.json<{ admins: Administrator[] }>('/admins', { signal }); if (!signal.aborted) admins.value = data.admins || [] }
    if (!signal.aborted) { loaded.value = true; now.value = Date.now() }
  } catch (reason) { if (!signal.aborted) error.value = publicError(reason, t) }
  finally { if (!signal.aborted) loading.value = false }
}
function revokeInvite(invite: Invite) {
  confirmation.value = { title: t("Revoke invitation?"), message: t("Registration using this invitation will no longer be possible."), action: async () => {
    await session.json(`/admin-invites/${encodeURIComponent(invite.id)}/revoke`, { method: 'POST', signal: actionController.signal }); session.notify(t("Invitation revoked")); await load();
  } };
}
function revokeSessions(admin: Administrator) {
  confirmation.value = { title: t("Revoke sessions?"), message: t("All active sessions for administrator {login} will be terminated.", { login: admin.login }), action: async () => {
    await session.json(`/admins/${encodeURIComponent(admin.id)}/revoke-sessions`, { method: 'POST', signal: actionController.signal }); session.notify(t("Sessions revoked")); await load();
  } };
}
watch(isInvites, () => { loaded.value = false; admins.value = []; invites.value = []; search.value = ''; editing.value = undefined; inviteDialog.value = false; confirmation.value = undefined; void load() }, { immediate: true });
watch(session.revision, () => { clearTimeout(debounce); debounce = setTimeout(load, 400) });
onUnmounted(() => { controller?.abort(); actionController.abort(); clearTimeout(debounce) });
</script>
<template>
  <PageHeader :title="t(isInvites ? 'Invitations' : 'Administrators')" back="/administration" :refresh="owner" :loading="loading" @refresh="load" />
  <ElAlert v-if="!owner" :title="t('You do not have permission for this action.')" :description="t('Only the owner can manage invitations and administrators.')" type="warning" :closable="false" show-icon />
  <template v-else>
    <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon class="form-error"><ElButton @click="load">{{ t("Retry") }}</ElButton></ElAlert>
    <div v-if="isInvites" class="action-bar"><ElButton :icon="Plus" @click="inviteDialog = true">{{ t("Create invitation") }}</ElButton></div>
    <div class="table-toolbar">
      <ElSelect v-if="isInvites" v-model="filter" :aria-label="t('Invitation status')" style="width: 220px"><ElOption v-for="value in inviteFilters" :key="value" :value="value" :label="t(messages[`invite_${value}`] ?? (`invite_${value}`))" /></ElSelect>
      <ElInput v-else v-model="search" :prefix-icon="Search" :placeholder="t('Search administrators')" :aria-label="t('Search administrators')" clearable class="table-search" />
      <span class="helper">{{ t("Records: {count}", { count: isInvites ? inviteRows.length : adminRows.length }) }}</span>
    </div>
    <ElSkeleton v-if="!loaded && loading" :rows="5" animated />
    <AppTable v-if="loaded && isInvites" :data="inviteRows" row-key="id">
      <ElTableColumn :label="t('Role')" min-width="140"><template #default="{ row }">{{ t(messages[`role_${row.role}`] ?? (`role_${row.role}`)) }}</template></ElTableColumn>
      <ElTableColumn :label="t('Status')" min-width="140"><template #default="{ row }"><span :class="inviteStatus(row as Invite, now) === 'active' ? 'healthy-text' : 'tone-neutral'">{{ t(messages[`inviteStatus_${inviteStatus(row as Invite, now)}`] ?? (`inviteStatus_${inviteStatus(row as Invite, now)}`)) }}</span></template></ElTableColumn>
      <ElTableColumn :label="t('Expires')" min-width="165"><template #default="{ row }">{{ date(row.expires_at) }}</template></ElTableColumn>
      <ElTableColumn prop="invited_by_login_snapshot" :label="t('Created by')" min-width="140" />
      <ElTableColumn :label="t('Used by')" min-width="140"><template #default="{ row }">{{ row.used_by_login || row.used_by_identity_id || '—' }}<span v-if="row.used_by_display_name" class="subline">{{ row.used_by_display_name }}</span></template></ElTableColumn>
      <ElTableColumn :label="t('Note')" min-width="160"><template #default="{ row }">{{ row.note || '—' }}</template></ElTableColumn>
      <ElTableColumn :label="t('Actions')" min-width="110"><template #default="{ row }"><ElButton v-if="inviteStatus(row as Invite, now) === 'active'" @click="revokeInvite(row as Invite)">{{ t("Revoke") }}</ElButton><span v-else>—</span></template></ElTableColumn>
    </AppTable>
    <AppTable v-if="loaded && !isInvites" :data="adminRows" row-key="id">
      <ElTableColumn prop="login" :label="t('Login')" min-width="145" />
      <ElTableColumn prop="display_name" :label="t(message('Name', 'user'))" min-width="145" />
      <ElTableColumn :label="t('Role')" min-width="130"><template #default="{ row }">{{ t(messages[`role_${row.role}`] ?? (`role_${row.role}`)) }}</template></ElTableColumn>
      <ElTableColumn :label="t('Status')" min-width="115"><template #default="{ row }"><StatusLabel :status="row.status" /></template></ElTableColumn>
      <ElTableColumn :label="t('Password change')" min-width="140"><template #default="{ row }"><span :class="row.must_change_password ? 'warning-text' : 'tone-neutral'">{{ t(row.must_change_password ? 'Required' : 'Not required') }}</span></template></ElTableColumn>
      <ElTableColumn :label="t('Last activity')" min-width="165"><template #default="{ row }"><span v-if="row.online" class="healthy-text">{{ t("Connected") }}</span><span v-else>{{ date(row.last_seen_at) }}</span></template></ElTableColumn>
      <ElTableColumn :label="t('Actions')" min-width="170"><template #default="{ row }"><div class="inline-actions">
        <ElTooltip :content="t('Edit {login}', { login: row.login })"><ElButton :icon="Edit" :aria-label="t('Edit {login}', { login: row.login })" @click="editing = { admin: row as Administrator, mode: 'edit' }" /></ElTooltip>
        <ElTooltip :content="t(isSelf(row as Administrator, session.principal.value) ? 'Change password' : 'Reset password')"><ElButton :icon="Key" :aria-label="t(isSelf(row as Administrator, session.principal.value) ? 'Change password' : 'Reset password')" @click="editing = { admin: row as Administrator, mode: 'password' }" /></ElTooltip>
        <ElTooltip :content="t('Revoke sessions')"><ElButton :icon="SwitchButton" :aria-label="t('Revoke sessions')" @click="revokeSessions(row as Administrator)" /></ElTooltip>
      </div><span v-if="lastOwner(row as Administrator, admins)" class="subline">{{ t("Last active owner") }}</span></template></ElTableColumn>
    </AppTable>
  </template>
  <InviteDialog v-if="inviteDialog" @close="inviteDialog = false" @created="load" />
  <AdminDialog v-if="editing" :key="`${editing.admin.id}-${editing.mode}`" :admin="editing.admin" :mode="editing.mode" :last-owner="lastOwner(editing.admin, admins)" @close="editing = undefined" @saved="load" />
  <ConfirmDialog v-if="confirmation" :title="confirmation.title" :message="confirmation.message" :confirm="t('Revoke')" :action="confirmation.action" @close="confirmation = undefined" />
</template>
