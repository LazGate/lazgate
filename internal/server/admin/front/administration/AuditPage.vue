<script setup lang="ts">
import { uiText } from '@shared/uiText';
import { computed, inject, onMounted, onUnmounted, reactive, ref } from "vue";
import { useI18n } from '@shared/i18n';
import {
  ElAlert,
  ElButton,
  ElDatePicker,
  ElDescriptions,
  ElDescriptionsItem,
  ElDrawer,
  ElForm,
  ElFormItem,
  ElInput,
  ElOption,
  ElSelect,
  ElTableColumn,
} from "element-plus";
import { ArrowLeft, ArrowRight, Search, RotateCcw } from "@lucide/vue";
import { adminContext } from "../context";
import PageHeader from "../PageHeader.vue";
import AppTable from "@shared/AppTable";
import { formatDateTime } from "@shared/datetime";
import { publicError } from "@shared/error";
import {
  auditActions,
  auditEntities,
  auditActionLabel,
  auditEntityLabel,
  auditDetails,
  auditEntityURL,
} from "./auditModel";
interface Entry {
  id: string;
  actor: string;
  action: string;
  entity_type: string;
  entity_id: string;
  details?: string;
  created_at: string;
}
type Cursor = { before_time: string; before_id: string };
const session = inject(adminContext)!;
const { t, locale } = useI18n();
const rows = ref<Entry[]>([]),
  loading = ref(false),
  error = ref(""),
  selected = ref<Entry>(),
  next = ref<Cursor>(),
  history = ref<(Cursor | undefined)[]>([undefined]);
const filters = reactive({
  actor: "",
  action: "",
  entity_type: "",
  entity_id: "",
});
const dates = ref<[Date, Date] | null>(null);
let applied = new URLSearchParams();
const actions = computed(() =>
  [
    ...new Set([
      ...Object.keys(auditActions),
      ...rows.value.map((row) => row.action),
    ]),
  ].sort(),
);
let controller: AbortController | undefined;
let detailController: AbortController | undefined;
const detailLoading = ref(false),
  detailError = ref("");
