<script setup lang="ts">
import { message } from '@shared/uiText';

import { uiText } from '@shared/uiText';
import { computed, inject, onMounted, onUnmounted, reactive, ref } from "vue";
import { onBeforeRouteLeave, useRoute } from "vue-router";
import { useI18n } from '@shared/i18n';
import {
  ElAlert,
  ElButton,
  ElCheckbox,
  ElDescriptions,
  ElDescriptionsItem,
  ElForm,
  ElFormItem,
  ElInput,
  ElInputNumber,
  ElMessageBox,
  ElSkeleton,
  ElTabs,
  ElTabPane,
  type FormInstance,
} from "element-plus";
import { Save, RotateCcw } from "@lucide/vue";
import { adminContext } from "../context";
import PageHeader from "../PageHeader.vue";
import FieldHelp from "@shared/FieldHelp.vue";
import { publicError } from "@shared/error";
import { serviceName, setServiceName } from "@shared/serviceName";
import MonitoringSettings from './MonitoringSettings.vue';
import DDNSSettings from './DDNSSettings.vue';

interface Settings {
  monitoring_countries: string[];
  monitoring_interval_minutes: number;
  name: string;
  blank_page_html: string;
  telemetry_retention_days: number;
  availability_retention_days: number;
  traffic_retention_days: number;
  telemetry_interval_seconds: number;
  heartbeat_interval_seconds: number;
}
const session = inject(adminContext)!;
const { t } = useI18n();
const route = useRoute();
const form = ref<FormInstance>(),
  loading = ref(true),
  saving = ref(false),
  error = ref(""),
  saved = ref(false),
  custom = ref(false),
  tab = ref(['monitoring','ddns'].includes(String(route.query.tab)) ? String(route.query.tab) : "general");
