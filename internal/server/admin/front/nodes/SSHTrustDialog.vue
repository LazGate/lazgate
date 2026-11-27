<script setup lang="ts">
import { inject, onBeforeUnmount, ref } from 'vue';
import { ElAlert, ElButton, ElDescriptions, ElDescriptionsItem, ElDialog } from 'element-plus';
import { useI18n } from '@shared/i18n';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { adminContext } from '../context';

type Target = { host: string; port: number } | { node_id: string };
type KeyInfo = { host: string; port: number; key: string; expected_key: string; fingerprint: string; previous_fingerprint: string; trusted: boolean };
const session = inject(adminContext)!;
const { t } = useI18n();
const info = ref<KeyInfo>(), pending = ref(false), error = ref('');
const controller = new AbortController();
let finish: ((trusted: boolean) => void) | undefined;
let target: Target;
async function ensure(value: Target, showTrusted = false): Promise<boolean> {
  target = value;
  const result = await session.json<KeyInfo>('/nodes/ssh-key', { method: 'POST', body: value, signal: controller.signal });
  if (result.trusted && !showTrusted) return true;
  error.value = ''; info.value = result;
  return new Promise(resolve => { finish = resolve });
}
function close(trusted = false) { info.value = undefined; finish?.(trusted); finish = undefined }
async function accept() {
  if (pending.value || !info.value) return;
  if (info.value.trusted) { close(true); return }
  pending.value = true; error.value = '';
  try {
    await session.json('/nodes/ssh-key/confirm', { method: 'POST', body: { ...target, key: info.value.key, expected_key: info.value.expected_key }, signal: controller.signal });
    close(true);
  } catch (cause) { error.value = publicError(cause, t) }
  finally { pending.value = false }
}
onBeforeUnmount(() => { controller.abort(); close() });
defineExpose({ ensure });
</script>

<template>
  <ElDialog :model-value="!!info" class="application-dialog" :title="uiText(info?.trusted ? 'Trusted server SSH key' : info?.expected_key ? 'The server SSH key has changed' : 'Confirm the server SSH key')" :close-on-click-modal="false" :close-on-press-escape="!pending" :show-close="!pending" @close="close()">
    <template v-if="info">
      <ElAlert v-if="!info.trusted" :type="info.expected_key ? 'error' : 'warning'" :closable="false" show-icon :title="uiText(info.expected_key ? 'The key may have changed after an OS reinstall. This address may also belong to a different server or an attacker. Only trust the new key after verifying it.' : 'This is the first connection. Check the address and compare the fingerprint with the key shown in the server console. Without this check, server impersonation cannot be ruled out.')" />
      <ElDescriptions :column="1" direction="vertical" class="ssh-key-details">
        <ElDescriptionsItem :label="uiText('Server address')">{{ info.host }}:{{ info.port }}</ElDescriptionsItem>
        <ElDescriptionsItem v-if="info.previous_fingerprint && !info.trusted" :label="uiText('Previous fingerprint')"><code>{{ info.previous_fingerprint }}</code></ElDescriptionsItem>
        <ElDescriptionsItem :label="uiText('SSH key fingerprint')"><code>{{ info.fingerprint }}</code></ElDescriptionsItem>
      </ElDescriptions>
      <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon />
      <div class="modal-actions">
        <ElButton :disabled="pending" @click="close()">{{ uiText("Cancel") }}</ElButton>
        <ElButton :loading="pending" :type="info.expected_key && !info.trusted ? 'danger' : 'primary'" @click="accept">{{ uiText(info.trusted ? "Close" : info.expected_key ? "Trust the new key and continue" : "Trust and continue") }}</ElButton>
      </div>
    </template>
  </ElDialog>
</template>

<style scoped>
.ssh-key-details { margin: 16px 0; }
.ssh-key-details code { overflow-wrap: anywhere; }
</style>
