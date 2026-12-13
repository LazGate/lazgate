<script setup lang="ts">
import { ElButton, ElPopover } from 'element-plus';
import { QuestionFilled } from '@element-plus/icons-vue';
import { serviceText } from './serviceName';
import { uiText } from './uiText';
defineProps<{ label: string; text: string }>();
const triggers: ('hover' | 'focus' | 'click')[] = window.matchMedia?.('(hover: hover) and (pointer: fine)').matches ? ['hover', 'focus'] : ['click'];
</script>
<template>
  <ElPopover :trigger="triggers" placement="top" :width="300" :show-after="100" :content="serviceText(uiText(text))" :popper-style="{ maxWidth: 'calc(100vw - 32px)', whiteSpace: 'pre-line' }">
    <template #reference><ElButton link :icon="QuestionFilled" class="field-help" :aria-label="uiText('Help: {label}', { label: uiText(label) })" @click.stop /></template>
  </ElPopover>
</template>