const ddnsPanel = ref<InstanceType<typeof DDNSSettings>>();
const ddnsBusy = ref(false);
function refresh() { if(tab.value==='ddns') void ddnsPanel.value?.load(); else void load(); }
const draft = reactive<Settings>({
  monitoring_countries: [],
  monitoring_interval_minutes: 30,
  name: "",
  blank_page_html: "",
  telemetry_retention_days: 14,
  availability_retention_days: 30,
  traffic_retention_days: 30,
  telemetry_interval_seconds: 30,
  heartbeat_interval_seconds: 20,
});
const baseline = ref("");
const deployment = ref({ public_url: "", admin_path: "", agent_address: "", timezone: "UTC" });
const writable = computed(() => session.can("settings:write"));
const payload = () => ({
  ...draft,
  blank_page_html: custom.value ? draft.blank_page_html : "",
});
const dirty = computed(
  () => baseline.value !== "" && JSON.stringify(payload()) !== baseline.value,
);
const controller = new AbortController();
const rules = computed(() => ({
  monitoring_countries: [{type:'array' as const,max:5,message:uiText("Select up to 5 countries"),trigger:'change'}],
  monitoring_interval_minutes: [{type:'integer' as const,required:true,min:30,max:10080,message:uiText("Check interval: 30 to 10080 minutes"),trigger:['change','blur']}],
  name: [
    { required: true, message: uiText("Enter a name"), trigger: "blur" },
    { max: 80, message: uiText("No more than 80 characters"), trigger: "blur" },
  ],
  telemetry_retention_days: [{ type: "integer" as const, required: true, min: 1, max: 365, message: uiText("An integer from 1 to 365 days"), trigger: ["change", "blur"] }],
  availability_retention_days: [{ type: "integer" as const, required: true, min: 1, max: 365, message: uiText("An integer from 1 to 365 days"), trigger: ["change", "blur"] }],
  traffic_retention_days: [{ type: "integer" as const, required: true, min: 1, max: 365, message: uiText("An integer from 1 to 365 days"), trigger: ["change", "blur"] }],
  telemetry_interval_seconds: [{ type: "integer" as const, required: true, min: 5, max: 3600, message: uiText("An integer from 5 to 3600 seconds"), trigger: ["change", "blur"] }],
  heartbeat_interval_seconds: [{ type: "integer" as const, required: true, min: 5, max: 3600, message: uiText("An integer from 5 to 3600 seconds"), trigger: ["change", "blur"] }],

}));
const offlineThreshold = computed(() => {
  const interval = draft.heartbeat_interval_seconds;
  if (!Number.isInteger(interval) || interval < 5 || interval > 3600) return "";
  const seconds = interval * 3;
  return uiText('{count} seconds', { count: seconds });
});
async function load() {
  loading.value = true;
  error.value = "";
  try {
    const result = await session.json<{
      settings: Settings;
      deployment: typeof deployment.value;
    }>("/application-settings", { signal: controller.signal });
    Object.assign(draft, result.settings);
    draft.monitoring_countries ||= [];
    draft.monitoring_interval_minutes ||= 30;
    custom.value = !!draft.blank_page_html;
    baseline.value = JSON.stringify(payload());
    deployment.value = result.deployment;
  } catch (e) {
    error.value = publicError(e, t);
  } finally {
    loading.value = false;
  }
}
function reset() {
  Object.assign(draft, JSON.parse(baseline.value));
  custom.value = !!draft.blank_page_html;
  form.value?.clearValidate();
  saved.value = false;
}
async function save() {
  if (
    !writable.value ||
    saving.value ||
    !(await form.value?.validate().catch(() => false))
  )
    return;
  if (custom.value && !draft.blank_page_html.trim()) {
    error.value = "Enter placeholder HTML or disable the custom page";
    return;
  }
  if (new TextEncoder().encode(draft.blank_page_html).length > 65536) {
    error.value = "Placeholder HTML must not exceed 64 KiB";
    return;
  }
  saving.value = true;
  error.value = "";
  saved.value = false;
  try {
    await session.json("/application-settings", {
      method: "PUT",
      body: payload(),
      signal: controller.signal,
    });
    baseline.value = JSON.stringify(payload());
    setServiceName(draft.name);
    saved.value = true;
  } catch (e) {
    error.value = publicError(e, t);
  } finally {
    saving.value = false;
  }
}
onBeforeRouteLeave(async () => {
  if (!dirty.value) return true;
  try {
    await ElMessageBox.confirm(
      uiText("Unsaved changes will be lost."),
      uiText("Leave this page?"),
      {
        confirmButtonText: uiText("Leave"),
        cancelButtonText: uiText("Stay"),
        type: "warning",
      },
    );
    return true;
  } catch {
    return false;
  }
});
onMounted(load);
onUnmounted(() => controller.abort());
</script>
<template>
  <PageHeader
    back="/administration"
    :title="uiText('{serviceName} settings', { serviceName })"
    refresh
    :loading="loading"
    :disabled="saving || dirty || ddnsBusy"
    @refresh="refresh"
  />
  <ElAlert
    v-if="error"
    :title="uiText(error)"
    type="error"
    :closable="false"
    show-icon
    class="form-error"
  />
  <ElAlert
    v-if="saved && !dirty"
    :title="uiText('Settings saved')"
    type="success"
    show-icon
    :closable="false"
    class="form-error"
  />
  <ElSkeleton v-if="loading" :rows="7" animated />
  <ElForm
    v-else
    ref="form"
    :model="draft"
    :rules="rules"
    label-position="left"
    label-width="240px"
    :disabled="!writable || saving"
    class="application-settings"
    @submit.prevent="save"
  >
    <ElTabs v-model="tab">
      <ElTabPane name="general" :label="uiText('General')">
        <ElFormItem :label="uiText('Service name')" prop="name"
          ><ElInput v-model="draft.name" maxlength="80"
        /></ElFormItem>
        <h3>{{ uiText("Data retention") }}</h3>
        <ElFormItem class="telemetry-setting" prop="telemetry_retention_days">
          <template #label><span>{{ uiText("Detailed VPN history retention, days") }} <FieldHelp :label="uiText('Detailed VPN history retention, days')" :text="uiText('How many days to keep trying to deliver statistics when the VPN server cannot reach {serviceName}. Also determines how many days {serviceName} retains detailed traffic data. After deletion, traffic totals remain in hourly, daily, and monthly statistics within their retention periods')" /></span></template>
          <ElInputNumber v-model="draft.telemetry_retention_days" controls-position="right" />
        </ElFormItem>
        <ElFormItem class="telemetry-setting" prop="availability_retention_days">
          <template #label><span>{{ uiText("Availability history retention, days") }} <FieldHelp :label="uiText('Availability history retention, days')" :text="uiText('How many days to retain completed server availability intervals, counted from the end of each interval. Ongoing intervals are not deleted')" /></span></template>
          <ElInputNumber v-model="draft.availability_retention_days" controls-position="right" />
        </ElFormItem>
        <ElFormItem class="telemetry-setting" prop="traffic_retention_days">
          <template #label><span>{{ uiText("Detailed traffic statistics retention, days") }} <FieldHelp :label="uiText('Detailed traffic statistics retention, days')" :text="uiText('How many days after a period ends to retain hourly and daily statistics. They are deleted only after inclusion in larger summaries. Monthly statistics are retained indefinitely')" /></span></template>
          <ElInputNumber v-model="draft.traffic_retention_days" controls-position="right" />
        </ElFormItem>
        <p class="helper">{{ uiText("Reducing the retention period will delete older data during the next cleanup. Increasing it will not restore deleted data.") }}</p>
        <h3>{{ uiText("Server communication") }}</h3>
        <ElFormItem class="telemetry-setting" prop="telemetry_interval_seconds">
          <template #label><span>{{ uiText("Statistics collection interval, seconds") }} <FieldHelp :label="uiText('Statistics collection interval, seconds')" :text="uiText('How often the VPN server collects traffic, active connection, and VPN status data. Shorter intervals increase history detail, load, and data volume')" /></span></template>
          <ElInputNumber v-model="draft.telemetry_interval_seconds" controls-position="right" />
        </ElFormItem>
        <ElFormItem class="telemetry-setting" prop="heartbeat_interval_seconds">
          <template #label><span>{{ uiText("VPN status check interval, seconds") }} <FieldHelp :label="uiText('VPN status check interval, seconds')" :text="uiText('How often to check the VPN service status and report it to {serviceName}. If no reports arrive for three intervals, the server connection is considered lost')" /></span></template>
          <ElInputNumber v-model="draft.heartbeat_interval_seconds" controls-position="right" />
        </ElFormItem>
        <p v-if="offlineThreshold" class="helper">{{ uiText("If no VPN status reports arrive for") }} <strong>{{ offlineThreshold }}</strong>{{ uiText(", the server is considered unavailable.") }}</p>
        <p class="helper">{{ uiText("VPN servers will receive the new settings when connected to {serviceName}. Until then, they will continue using the saved values.", { serviceName }) }}</p>
      </ElTabPane>
      <ElTabPane name="ddns" :label="uiText('Dynamic DNS')" />
      <ElTabPane name="monitoring" :label="uiText('Availability monitoring')" lazy>
        <MonitoringSettings v-if="tab==='monitoring'" v-model:countries="draft.monitoring_countries" v-model:interval="draft.monitoring_interval_minutes" />
      </ElTabPane>
      <ElTabPane name="blank" :label="uiText('Public page')">
        <ElFormItem :label="uiText('Custom placeholder page')"
          ><ElCheckbox v-model="custom"
        /></ElFormItem>
        <template v-if="custom"
          ><ElFormItem label="HTML" required
            ><ElInput
              v-model="draft.blank_page_html"
              type="textarea"
              :rows="12"
          /></ElFormItem>
          <p class="helper"> {{ uiText("Up to 64 KiB. HTML, styles, and images are allowed. Scripts, forms, and access to application data are blocked.") }} </p>
          <iframe
            :title="uiText('Public page preview')"
            sandbox=""
            :srcdoc="draft.blank_page_html"
            class="blank-preview"
        /></template>
        <p v-else class="helper"> {{ uiText("Default page: Blank page — This service is intentionally not public.") }} </p>
      </ElTabPane>
      <ElTabPane name="deployment" :label="uiText('Deployment')">
        <p>{{ uiText("Time zone: {timezone} (set during installation)", { timezone: deployment.timezone || 'UTC' }) }}</p>
        <ElDescriptions :column="1"
          ><ElDescriptionsItem :label="uiText('Public address')">{{
            deployment.public_url || uiText("Use the request URL")
          }}</ElDescriptionsItem
          ><ElDescriptionsItem :label="uiText('Admin path')">{{
            deployment.admin_path
          }}</ElDescriptionsItem
          ><ElDescriptionsItem :label="uiText('Agent address')">{{
            deployment.agent_address || uiText(message("Not set", "value-masculine"))
          }}</ElDescriptionsItem></ElDescriptions
        >
        <p class="helper"> {{ uiText("The domain, TLS, and agent address are configured during deployment. Changing them requires DNS configuration and a server restart.") }} </p>
      </ElTabPane>
    </ElTabs>
    <div v-if="writable && tab !== 'ddns'" class="action-bar">
      <ElButton
        type="primary"
        :icon="Save"
        :loading="saving"
        :disabled="!dirty"
        native-type="submit"
        >{{ uiText("Save") }}</ElButton
      ><ElButton :icon="RotateCcw" :disabled="!dirty || saving" @click="reset"
        >{{ uiText("Discard changes") }}</ElButton
      >
    </div>
  </ElForm>
  <DDNSSettings v-if="!loading && tab==='ddns'" ref="ddnsPanel" @busy="ddnsBusy=$event" />
</template>
<style scoped>
.application-settings {
  max-width: 1100px;
}
.telemetry-setting :deep(.el-form-item__label) {
  height: auto;
  line-height: 1.5;
}
.blank-preview {
  width: 100%;
  height: 260px;
  border: 1px solid var(--el-border-color);
  margin: 12px 0 24px;
  background: white;
}
@media (max-width: 600px) {
  .application-settings :deep(.el-form-item) {
    display: block;
  }
  .application-settings :deep(.el-form-item__label) {
    width: auto !important;
    height: auto;
    margin-bottom: 6px;
  }
  .application-settings :deep(.el-form-item__content) {
    margin-left: 0 !important;
  }
}
</style>
