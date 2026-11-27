<script setup lang="ts">
import { message } from '@shared/uiText';

import { messages } from '@shared/messages';

import { useI18n } from '@shared/i18n';
defineProps<{ status: string; pending?: boolean; errorID?: string; access?: boolean }>();
const { t } = useI18n();
</script>
<template>
  <span class="status-label" :class="status">{{ t(access && status === 'active' ? 'Allowed' : access && status === 'held' ? message('Blocked', 'access') : messages[`status_${status}`] ?? (`status_${status}`)) }}</span>
  <span v-if="pending" class="subline">{{ t("Awaiting application") }}</span>
  <span v-if="errorID" class="subline error-text">{{ t("Error ID: {id}", { id: errorID }) }}</span>
</template>
