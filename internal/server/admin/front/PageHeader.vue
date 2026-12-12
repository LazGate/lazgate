<script setup lang="ts">
import { useRouter, type RouteLocationRaw } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElButton, ElPageHeader } from 'element-plus';
import { RefreshCw } from '@lucide/vue';

const props = defineProps<{
  title: string;
  subtitle?: string;
  back?: RouteLocationRaw;
  refresh?: boolean;
  loading?: boolean;
  disabled?: boolean;
}>();
const emit = defineEmits<{ refresh: [] }>();
const router = useRouter();
const { t } = useI18n();
const goBack = () => { if (!props.disabled && props.back) void router.push(props.back) };
function keyboardBack(event: KeyboardEvent) {
  if (!(event.target instanceof Element) || !event.target.closest('.el-page-header__back') || !['Enter', ' '].includes(event.key)) return;
  event.preventDefault();
  event.stopPropagation();
  goBack();
}
</script>

<template>
  <header class="app-page-header" :class="{ 'without-back': !back }">
    <ElPageHeader :title="t('Go to parent page')" @back="goBack" @keydown="keyboardBack">
      <template #title><span aria-hidden="true" /></template>
      <template #content><h1>{{ title }}</h1></template>
      <template v-if="refresh || $slots.actions || $slots.beforeRefresh" #extra>
        <div class="app-page-actions">
          <slot name="beforeRefresh" />
          <ElButton v-if="refresh" text :icon="RefreshCw" :loading="loading" :disabled="disabled" :title="t('Refresh')" :aria-label="t('Refresh')" @click="emit('refresh')" />
          <slot name="actions" />
        </div>
      </template>
    </ElPageHeader>
    <p v-if="subtitle" class="subline">{{ subtitle }}</p>
  </header>
</template>

<style scoped>
.app-page-header { padding-bottom: 24px; }
.without-back :deep(.el-page-header__back), .without-back :deep(.el-divider--vertical) { display: none; }
.app-page-header h1 { margin: 0; font-size: 20px; line-height: 1.4; overflow-wrap: anywhere; }
.app-page-header .subline { margin: 8px 0 0; }
.app-page-header :deep(.el-page-header__left) { min-width: 0; margin-right: 12px; }
.app-page-header :deep(.el-page-header__content) { min-width: 0; }
.app-page-header :deep(.el-page-header__back) { flex-shrink: 0; min-height: 36px; }
.app-page-header :deep(.el-page-header__icon) { margin-right: 0; }
.app-page-header :deep(.el-page-header__extra) { flex-shrink: 0; }
.app-page-actions { display: flex; align-items: center; gap: 4px; }
.app-page-actions :deep(.el-button) { width: 36px; height: 36px; padding: 0; margin: 0; }
.app-page-actions :deep(svg) { width: 16px; height: 16px; }
@media (max-width: 760px) {
  .app-page-header :deep(.el-page-header__main) { flex-wrap: wrap; gap: 12px; }
  .app-page-header h1 { font-size: 18px; }
  .app-page-header :deep(.el-divider--vertical) { margin: 0 10px; }
  .app-page-header :deep(.el-page-header__left) { margin-right: 6px; }
  .app-page-actions :deep(.el-button) { width: 40px; height: 40px; }
}
@media (pointer: coarse) {
  .app-page-header :deep(.el-page-header__back), .app-page-actions :deep(.el-button) { min-width: 44px; min-height: 44px; }
}
</style>
