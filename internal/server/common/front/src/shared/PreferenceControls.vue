<script setup lang="ts">
import { languages } from './languages';
import { message } from '@shared/uiText';

import { ref } from 'vue';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElOption, ElSelect } from 'element-plus';
import type { LanguagePreference, ThemePreference, UserPreferences } from './preferences';
import { publicError } from './error';
const props = defineProps<{ preferences: UserPreferences; save: (value: UserPreferences) => Promise<void>; menu?: boolean }>();
const { t } = useI18n();
const busy = ref(false), error = ref('');
async function update(key: 'language' | 'theme', value: LanguagePreference | ThemePreference) {
  busy.value = true; error.value = '';
  try { await props.save({ ...props.preferences, [key]: value }) }
  catch (reason) { error.value = publicError(reason, t) }
  finally { busy.value = false }
}
</script>
<template>
  <component :is="menu ? 'li' : 'div'" class="preference-controls" :class="{ 'preference-controls-menu': menu }" @click.stop @keydown.stop>
    <label><span>{{ t("Language") }}</span><ElSelect :model-value="preferences.language" :teleported="!menu" :disabled="busy" :aria-label="t('Language')" @update:model-value="value => update('language', value)">
      <ElOption v-for="(language, code) in languages" :key="code" :label="language.name" :value="code" /><ElOption :label="t(message('System', 'language'))" value="system" />
    </ElSelect></label>
    <label><span>{{ t("Appearance") }}</span><ElSelect :model-value="preferences.theme" :teleported="!menu" :disabled="busy" :aria-label="t('Appearance')" @update:model-value="value => update('theme', value)">
      <ElOption :label="t('Light')" value="light" /><ElOption :label="t('Dark')" value="dark" /><ElOption :label="t(message('System', 'appearance'))" value="system" />
    </ElSelect></label>
    <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon />
  </component>
</template>
<style scoped>
.preference-controls { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 12px; max-width: 100%; }
.preference-controls label { display: flex; align-items: center; gap: 8px; font-size: 13px; color: var(--el-text-color-regular); }
.preference-controls .el-select { width: 140px; }
.preference-controls-menu { display: grid; padding: 8px 16px; }
.preference-controls-menu label { display: grid; grid-template-columns: minmax(95px, 1fr) 140px; }
.preference-controls-menu label > span { white-space: nowrap; }
@media (max-width: 480px) {
  .preference-controls:not(.preference-controls-menu) label { flex-direction: column; align-items: flex-start; gap: 4px; }
  .preference-controls:not(.preference-controls-menu) .el-select { width: 128px; }
}
</style>
