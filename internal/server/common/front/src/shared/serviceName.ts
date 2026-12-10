import { computed, ref } from 'vue';

import { uiText } from './uiText';

const currentName = ref(document.body.dataset.appName?.trim() || '');
export const serviceName = computed(() => currentName.value && currentName.value !== 'LazGate' ? currentName.value : uiText('Panel'));

export function setServiceName(value: string) {
  currentName.value = value.trim();
  document.body.dataset.appName = currentName.value;
}

export function serviceText(template: string): string {
  return template.replaceAll('{serviceName}', () => serviceName.value);
}
