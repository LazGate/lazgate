<script setup lang="ts">
import { computed, inject } from 'vue';
import { useRoute } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElMenu, ElMenuItem } from 'element-plus';
import { adminContext } from './context';
import { uiText } from '@shared/uiText';

withDefaults(defineProps<{ mode?: 'horizontal' | 'vertical' }>(), { mode: 'horizontal' });
const emit = defineEmits<{ select: [path: string] }>();
const session = inject(adminContext)!;
const route = useRoute();
const { t } = useI18n();
const active = computed(() => {
  if (route.path.startsWith('/cascades')) return '/cascades';
  if (route.path.startsWith('/nodes/operations')) return '/nodes/operations';
  if (route.path.startsWith('/nodes')) return '/nodes';
  if (route.path.startsWith('/users') || route.path.startsWith('/user/')) return '/users';
  if (route.path === '/administration' || route.path.startsWith('/administration/')) return '/administration';
  return '/';
});
</script>

<template>
  <ElMenu :mode="mode" :default-active="active" :ellipsis="mode === 'horizontal'" @select="path => emit('select', path)">
    <ElMenuItem index="/">{{ t("Overview") }}</ElMenuItem>
    <ElMenuItem index="/users">{{ t("Users") }}</ElMenuItem>
    <ElMenuItem index="/nodes">{{ t("Servers") }}</ElMenuItem>
    <ElMenuItem index="/cascades">{{ uiText("Cascades") }}</ElMenuItem>
    <ElMenuItem index="/nodes/operations">{{ t("Journal") }}</ElMenuItem>
    <ElMenuItem v-if="session.privileged.value || session.can('audit:read')" index="/administration">{{ t("Administration") }}</ElMenuItem>
  </ElMenu>
</template>
