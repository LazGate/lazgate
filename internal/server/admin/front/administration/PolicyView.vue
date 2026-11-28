<script setup lang="ts">
import { uiText } from '@shared/uiText';
import { inject, onMounted, onUnmounted, ref } from "vue";
import {
  ElAlert,
  ElDialog,
  ElDescriptions,
  ElDescriptionsItem,
  ElSkeleton,
} from "element-plus";
import { useI18n } from '@shared/i18n';
import { adminContext } from "../context";
import { publicError } from "@shared/error";
const props = defineProps<{ id: string }>();
const emit = defineEmits<{ close: [] }>();
const session = inject(adminContext)!;
const { t } = useI18n();
const policy = ref<{
    name: string;
    all_nodes: boolean;
    connection_limit: number;
    nodes: { id: string; name: string }[];
  }>(),
  error = ref("");
const controller = new AbortController();
onMounted(async () => {
  try {
    policy.value = await session.json(
      `/access-policies/${encodeURIComponent(props.id)}`,
      { signal: controller.signal },
    );
  } catch (e) {
    if (!controller.signal.aborted) error.value = publicError(e, t);
  }
});
onUnmounted(() => controller.abort());
</script>
<template>
  <ElDialog
    :model-value="true"
    :title="policy?.name || uiText('Access policy')"
    class="application-dialog"
    @close="emit('close')"
  >
    <ElAlert v-if="error" :title="uiText(error)" type="error" :closable="false" />
    <ElSkeleton v-else-if="!policy" :rows="3" animated />
    <template v-else
      ><ElDescriptions :column="1">
        <ElDescriptionsItem :label="uiText('Connection limit')">{{
          policy.connection_limit === -1
            ? uiText("Unlimited")
            : policy.connection_limit
        }}</ElDescriptionsItem>
        <ElDescriptionsItem :label="uiText('Available servers')"
          ><span v-if="policy.all_nodes">{{ uiText('All current and future servers') }}</span>
          <template v-else><div v-for="node in policy.nodes" :key="node.id">
            {{ node.name }}
          </div>
          <span v-if="!policy.nodes.length"
            >{{ uiText("No allowed servers") }}</span
          ></template></ElDescriptionsItem
        >
      </ElDescriptions></template
    >
  </ElDialog>
</template>
