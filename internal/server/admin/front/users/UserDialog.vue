<script setup lang="ts">
import { message } from '@shared/uiText';

import { uiText } from '@shared/uiText';
import { ElAlert, ElButton, ElCheckbox, ElCheckboxGroup, ElDialog, ElEmpty, ElForm, ElFormItem, ElInput, ElSelect, ElOption, type FormInstance, type FormRules } from 'element-plus';
import { computed, inject, onMounted, onUnmounted, reactive, ref, toRefs, watch } from 'vue';
import { useI18n } from '@shared/i18n';
import { publicError } from '@shared/error';
import { slugify } from '@shared/slug';
import { isValidName } from '@shared/names';
import { adminContext } from '../context';
import { effectivePolicies, normalizePolicySelection, noPolicy, type PolicyChoice } from './policySelection';
import { canCreateOnNode, protocolForNode, protocolLabel, type Enrollment, type Node, type Summary } from '../models';

const props = defineProps<{ nodes: Node[]; summary?: Summary }>();
const emit = defineEmits<{ close: []; created: [result?: Enrollment] }>();
const session = inject(adminContext)!;
const { t } = useI18n();
const values = reactive({ displayName: '', username: '', name: props.summary ? `Connection-${props.summary.connections.length + 1}` : 'Default', selected: [] as string[], policyIDs: [noPolicy] });
const policies=ref<PolicyChoice[]>([]), policiesLoading=ref(true), policiesLoaded=ref(false);
const assigned=ref({allowed_node_ids:[] as string[],connection_limit:0,used_connections:0,creation_allowed:false,connection_groups: [] as { id: string; name: string }[]});
const policy = computed(()=>props.summary?{nodes:new Set(assigned.value.creation_allowed?assigned.value.allowed_node_ids:[]),limit:assigned.value.connection_limit}:effectivePolicies(policies.value,values.policyIDs));
const used = computed(()=>props.summary?assigned.value.used_connections+completed.value.filter(id => !retryable.value.has(id)).length:0);
const limit = computed(()=>policy.value.limit===-1?-1:Math.max(0,policy.value.limit-used.value));
function choosePolicies(next:string[]){values.policyIDs=normalizePolicySelection(next,values.policyIDs)}
const { displayName, username, name, selected } = toRefs(values);
const edited = ref(false), completed = ref<string[]>([]), pending = ref(false), error = ref('');
const retryable = computed(() => new Set((props.summary?.connections || []).filter(({ connection }) =>
  connection.name === name.value.trim() && connection.desired_status === 'active' && connection.pending
).map(({ connection }) => connection.node_id)));
const newCount = (ids: string[]) => ids.filter(id => !retryable.value.has(id)).length;
const form = ref<FormInstance>();
const nameRule = { validator: (_rule: unknown, value: string, done: (error?: Error) => void) => done(isValidName(value) ? undefined : new Error(t("Use only Latin letters, digits, hyphen (-), dot (.) and underscore (_)."))), trigger: ['blur', 'change'] };
const rules = computed<FormRules>(() => ({
  displayName: [{ required: !props.summary, whitespace: true, message: t("Enter {field}", { field: t(message("Name", "user")) }), trigger: ['blur', 'change'] }],
  username: [{ required: !props.summary, whitespace: true, message: t("Enter {field}", { field: t("User login") }), trigger: ['blur', 'change'] }, nameRule],
  name: !props.summary && !selected.value.length ? [] : [{ required: true, whitespace: true, message: t("Enter {field}", { field: t("Connection") }), trigger: ['blur', 'change'] }, nameRule],
  selected: [{ validator: (_rule:unknown,value:string[],done:(error?:Error)=>void)=>done(props.summary&&!value.length?new Error(t("Select at least one server")):limit.value!==-1&&newCount(value)>limit.value?new Error(uiText("The total connection limit has been exceeded")):undefined), trigger:'change' }],
}));
const available = computed(() => props.nodes.filter(node => {
  if (!policy.value.nodes.has(node.id) || completed.value.includes(node.id)) return false;
  if (retryable.value.has(node.id)) return ['active', 'maintenance'].includes(node.status) && Boolean(protocolForNode(node));
  return canCreateOnNode(node, props.summary?.connections || [], name.value);
}));
watch([() => available.value.map(node => node.id), limit, () => name.value.trim()], ([ids, , currentName], previous) => {
  const before = previous?.[0] || [];
  const next = new Set(selected.value.filter(id => ids.includes(id)));
  if (props.summary) {
    for (const id of ids) {
      if (!before.includes(id) || (currentName !== previous?.[2] && retryable.value.has(id))) next.add(id);
    }
  }
    if (limit.value === -1) { selected.value = [...next]; return }
  let remaining = limit.value;
  selected.value = [...next].filter(id => {
    if (retryable.value.has(id)) return true;
    if (remaining === 0) return false;
    remaining--;
    return true;
  });
}, { immediate: true });
watch(displayName, value => { if (!edited.value) username.value = slugify(value) });
const controller = new AbortController();
onMounted(async()=>{try{if(props.summary){assigned.value=await session.json(`/users/${encodeURIComponent(props.summary.user.id)}/connection-policy`,{signal:controller.signal})}else{policies.value=(await session.json<{items:typeof policies.value}>('/access-policies/choices',{signal:controller.signal})).items}policiesLoaded.value=true}catch(e){error.value=publicError(e,t)}finally{policiesLoading.value=false}});
onUnmounted(() => controller.abort());

