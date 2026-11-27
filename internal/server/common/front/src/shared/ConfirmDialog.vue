<script setup lang="ts">
import { ElAlert, ElButton, ElDialog } from 'element-plus';
import { ref } from 'vue';
import { useI18n } from '@shared/i18n';
import { publicError } from './error';
const props = defineProps<{ title: string; message?: string; confirm: string; action: () => Promise<void>; formatError?: (error: unknown) => string }>();
const emit = defineEmits<{ close: [] }>();
const pending = ref(false), error = ref('');
const { t } = useI18n();
async function submit() {
  if (pending.value) return;
  pending.value = true; error.value = '';
  try { await props.action(); emit('close') }
  catch (reason) { error.value = props.formatError ? props.formatError(reason) : publicError(reason, t) }
  finally { pending.value = false }
}
</script>
<template>
  <ElDialog :model-value="true" :close-on-click-modal="false" destroy-on-close class="application-dialog" :title="title" :show-close="!(pending)" :close-on-press-escape="!(pending)" @close="emit('close')">
    <form class="modal-form" @submit.prevent="submit">
      <p v-if="message">{{ message }}</p>
      <slot />
      <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon />
      <div class="modal-actions"><ElButton :disabled="pending" @click="emit('close')">{{ t("Cancel") }}</ElButton><ElButton native-type="submit" :loading="pending" autofocus>{{ confirm }}</ElButton></div>
    </form>
  </ElDialog>
</template>
