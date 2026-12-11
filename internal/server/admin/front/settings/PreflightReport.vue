<script setup lang="ts">
import type {Configuration} from './configuration';
import {ElAlert} from 'element-plus';
import {uiText} from '@shared/uiText';
import {operationReason} from '../nodes/operationProgress';
export type CheckReport={ok:boolean;configuration?:Configuration;check_id?:string;expires_at?:string;checks:{id:string;title:string;status:string;detail?:string;node_name?:string;recommendation?:string;field?:string;values?:Record<string,string>}[]};
defineProps<{report:CheckReport}>();
</script>
<template>
 <ol class="preflight-checks">
  <li v-for="check in report.checks" :key="check.id">
   <ElAlert :type="check.status==='success'?'success':check.status==='error'?'error':'info'" :title="`${uiText(check.title,check.values)}${check.node_name?`: ${check.node_name}`:''}`" :closable="false" show-icon>
    <p v-if="check.detail">{{operationReason(uiText(check.detail,check.values))}}</p>
    <p v-if="check.recommendation"><strong>{{uiText("How to fix")}}: </strong>{{uiText(check.recommendation,check.values)}}</p>
   </ElAlert>
  </li>
 </ol>
</template>
<style scoped>
.preflight-checks{list-style:none;padding:0;display:grid;gap:12px}.preflight-checks p{margin:6px 0;white-space:pre-wrap;overflow-wrap:anywhere}
</style>
