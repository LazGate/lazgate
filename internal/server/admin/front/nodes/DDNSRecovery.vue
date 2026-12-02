<script setup lang="ts">
import { inject, onUnmounted, ref, watch } from 'vue';
import { ElButton, ElCheckbox, ElAlert } from 'element-plus';
import { APIError } from '@shared/api';
import { uiText } from '@shared/uiText';
import { adminContext } from '../context';
import type { Operation } from './operationProgress';
const props=defineProps<{operation:Operation}>();
const session=inject(adminContext);
interface Record {Type:string;Value:string}
interface Plan {id:string;name:string;initial:Record[];desired:Record[];actions:{before:Record[];after:Record[]}[];preserved_types:string[]}
const plan=ref<Plan>(),busy=ref(false),confirmed=ref(false),error=ref(''),saved=ref(false);let revision=0;
watch(()=>[props.operation.id,props.operation.state,props.operation.current_step],()=>{revision++;plan.value=undefined;confirmed.value=false;error.value='';saved.value=false;busy.value=false});
onUnmounted(()=>{revision++});
function values(records:Record[]|null){return (records||[]).map(r=>`${r.Type} ${r.Value}`).join(', ')||'∅'}
async function resume(){
 if(!session)return;busy.value=true;error.value='';
 try{await session.json(`/nodes/operations/${props.operation.id}/retry-dns`,{method:'POST'})}catch(e){error.value=e instanceof APIError?e.detail:uiText('Could not inspect DNS records')}finally{busy.value=false}
}
async function request(confirm=false){
 if(!session)return;const current=++revision;busy.value=true;error.value='';saved.value=false;
 try{
  const result=await session.json<{plan:Plan}>(`/nodes/operations/${props.operation.id}/dns-plan`,confirm?{method:'POST',body:{plan_id:plan.value?.id}}:undefined);
  if(current!==revision)return;
  if(confirm){saved.value=true;plan.value=undefined}else{plan.value=result.plan;confirmed.value=false}
 }catch(e){if(current===revision)error.value=e instanceof APIError?e.detail:uiText('Could not inspect DNS records')}
 finally{if(current===revision)busy.value=false}
}
</script>
<template>
 <section v-if="session?.can('nodes:write') && ['failed','expired','cancelled'].includes(operation.state) && (operation.kind.endsWith('.install') && operation.current_step.endsWith('.dns') || ['settings.dns','settings.dns_wait','settings.cleanup_dns'].includes(operation.current_step))">
  <ElButton v-if="operation.current_step.endsWith('.dns')" :loading="busy" @click="request()">{{uiText('Refresh DNS recovery plan')}}</ElButton>
  <ElButton v-if="!operation.kind.endsWith('.install')" :loading="busy" @click="resume">{{uiText('Continue DNS step')}}</ElButton>
  <ElAlert v-if="error" :title="error" type="error" :closable="false" />
  <template v-if="plan">
   <p>{{plan.name}}</p><p>{{values(plan.initial)}} → {{values(plan.desired)}}</p>
   <p v-for="(action,index) in plan.actions" :key="index">{{values(action.before)}} → {{values(action.after)}}</p>
   <p v-if="plan.preserved_types?.length">{{uiText('Preserved record types')}}: {{plan.preserved_types.join(', ')}}</p>
   <ElCheckbox v-model="confirmed">{{uiText('Confirm this plan: adopt the name and apply only the displayed address changes.')}}</ElCheckbox>
   <ElButton :disabled="!confirmed" :loading="busy" @click="request(true)">{{uiText('Save recovery plan')}}</ElButton>
  </template>
  <ElAlert v-if="saved" :title="uiText('The DNS plan is saved. Continue the existing operation to apply it.')" type="success" :closable="false" />
 </section>
</template>