const chosenGroup = computed(() => assigned.value.connection_groups.find(group => group.name === name.value.trim()));

async function submit() {
  if (pending.value || !policiesLoaded.value) return;
  if (!await form.value?.validate().catch(() => false)) return;
  if (pending.value) return;
  const ids = selected.value.filter(id => available.value.some(node => node.id === id));
  if (props.summary && !ids.length) { error.value = t("Select at least one server"); return }
  pending.value = true; error.value = '';
  try {
    if (!props.summary) {
      const result = await session.json<Enrollment>('/enrollments', { method: 'POST', signal: controller.signal, body: { display_name: displayName.value.trim(), username: username.value.trim(), connection_name: ids.length ? name.value.trim() : '', node_ids: ids, policy_ids: values.policyIDs.filter(id=>id!==noPolicy) } });
      if (!controller.signal.aborted) emit('created', result);
    } else {
      const failures: string[] = [];
      for (const id of ids) {
        const node = available.value.find(node => node.id === id);
        if (!node) continue;
        try {
          await session.json('/connections/provision', { method: 'POST', signal: controller.signal, body: { group_id: chosenGroup.value?.id, user_id: props.summary.user.id, node_id: id, name: name.value.trim(), protocol: protocolForNode(node) } });
          completed.value.push(id);
        } catch (reason) {
          if (controller.signal.aborted) return;
          failures.push(`${node.name}: ${publicError(reason, t)}`);
        }
      }
      if (failures.length) { error.value = failures.join('\n'); emit('created') }
      else { emit('created'); emit('close') }
    }
  } catch (reason) {
    if (!controller.signal.aborted) error.value = publicError(reason, t);
  } finally { pending.value = false }
}
</script>
<template>
  <ElDialog :model-value="true" :close-on-click-modal="false" destroy-on-close class="user-dialog" :title="summary ? t('Add connection') : t('Add user')" :show-close="!pending" :close-on-press-escape="!pending" @close="emit('close')">
    <ElAlert v-if="error" :title="uiText(error)" type="error" :closable="false" show-icon class="form-error" />
    <ElForm ref="form" :model="values" :rules="rules" :disabled="pending" label-position="top" :aria-busy="pending" @submit.prevent="submit">
      <div class="user-form-grid">
        <template v-if="!summary">
          <ElFormItem :label="t(message('Name', 'user'))" prop="displayName" class="full-width"><ElInput v-model="displayName" name="display_name" autofocus autocomplete="off" /></ElFormItem>
          <ElFormItem :label="t('User login')" prop="username" class="full-width"><ElInput v-model="username" name="username" autocomplete="off" @input="edited = true" /></ElFormItem>
        </template>
        <ElFormItem :label="uiText('Connection name')" prop="name" class="full-width"><ElSelect v-model="name" class="connection-name-select" filterable allow-create default-first-option :reserve-keyword="false" :disabled="(!summary && !selected.length) || completed.length > 0">
          <ElOption v-for="group in assigned.connection_groups" :key="group.id" :value="group.name" :label="group.name" />
        </ElSelect></ElFormItem>
        <ElFormItem v-if="!summary" :label="uiText('Access policies')" class="full-width"><ElSelect :model-value="values.policyIDs" @update:model-value="choosePolicies" multiple filterable :disabled="policiesLoading" :loading="policiesLoading"><ElOption :value="noPolicy" :label="uiText('No policies')"/><ElOption v-for="p in policies" :key="p.id" :value="p.id" :label="p.name" /></ElSelect></ElFormItem>
        <ElFormItem :label="t('Servers')" prop="selected" class="full-width">
          <ElCheckboxGroup v-if="available.length" v-model="selected" class="node-option-list"><ElCheckbox v-for="node in available" :key="node.id" :value="node.id" :disabled="!selected.includes(node.id) && !retryable.has(node.id) && limit !== -1 && newCount(selected) >= limit">{{ node.name }} <small>{{ protocolLabel(protocolForNode(node)) }}</small></ElCheckbox></ElCheckboxGroup>
          <ElEmpty v-else :description="t('No available servers for this connection.')" :image-size="48" />
          <p class="helper">{{ uiText("Selected connections: {selected}. Total limit: {limit}.", { selected: selected.length, limit: policy.limit === -1 ? uiText("unlimited") : policy.limit }) }}<span v-if="summary"> {{ uiText("Already created: {used}. Can add: {limit}.", { used, limit: limit === -1 ? uiText("unlimited") : limit }) }}</span><span v-else-if="!selected.length"> {{ uiText("The user will be created without connections.") }}</span></p>
        </ElFormItem>
      </div>
      <p v-if="completed.length" class="helper">{{ t("Connections already created: {count}", { count: completed.length }) }}</p>
      <div class="modal-actions"><ElButton :disabled="pending" @click="emit('close')">{{ t("Cancel") }}</ElButton><ElButton native-type="submit" type="primary" :loading="pending" :disabled="(!!summary&&(!available.length || (limit === 0 && !available.some(node => retryable.has(node.id)))))||!policiesLoaded">{{ summary ? t("Add connection") : t("Create") }}</ElButton></div>
    </ElForm>
  </ElDialog>
</template>
