import { readonly, ref } from 'vue';

const currentName = ref(document.body.dataset.appName?.trim() || 'LazGate');
export const serviceName = readonly(currentName);

export function setServiceName(value: string) {
  currentName.value = value.trim() || 'LazGate';
  document.body.dataset.appName = currentName.value;
}

export function serviceText(template: string): string {
  return template.replaceAll('{serviceName}', () => currentName.value);
}
