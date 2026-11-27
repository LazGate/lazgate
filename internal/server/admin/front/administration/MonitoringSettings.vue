<script setup lang="ts">
import { computed, inject, onMounted, onUnmounted, ref } from 'vue';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElFormItem, ElInputNumber, ElSelect, ElOption } from 'element-plus';
import { uiText } from '@shared/uiText';
import { publicError } from '@shared/error';
import { regionOptions } from '@shared/region';
import { adminContext } from '../context';
const countries=defineModel<string[]>('countries',{required:true});
const interval=defineModel<number>('interval',{required:true});
const session=inject(adminContext)!;const {t,locale}=useI18n();
const codes=ref<string[]>([]),error=ref(''),loading=ref(false);const controller=new AbortController();
const options=computed(()=>regionOptions([...new Set([...codes.value,...countries.value])],locale.value));
onMounted(async()=>{loading.value=true;try{const r=await session.json<{countries:string[]}>('/system/availability/countries',{signal:controller.signal});codes.value=r.countries}catch(e){if(!controller.signal.aborted)error.value=publicError(e,t)}finally{loading.value=false}});
onUnmounted(()=>controller.abort());
</script>
<template>
 <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon />
 <ElFormItem :label="uiText('Countries to check')" prop="monitoring_countries">
  <ElSelect v-model="countries" multiple filterable :multiple-limit="5" :loading="loading" :placeholder="uiText('Monitoring disabled')">
   <ElOption v-for="option in options" :key="option.value" :value="option.value" :label="option.label + (codes.includes(option.value) ? '' : ' (' + uiText('No probes available') + ')')" />
  </ElSelect>
 </ElFormItem>
 <p class="helper">{{ uiText("Choose up to 5 countries. No selection disables monitoring. Each country is checked from up to three different networks.") }}</p>
 <ElFormItem :label="uiText('Check interval, min')" prop="monitoring_interval_minutes"><ElInputNumber v-model="interval" :min="30" :max="10080" :precision="0" controls-position="right" /></ElFormItem>
 <p class="helper">{{ uiText("Checks use Globalping, which receives the public HTTPS address and measurement results. The admin path and credentials are not sent.") }}</p>
</template>
