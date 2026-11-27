<script setup lang="ts">
import { uiText } from '@shared/uiText';
import { inject, onMounted, onUnmounted, ref } from "vue";
import {
  ElAlert,
  ElButton,
  ElDialog,
  ElForm,
  ElFormItem,
  ElSelect,
  ElOption,
} from "element-plus";
import { useI18n } from '@shared/i18n';
import { adminContext } from "../context";
import { publicError } from "@shared/error";
const props = defineProps<{ userID: string; selected: string[] }>();
const emit = defineEmits<{ close: []; saved: [] }>();
const session = inject(adminContext)!;
const { t } = useI18n();
const ids = ref([...props.selected]),
  choices = ref<{ id: string; name: string }[]>([]),
  loading = ref(true),
  loaded = ref(false),
  saving = ref(false),
  error = ref("");
const controller = new AbortController();
onMounted(async () => {
  try {
    choices.value = (
      await session.json<{ items: typeof choices.value }>(
        "/access-policies/choices",
        { signal: controller.signal },
      )
    ).items;
    loaded.value = true;
  } catch (e) {
    error.value = publicError(e, t);
  } finally {
    loading.value = false;
  }
});
onUnmounted(() => controller.abort());
async function save() {
  if (!loaded.value || saving.value) return;
  saving.value = true;
  error.value = "";
  try {
    await session.json(`/users/${encodeURIComponent(props.userID)}/policies`, {
      method: "PUT",
      body: { policy_ids: ids.value },
      signal: controller.signal,
    });
    emit("saved");
    emit("close");
  } catch (e) {
    error.value = publicError(e, t);
  } finally {
    saving.value = false;
  }
}
</script>
<template>
  <ElDialog
    :model-value="true"
    :title="uiText('User access policies')"
    class="application-dialog"
    :close-on-click-modal="false"
    :show-close="!saving"
    :close-on-press-escape="!saving"
    @close="emit('close')"
  >
    <ElAlert
      v-if="error"
      :title="uiText(error)"
      type="error"
      :closable="false"
      class="form-error"
    />
    <ElForm
      label-position="top"
      :disabled="loading || saving"
      @submit.prevent="save"
      ><ElFormItem :label="uiText('Access policies')"
        ><ElSelect
          v-model="ids"
          multiple
          filterable
          clearable
          :loading="loading"
          ><ElOption
            v-for="p in choices"
            :key="p.id"
            :value="p.id"
            :label="p.name" /></ElSelect
      ></ElFormItem>
      <p v-if="!ids.length" class="helper"> {{ uiText("Without policies, the user cannot create new connections themselves. Existing connections will be preserved.") }} </p>
      <div class="modal-actions">
        <ElButton :disabled="saving" @click="emit('close')">{{ uiText("Cancel") }}</ElButton
        ><ElButton
          type="primary"
          native-type="submit"
          :loading="saving"
          :disabled="!loaded"
          >{{ uiText("Save") }}</ElButton
        >
      </div></ElForm
    >
  </ElDialog>
</template>
