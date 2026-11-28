<script setup lang="ts">
import { message } from '@shared/uiText';

import { uiText } from '@shared/uiText';
import { computed, inject, onMounted, onUnmounted, reactive, ref } from "vue";
import { useI18n } from '@shared/i18n';
import {
  ElAlert,
  ElButton,
  ElCheckbox,
  ElDialog,
  ElForm,
  ElFormItem,
  ElInput,
  ElInputNumber,
  ElMessageBox,
  ElOption,
  ElSelect,
  ElSkeleton,
  ElTableColumn,
  ElTooltip,
  type FormInstance,
} from "element-plus";
import { Plus, Pencil, Trash2 } from "@lucide/vue";
import PageHeader from "../PageHeader.vue";
import AppTable from "@shared/AppTable";
import { adminContext } from "../context";
import { publicError } from "@shared/error";
interface Policy {
  all_nodes: boolean;
  id: string;
  name: string;
  allowed_node_ids: string[];
  connection_limit: number;
  user_ids: string[];
}
interface Choice {
  id: string;
  name: string;
}
const session = inject(adminContext)!;
const { t } = useI18n();
const rows = ref<Policy[]>([]),
  nodes = ref<Choice[]>([]),
  users = ref<Choice[]>([]),
  loading = ref(false),
  saving = ref(false),
  loaded = ref(false),
  error = ref(""),
  dialogError = ref(""),
  editing = ref(false),
  unlimited = ref(false),
  search = ref("");
