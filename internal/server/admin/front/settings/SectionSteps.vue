<script setup lang="ts">
import { uiText } from '@shared/uiText';
import { computed, ref, watch } from 'vue';
import { ElButton, ElStep, ElSteps } from 'element-plus';
import type { Section } from './model';

const props = defineProps<{ sections: Section[]; active: string; errors: ReadonlyMap<string, string | undefined>; disabled?: boolean }>();
const emit = defineEmits<{ select: [id: string] }>();
const navigation = ref<HTMLElement>();
const index = computed(() => props.sections.findIndex(section => section.id === props.active));
const valid = (id: string) => !props.errors.get(id);
watch([() => props.active, navigation], () => {
  const container = navigation.value;
  const current = container?.querySelector<HTMLElement>('[aria-current="step"]');
  if (container && current) container.scrollLeft += current.getBoundingClientRect().left - container.getBoundingClientRect().left - (container.clientWidth - current.offsetWidth) / 2;
}, { flush: 'post' });
</script>

<template>
  <nav ref="navigation" class="install-section-navigation" :aria-label="uiText('Settings sections')">
    <ElSteps :active="index">
      <ElStep v-for="(section, i) in sections" :key="section.id" :status="valid(section.id) ? 'success' : 'error'"
        :class="{ 'section-link-valid': valid(section.id) && sections[i + 1] && valid(sections[i + 1]!.id) }">
        <template #title>
          <ElButton link :aria-current="section.id === active ? 'step' : undefined" :disabled="disabled" @click="emit('select', section.id)">{{ uiText(section.title) }}</ElButton>
        </template>
      </ElStep>
    </ElSteps>
  </nav>
</template>
