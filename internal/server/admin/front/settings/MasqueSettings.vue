<script setup lang="ts">
import { ElAlert, ElButton, ElFormItem, ElInputNumber, ElOption, ElSelect } from 'element-plus';
import { Delete, Plus } from '@element-plus/icons-vue';
import { uiText } from '@shared/uiText';
import SettingField from './SettingField.vue';
import { masqueSections } from './masque';
import type { SettingsModel } from './model';
defineProps<{ model: SettingsModel; active: string; errors: Record<string, string>; attempted?: boolean }>();
</script>
<template>
  <div class="settings-grid">
    <slot v-if="active === 'main'" name="main-endpoint" />
    <template v-for="field in masqueSections.find(section => section.id === active)?.fields" :key="field.path">
      <template v-if="field.path === 'endpoint_host' && $slots['main-endpoint']" />
      <ElFormItem v-else-if="field.path === 'settings.listeners'" :label="uiText('Ports')" required class="settings-field-wide" :error="attempted ? errors[field.path] : undefined">
        <div class="masque-listeners">
          <div v-for="(listener, index) in model.settings.listeners" :key="index" class="masque-listener">
            <ElSelect v-model="listener.transport" :aria-label="uiText('Protocol')"><ElOption value="http3" label="HTTP/3 (UDP)"/><ElOption value="http2" label="HTTP/2 (TCP)"/></ElSelect>
            <ElInputNumber v-model="listener.port" :min="1" :max="65535" :precision="0" controls-position="right" :aria-label="uiText('Port')"/>
            <ElButton :icon="Delete" :title="uiText('Delete')" :aria-label="uiText('Delete')" :disabled="model.settings.listeners.length === 1" @click="model.settings.listeners.splice(index, 1)" />
          </div>
          <ElButton :icon="Plus" :disabled="model.settings.listeners.length >= 16" @click="model.settings.listeners.push({transport:'http2',port:8443})">{{ uiText("Add") }}</ElButton>
        </div>
      </ElFormItem>
      <SettingField v-else :field="field" :model="model" :errors="errors" />
    </template>
  </div>
  <ElAlert v-if="active === 'main'" type="warning" :closable="false" :title="uiText('Allow TCP port 80 for certificate issuance and the selected VPN ports: UDP for HTTP/3, TCP for HTTP/2.')" />
  <ElAlert v-if="active === 'proxy' && (!model.settings.tcp.enabled || !model.settings.udp.enabled)" type="warning" :closable="false" :title="uiText('Apple Network Relay profiles require both TCP and UDP.')" />
</template>
<style scoped>
.masque-listeners { width: 100%; display: grid; gap: 12px; }
.masque-listener { display: grid; grid-template-columns: minmax(130px, 1fr) minmax(120px, 1fr) 32px; gap: 8px; }
.masque-listener .el-input-number { width: 100%; }
</style>