const form = ref<FormInstance>();
const draft = reactive<Policy>({
  id: "",
  name: "",
  all_nodes: false,
  allowed_node_ids: [],
  connection_limit: 3,
  user_ids: [],
});
const writable = computed(() => session.can("users:write"));
const shown = computed(() =>
  rows.value.filter((row) =>
    row.name.toLocaleLowerCase().includes(search.value.toLocaleLowerCase()),
  ),
);
const nodeNames = computed(
  () => new Map(nodes.value.map((n) => [n.id, n.name])),
);
const userNames = computed(
  () => new Map(users.value.map((u) => [u.id, u.name])),
);
const rules = computed(() => ({
  name: [
    { required: true, message: uiText("Enter a name"), trigger: "blur" },
    { max: 80, message: uiText("No more than 80 characters"), trigger: "blur" },
  ],
}));
let controller: AbortController | undefined;
const actions = new AbortController();
async function load() {
  controller?.abort();
  controller = new AbortController();
  const { signal } = controller;
  loading.value = true;
  error.value = "";
  try {
    const [policies, options] = await Promise.all([
      session.json<{ items: Policy[] }>("/access-policies", { signal }),
      session.json<{ nodes: Choice[]; users: Choice[] }>(
        "/access-policies/options",
        { signal },
      ),
    ]);
    if (!signal.aborted) {
      rows.value = policies.items;
      nodes.value = options.nodes;
      users.value = options.users;
      loaded.value = true;
    }
  } catch (e) {
    if (!signal.aborted) error.value = publicError(e, t);
  } finally {
    if (!signal.aborted) loading.value = false;
  }
}
function edit(policy?: Policy) {
  if (!writable.value) return;
  Object.assign(
    draft,
    policy
      ? {
          ...policy,
          all_nodes: !!policy.all_nodes,
          allowed_node_ids: [...policy.allowed_node_ids],
          user_ids: [...policy.user_ids],
        }
      : {
          id: "",
          name: "",
          all_nodes: false,
  allowed_node_ids: [],
          connection_limit: 3,
          user_ids: [],
        },
  );
  unlimited.value = draft.connection_limit === -1;
  if (unlimited.value) draft.connection_limit = 3;
  dialogError.value = "";
  editing.value = true;
}
async function save() {
  if (
    !writable.value ||
    saving.value ||
    !(await form.value?.validate().catch(() => false))
  )
    return;
  const limit = unlimited.value ? -1 : draft.connection_limit;
  if (!Number.isInteger(limit) || limit < -1 || limit > 10000) {
    dialogError.value = "The limit must be an integer from 0 to 10000";
    return;
  }
  saving.value = true;
  dialogError.value = "";
  try {
    await session.json(
      `/access-policies${draft.id ? "/" + encodeURIComponent(draft.id) : ""}`,
      {
        method: draft.id ? "PUT" : "POST",
        body: {
          name: draft.name,
          all_nodes: draft.all_nodes,
          allowed_node_ids: draft.all_nodes ? [] : draft.allowed_node_ids,
          connection_limit: limit,
          user_ids: draft.user_ids,
        },
        signal: actions.signal,
      },
    );
    editing.value = false;
    session.notify(uiText("Policy saved"));
    await load();
  } catch (e) {
    dialogError.value = publicError(e, t);
  } finally {
    saving.value = false;
  }
}
async function remove(policy: Policy) {
  try {
    await ElMessageBox.confirm(
      uiText("Policy \"{name}\" will be deleted and will no longer allow new connections. Existing connections will be preserved.", { name: policy.name }),
      uiText("Delete policy?"),
      {
        confirmButtonText: uiText("Delete"),
        cancelButtonText: uiText("Cancel"),
        type: "warning",
      },
    );
  } catch {
    return;
  }
  saving.value = true;
  error.value = "";
  try {
    await session.json(`/access-policies/${encodeURIComponent(policy.id)}`, {
      method: "DELETE",
      signal: actions.signal,
    });
    await load();
  } catch (e) {
    error.value = publicError(e, t);
  } finally {
    saving.value = false;
  }
}
onMounted(load);
onUnmounted(() => {
  controller?.abort();
  actions.abort();
});
</script>
<template>
  <PageHeader
    back="/administration"
    :title="uiText('Access policies')"
    refresh
    :loading="loading"
    :disabled="saving"
    @refresh="load"
  />
  <ElAlert
    :title="uiText('Self-service connections')"
    type="info"
    :closable="false"
    class="form-error"
    >{{ uiText("Policies define the available servers and connection limit in the user portal. Servers from multiple policies are combined, and the highest limit applies. Without policies, users cannot create connections. Changes do not block existing connections.") }}</ElAlert
  >
  <div class="table-toolbar">
    <ElInput
      v-model="search"
      :placeholder="uiText('Search policies')"
      clearable
      class="table-search"
    /><ElButton
      v-if="writable"
      :icon="Plus"
      :disabled="loading || saving"
      @click="edit()"
      >{{ uiText("Add policy") }}</ElButton
    >
  </div>
  <ElAlert
    v-if="error"
    :title="uiText(error)"
    type="error"
    :closable="false"
    show-icon
    class="form-error"
  />
  <ElSkeleton v-if="loading && !loaded" :rows="5" animated />
  <AppTable v-else :data="shown" row-key="id">
    <ElTableColumn prop="name" :label="uiText(message('Name', 'resource'))" min-width="180" />
    <ElTableColumn :label="uiText('Servers')" min-width="200"
      ><template #default="{ row }">{{
        row.all_nodes ? uiText('All current and future servers') : row.allowed_node_ids
          .map((id: string) => nodeNames.get(id) || uiText("Deleted server"))
          .join(", ") || uiText("No allowed servers")
      }}</template></ElTableColumn
    >
    <ElTableColumn :label="uiText('Connection limit')" min-width="165"
      ><template #default="{ row }">{{
        row.connection_limit === -1 ? uiText("Unlimited") : row.connection_limit
      }}</template></ElTableColumn
    >
    <ElTableColumn :label="uiText('Users')" min-width="180"
      ><template #default="{ row }"
        >{{
          row.user_ids
            .slice(0, 3)
            .map((id: string) => userNames.get(id) || uiText("Deleted user"))
            .join(", ") || uiText(message("Not assigned", "policy"))
        }}<span v-if="row.user_ids.length > 3">
          … ({{ row.user_ids.length }})</span
        ></template
      ></ElTableColumn
    >
    <ElTableColumn v-if="writable" :label="uiText('Actions')" width="110"
      ><template #default="{ row }"
        ><div class="inline-actions">
          <ElTooltip :content="uiText('Edit')"
            ><ElButton
              :icon="Pencil"
              :aria-label="uiText('Edit')"
              :disabled="saving"
              @click="edit(row as Policy)" /></ElTooltip
          ><ElTooltip :content="uiText('Delete')"
            ><ElButton
              :icon="Trash2"
              :aria-label="uiText('Delete')"
              :disabled="saving"
              @click="remove(row as Policy)"
          /></ElTooltip></div></template
    ></ElTableColumn>
  </AppTable>
  <ElDialog
    v-model="editing"
    :title="draft.id ? uiText('Edit policy') : uiText('New policy')"
    destroy-on-close
    :close-on-click-modal="false"
    :close-on-press-escape="!saving"
    :show-close="!saving"
    class="application-dialog"
  >
    <ElForm
      ref="form"
      :model="draft"
      :rules="rules"
      label-position="top"
      :disabled="saving"
      @submit.prevent="save"
    >
      <ElAlert
        v-if="dialogError"
        :title="uiText(dialogError)"
        type="error"
        :closable="false"
        show-icon
        class="form-error"
      />
      <ElFormItem :label="uiText(message('Name', 'resource'))" prop="name"
        ><ElInput v-model="draft.name" maxlength="80"
      /></ElFormItem>
      <ElFormItem><ElCheckbox v-model="draft.all_nodes">{{ uiText('All current and future servers') }}</ElCheckbox></ElFormItem>
      <ElFormItem v-if="!draft.all_nodes" :label="uiText('Available servers')"
        ><ElSelect
          v-model="draft.allowed_node_ids"
          multiple
          filterable
          clearable
          ><ElOption
            v-for="node in nodes"
            :key="node.id"
            :value="node.id"
            :label="node.name" /></ElSelect
      ></ElFormItem>
      <ElFormItem :label="uiText('Connection limit')"
        ><div class="policy-limit">
          <ElInputNumber
            v-if="!unlimited"
            v-model="draft.connection_limit"
            :min="0"
            :max="10000"
            :precision="0"
            controls-position="right"
          /><ElCheckbox v-model="unlimited">{{ uiText("Unlimited") }}</ElCheckbox>
        </div></ElFormItem
      >
      <p class="helper"> {{ uiText("0 prevents new connections from being created. The limit includes all of the user's non-deleted connections, including blocked connections.") }} </p>
      <ElFormItem :label="uiText('Users')"
        ><ElSelect
          v-model="draft.user_ids"
          multiple
          filterable
          clearable
          collapse-tags
          collapse-tags-tooltip
          :max-collapse-tags="5"
          ><ElOption
            v-for="user in users"
            :key="user.id"
            :value="user.id"
            :label="user.name" /></ElSelect
      ></ElFormItem>
      <div class="modal-actions">
        <ElButton :disabled="saving" @click="editing = false">{{ uiText("Cancel") }}</ElButton
        ><ElButton type="primary" native-type="submit" :loading="saving"
          >{{ uiText("Save") }}</ElButton
        >
      </div>
    </ElForm>
  </ElDialog>
</template>
<style scoped>
.policy-limit {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
}
.table-toolbar {
  flex-wrap: wrap;
}
</style>