async function showEntry(row: Entry) {
  detailController?.abort();
  detailController = new AbortController();
  const { signal } = detailController;
  selected.value = row;
  detailLoading.value = true;
  detailError.value = "";
  try {
    const result = await session.json<{ item: Entry }>(
      `/audit-logs/${encodeURIComponent(row.id)}`,
      { signal },
    );
    if (!signal.aborted) selected.value = result.item;
  } catch (e) {
    if (!signal.aborted) detailError.value = publicError(e, t);
  } finally {
    if (!signal.aborted) detailLoading.value = false;
  }
}
function closeEntry() {
  detailController?.abort();
  selected.value = undefined;
}
async function load() {
  controller?.abort();
  controller = new AbortController();
  const { signal } = controller;
  loading.value = true;
  error.value = "";
  const params = new URLSearchParams(applied);
  const cursor = history.value.at(-1);
  if (cursor) {
    params.set("before_time", cursor.before_time);
    params.set("before_id", cursor.before_id);
  }
  try {
    const data = await session.json<{
      items: Entry[];
      has_more: boolean;
      next?: Cursor;
    }>(`/audit-logs?${params}`, { signal });
    if (!signal.aborted) {
      rows.value = data.items;
      next.value = data.has_more ? data.next : undefined;
    }
  } catch (e) {
    if (!signal.aborted) error.value = publicError(e, t);
  } finally {
    if (!signal.aborted) loading.value = false;
  }
}
function apply() {
  applied = new URLSearchParams();
  for (const [key, value] of Object.entries(filters)) {
    if (value.trim()) applied.set(key, value.trim());
  }
  if (dates.value) {
    applied.set("from", dates.value[0].toISOString());
    applied.set("to", dates.value[1].toISOString());
  }
  history.value = [undefined];
  void load();
}
function reset() {
  Object.assign(filters, {
    actor: "",
    action: "",
    entity_type: "",
    entity_id: "",
  });
  dates.value = null;
  apply();
}
function move(forward: boolean) {
  if (forward && next.value) history.value.push(next.value);
  else if (!forward && history.value.length > 1) history.value.pop();
  void load();
}
onMounted(load);
onUnmounted(() => {
  controller?.abort();
  detailController?.abort();
});
</script>
<template>
  <PageHeader
    back="/administration"
    :title="uiText('Audit log')"
    refresh
    :loading="loading"
    @refresh="load"
  />
  <ElForm class="audit-filters" label-position="top" @submit.prevent="apply">
    <ElFormItem :label="uiText('Actor')"
      ><ElInput
        v-model="filters.actor"
        clearable
        :placeholder="uiText('Administrator login')"
    /></ElFormItem>
    <ElFormItem :label="uiText('Action')"
      ><ElSelect
        v-model="filters.action"
        filterable
        clearable
        allow-create
        default-first-option
        ><ElOption
          v-for="action in actions"
          :key="action"
          :label="auditActionLabel(action)"
          :value="action" /></ElSelect
    ></ElFormItem>
    <ElFormItem :label="uiText('Entity')"
      ><ElSelect
        v-model="filters.entity_type"
        clearable
        filterable
        allow-create
        default-first-option
        ><ElOption
          v-for="key in Object.keys(auditEntities)"
          :key="key"
          :value="key"
          :label="auditEntityLabel(key)" /></ElSelect
    ></ElFormItem>
    <ElFormItem :label="uiText('Entity ID')"
      ><ElInput v-model="filters.entity_id" clearable
    /></ElFormItem>
    <ElFormItem :label="uiText('Period')" class="audit-period"
      ><ElDatePicker
        v-model="dates"
        type="datetimerange"
        format="DD.MM.YY HH:mm"
        :start-placeholder="uiText('From')"
        :end-placeholder="uiText('To')"
    /></ElFormItem>
    <div class="audit-filter-actions">
      <ElButton :icon="Search" native-type="submit" :loading="loading"
        >{{ uiText("Search") }}</ElButton
      ><ElButton :icon="RotateCcw" :disabled="loading" @click="reset"
        >{{ uiText("Reset") }}</ElButton
      >
    </div>
  </ElForm>
  <ElAlert
    v-if="error"
    :title="uiText(error)"
    type="error"
    :closable="false"
    show-icon
    class="form-error"
  />
  <AppTable
    :data="rows"
    row-key="id"
    @row-click="(row: Entry) => showEntry(row)"
    class="audit-table"
  >
    <ElTableColumn :label="uiText('Time')" min-width="155"
      ><template #default="{ row }">{{
        formatDateTime(row.created_at, locale)
      }}</template></ElTableColumn
    >
    <ElTableColumn prop="actor" :label="uiText('Actor')" min-width="130" />
    <ElTableColumn :label="uiText('Action')" min-width="240"
      ><template #default="{ row }"
        ><ElButton link @click.stop="showEntry(row as Entry)">{{
          auditActionLabel(row.action)
        }}</ElButton></template
      ></ElTableColumn
    >
    <ElTableColumn :label="uiText('Entity')" min-width="150"
      ><template #default="{ row }">{{
        auditEntityLabel(row.entity_type)
      }}</template></ElTableColumn
    >
  </AppTable>
  <div class="audit-pagination">
    <ElButton
      :icon="ArrowLeft"
      :disabled="loading || history.length === 1"
      @click="move(false)"
      >{{ uiText("Back") }}</ElButton
    ><span class="helper">{{ history.length }}</span
    ><ElButton
      :icon="ArrowRight"
      :disabled="loading || !next"
      @click="move(true)"
      >{{ uiText("Next") }}</ElButton
    >
  </div>
  <ElDrawer
    :model-value="!!selected"
    :title="uiText('Audit event')"
    size="min(640px, 100vw)"
    @close="closeEntry"
  >
    <ElAlert
      v-if="detailError"
      :title="detailError"
      type="error"
      :closable="false"
      show-icon
    />
    <p v-if="detailLoading" role="status">{{ uiText("Loading…") }}</p>
    <template v-if="selected"
      ><ElDescriptions :column="1"
        ><ElDescriptionsItem :label="uiText('Time')">{{
          formatDateTime(selected.created_at, locale)
        }}</ElDescriptionsItem
        ><ElDescriptionsItem :label="uiText('Actor')">{{
          selected.actor
        }}</ElDescriptionsItem
        ><ElDescriptionsItem :label="uiText('Action')"
          >{{ auditActionLabel(selected.action)
          }}<span class="subline">{{
            selected.action
          }}</span></ElDescriptionsItem
        ><ElDescriptionsItem :label="uiText('Entity')"
          >{{ auditEntityLabel(selected.entity_type)
          }}<span class="subline mono">{{
            selected.entity_id
          }}</span></ElDescriptionsItem
        ></ElDescriptions
      >
      <RouterLink
        v-if="auditEntityURL(selected.entity_type, selected.entity_id)"
        :to="auditEntityURL(selected.entity_type, selected.entity_id)!"
        @click="selected = undefined"
        >{{ uiText("Open entity") }}</RouterLink
      >
      <pre v-if="selected.details" class="audit-details">{{
        auditDetails(selected.details)
      }}</pre>
      <p v-else-if="!detailLoading && !detailError" class="helper"> {{ uiText("No additional data") }} </p></template
    >
  </ElDrawer>
</template>
<style scoped>
.audit-filters {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 0 16px;
}
.audit-period {
  grid-column: span 2;
}
.audit-period :deep(.el-date-editor) {
  width: 100%;
  min-width: 0;
}
.audit-filter-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  grid-column: span 2;
}
.audit-pagination {
  display: flex;
  gap: 16px;
  align-items: center;
  justify-content: flex-end;
  margin-top: 20px;
}
.audit-details {
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  margin-top: 24px;
  font-size: 13px;
}
.audit-table :deep(.el-table__row) {
  cursor: pointer;
}
.audit-table :deep(.el-button) {
  white-space: normal;
  text-align: left;
  line-height: 1.5;
}
@media (max-width: 760px) {
  .audit-filters {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .audit-filter-actions {
    margin-bottom: 16px;
  }
}
</style>
