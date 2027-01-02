<script setup lang="ts">
import { message } from '@shared/uiText';

import { computed, inject, onUnmounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import { useI18n } from '@shared/i18n';
import { ElAlert, ElButton, ElForm, ElFormItem, ElInput, ElOption, ElSelect, ElSkeleton, ElTooltip, ElSteps, ElStep } from 'element-plus';
import { ArrowDown, ArrowUp, Plus, Trash2 } from '@lucide/vue';
import { uiText } from '@shared/uiText';
import { formatRegion } from '@shared/region';
import { APIError } from '@shared/api';
import { publicError } from '@shared/error';
import PageHeader from '../PageHeader.vue';
import { adminContext } from '../context';
import ConfigurationView from '../settings/ConfigurationView.vue';
import PreflightReport,{type CheckReport} from '../settings/PreflightReport.vue';
import { parseRuleValues } from './ruleValues';

type Rule={kind:'network'|'country'|'domain';values:string[];action:'direct'|'tunnel'};
type Policy={default:'direct'|'tunnel';rules:Rule[]};
type Node={id:string;name:string;type:string;status:string};
type View={attempt_id?:string;operation?:{id:string;state:string};draft?:{id:string;name:string;exit_node_id:string;policy:Policy};node?:Node;sources:Node[];targets?:Node[];membership?:{id:string;name:string;policy:Policy};link?:{exit_node_id:string;user_id:string};members?:string[];countries:string[]};
const session=inject(adminContext)!,route=useRoute(),router=useRouter(),{t,locale}=useI18n();
const id=computed(()=>typeof route.params.id==='string'?route.params.id:''),view=ref<View>(),loading=ref(false),busy=ref(false),error=ref('');
const form=reactive({name:'',node_id:'',exit_node_id:'',policy:{default:'tunnel',rules:[]} as Policy});
const configuration = computed(() => {
 const source = view.value;
 if (!source) return;
 function parameters(name:string, entry:string, exit:string, policy:Policy) {
   return {name,policy,node_id:entry,exit_node_id:exit,
     node_name:source?.sources.find(n=>n.id===entry)?.name ?? source?.node?.name,
     exit_node_name:source?.targets?.find(n=>n.id===exit)?.name};
 }
 const before = source.membership && source.link && source.node
   ? parameters(source.membership.name,source.node.id,source.link.exit_node_id,source.membership.policy) : undefined;
 return {version:1,kind:'cascade.update',name:form.name,before,requested:parameters(form.name,form.node_id,form.exit_node_id,form.policy)};
});
const stage=ref(0),checkReport=ref<CheckReport>();
const ruleTexts = reactive(new Map<Rule, string>());
function ruleText(rule: Rule) { return ruleTexts.get(rule) ?? rule.values.join('\n') }
function ruleResult(rule: Rule) { return rule.kind === 'country' ? { values: rule.values, errors: [] } : parseRuleValues(ruleText(rule), rule.kind) }
function updateRuleText(rule: Rule, value: string) { ruleTexts.set(rule, value); rule.values = ruleResult(rule).values; checkReport.value = undefined }
function resetRule(rule: Rule) { ruleTexts.delete(rule); rule.values = [] }
watch(form,()=>{checkReport.value=undefined},{deep:true});
function review(){
 const issue = form.policy.rules.flatMap(rule => ruleResult(rule).errors)[0];
 if (issue) { error.value = issue; return }
 if(!form.name.trim()||!form.node_id||!form.exit_node_id||form.policy.rules.some(r=>!r.values.length)){error.value=uiText("Enter a name, select the entry and exit servers, and complete the rules");return}
 error.value='';stage.value=1;checkReport.value=undefined;
}
async function check(){
 if(busy.value)return;busy.value=true;stage.value=2;error.value='';checkReport.value=undefined;
 try{checkReport.value=await session.json<CheckReport>(`${id.value?`/cascades/${id.value}`:'/cascades'}?check=1${continuationQuery()}`,{method:'POST',body:{action:'apply',...form},signal:controller.signal})}
 catch(e){error.value=publicError(e,t)}finally{busy.value=false}
}
let controller=new AbortController();
const writable=computed(()=>session.can('nodes:write'));
async function load(source?:string){controller.abort();controller=new AbortController();const {signal}=controller;loading.value=true;error.value='';try{
 stage.value=0;checkReport.value=undefined;
 const query=new URLSearchParams();const node=source||String(route.query.node_id||'');if(node)query.set('node_id',node);if(typeof route.query.retry==='string')query.set('retry',route.query.retry);if(typeof route.query.continuation==='string'){query.set('retry',route.query.continuation);query.set('continuation',route.query.continuation)}
 const value=await session.json<View>(`${id.value?`/cascades/${id.value}`:'/cascades/options'}?${query}`,{signal});
 if(signal.aborted)return;
 if(!id.value&&value.membership?.id&&route.query.retry){await router.replace({path:`/cascades/${value.membership.id}/edit`,query:{retry:route.query.retry}});return}
 view.value=value;
 form.node_id=value.node?.id||'';
 if(!source)form.name=value.draft?.name||value.membership?.name||'';
 form.exit_node_id=value.draft?.exit_node_id||value.link?.exit_node_id||'';
 form.policy=structuredClone(value.draft?.policy||value.membership?.policy||{default:'tunnel',rules:[]});
 ruleTexts.clear();
}catch(e){if(!signal.aborted)error.value=publicError(e,t)}finally{if(!signal.aborted)loading.value=false}}
async function submit(action:'apply'|'detach'|'rotate'){
 if(busy.value||loading.value)return;
 if(action==='apply'&&(stage.value!==2||!checkReport.value?.ok))return;
 if(action==='apply'&&(!form.name.trim()||!form.node_id||!form.exit_node_id||form.policy.rules.some(r=>!r.values.length))){error.value=uiText("Enter a name, select the entry and exit servers, and complete the rules");return}
 busy.value=true;error.value='';try{
 const result=await session.json<{operation_id?:string;saved?:boolean}>(`${id.value?`/cascades/${id.value}`:'/cascades'}?${continuationQuery().replace(/^&/,'')}`,{method:'POST',body:{action,...form},signal:controller.signal});
 await router.push(result.saved ? `/cascades/${id.value}` : `/nodes/operations/${result.operation_id}`);
 }catch(e){error.value=e instanceof APIError&&e.detail?uiText(e.detail):publicError(e,t)}finally{busy.value=false}
}
function move(index:number,delta:number){const [row]=form.policy.rules.splice(index,1);form.policy.rules.splice(index+delta,0,row!)}
function continuationQuery(){return typeof route.query.continuation==='string'?`&continuation=${encodeURIComponent(route.query.continuation)}&attempt_id=${encodeURIComponent(view.value?.attempt_id||'')}`:''}
watch(()=>[route.params.id,route.query.retry,route.query.continuation],()=>load(),{immediate:true});onUnmounted(()=>controller.abort());
</script>
<template>
 <PageHeader :title="uiText(id?'Edit cascade':'Create cascade')" :back="id?`/cascades/${id}`:'/cascades'"/>
 <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon class="form-error"/>
 <ElSkeleton v-if="!view&&loading" :rows="5" animated/>
 <p v-if="view?.operation" class="subline"><RouterLink :to="`/nodes/operations/${view.operation.id}`">{{uiText("Operation progress")}}</RouterLink></p>
 <ElSteps v-if="view" :active="stage" finish-status="success" class="install-navigation"><ElStep :title="uiText('Settings')"/><ElStep :title="uiText('Confirmation')"/><ElStep :title="uiText('Review')" :status="stage===2&&checkReport?(checkReport.ok?'success':'error'):undefined"/><ElStep :title="uiText('Applying settings')"/></ElSteps>
 <ElForm v-if="view&&stage===0" label-position="top" :disabled="busy||loading||!writable||!!view.operation" @submit.prevent="review">
  <div class="cascade-settings">
   <ElFormItem :label="uiText(message('Name', 'resource'))" required><ElInput v-model="form.name" maxlength="100" :placeholder="uiText('Cascade name')"/></ElFormItem>
   <ElFormItem :label="uiText('Entry server')" required><ElSelect v-model="form.node_id" :disabled="!!id" filterable @change="load"><ElOption v-for="source in view.sources" :key="source.id" :label="source.name" :value="source.id" :disabled="source.status==='resuming'"/></ElSelect></ElFormItem>
   <ElFormItem :label="uiText('Exit server')" required><ElSelect v-model="form.exit_node_id" filterable><ElOption v-for="target in view.targets" :key="target.id" :label="target.name" :value="target.id"/></ElSelect></ElFormItem>
   <ElFormItem :label="uiText('Remaining traffic')"><ElSelect v-model="form.policy.default"><ElOption :label="uiText('Through the exit server')" value="tunnel"/><ElOption :label="uiText('Direct')" value="direct"/></ElSelect></ElFormItem>
  </div>
  <div v-if="(view.members?.length||0)>1" class="cascade-link">{{uiText("Shared tunnel for {count} servers",{count:view.members!.length})}}</div>
  <ElAlert v-if="view.node?.status==='maintenance'||view.targets?.some(target=>target.id===form.exit_node_id&&target.status==='maintenance')" type="info" :closable="false" show-icon class="form-error" :title="uiText('Changes for servers under maintenance are saved until they resume. Active participants sharing the tunnel are updated immediately.')"/>
  <ElAlert v-if="view.link&&form.exit_node_id!==view.link.exit_node_id" type="warning" :closable="false" show-icon :title="uiText('The exit server will change for every cascade sharing this tunnel. Active connections may be interrupted.')" class="form-error"/>
  <h3>{{uiText("Routing rules")}}</h3>
  <div v-for="(rule,index) in form.policy.rules" :key="index" class="cascade-rule">
   <ElFormItem :label="uiText('Condition')"><ElSelect v-model="rule.kind" @change="resetRule(rule)"><ElOption :label="uiText('IP / subnet')" value="network"/><ElOption :label="uiText('Destination countries')" value="country"/><ElOption v-if="['native_hysteria','native_shoes'].includes(view.node?.type||'')" :label="uiText('Domain and subdomains')" value="domain"/></ElSelect></ElFormItem>
   <ElFormItem :label="uiText('Values')" required :error="ruleResult(rule).errors.join('\n')">
    <ElSelect v-if="rule.kind==='country'" v-model="rule.values" multiple filterable><ElOption v-for="code in view.countries" :key="code" :value="code" :label="formatRegion(code,locale)"/></ElSelect>
    <template v-else><ElInput :model-value="ruleText(rule)" type="textarea" :autosize="{minRows:3,maxRows:10}" :aria-label="uiText('Values')" :spellcheck="false" @update:model-value="updateRuleText(rule,$event)"/><span class="rule-value-count">{{uiText(rule.kind==='network'?'{count} IP addresses and subnets':'{count} domains',{count:ruleResult(rule).values.length})}}</span></template>
   </ElFormItem>
   <ElFormItem :label="uiText('Destination')"><ElSelect v-model="rule.action"><ElOption :label="uiText('Through the exit server')" value="tunnel"/><ElOption :label="uiText('Direct')" value="direct"/></ElSelect></ElFormItem>
   <div class="cascade-rule-actions"><ElTooltip :content="uiText('Move up')"><ElButton :icon="ArrowUp" :disabled="index===0" :aria-label="uiText('Move up')" @click="move(index,-1)"/></ElTooltip><ElTooltip :content="uiText('Move down')"><ElButton :icon="ArrowDown" :disabled="index===form.policy.rules.length-1" :aria-label="uiText('Move down')" @click="move(index,1)"/></ElTooltip><ElTooltip :content="uiText('Remove rule')"><ElButton :icon="Trash2" :aria-label="uiText('Remove rule')" @click="form.policy.rules.splice(index,1)"/></ElTooltip></div>
  </div>
  <ElButton :icon="Plus" :disabled="form.policy.rules.length>=256" @click="form.policy.rules.push({kind:'network',values:[],action:'direct'})">{{uiText("Add rule")}}</ElButton>
  <div class="cascade-actions"><ElButton @click="router.push(id?`/cascades/${id}`:'/cascades')">{{uiText("Cancel")}}</ElButton><ElButton type="primary" native-type="submit" :loading="busy">{{uiText("Next")}}</ElButton></div>
 </ElForm>
 <section v-if="view&&stage===1">
  <ConfigurationView v-if="configuration" :view="configuration"/>
  <ElAlert v-if="id" type="warning" :closable="false" :title="uiText('Applying changes may briefly interrupt connections on cascade participants.')"/>
  <div class="cascade-actions"><ElButton @click="stage=0">{{uiText("Back")}}</ElButton><ElButton type="primary" :disabled="!writable||!!view.operation" @click="check">{{uiText("Run checks")}}</ElButton></div>
 </section>
 <section v-if="stage===2" aria-live="polite">
  <ElSkeleton v-if="busy" :rows="3" animated/><PreflightReport v-else-if="checkReport" :report="checkReport"/>
  <div class="cascade-actions"><ElButton :disabled="busy" @click="stage=0;checkReport=undefined">{{uiText("Back")}}</ElButton><ElButton :disabled="busy" @click="check">{{uiText("Run checks again")}}</ElButton><ElButton type="primary" :loading="busy" :disabled="busy||!checkReport?.ok||!writable" @click="submit('apply')">{{uiText("Apply")}}</ElButton></div>
 </section>
</template>
<style scoped>
.rule-value-count{font-size:12px;color:var(--el-text-color-secondary)}
.cascade-rule :deep(.el-form-item__error){position:static;white-space:pre-wrap;overflow-wrap:anywhere}
.cascade-settings{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:24px}.cascade-rule{display:grid;grid-template-columns:180px minmax(200px,1fr) 220px auto;gap:16px;align-items:end}.cascade-rule-actions{display:flex;gap:4px;margin-bottom:18px}.cascade-rule-actions .el-button+.el-button{margin-left:0}.cascade-actions{display:flex;flex-wrap:wrap;gap:12px;margin-top:28px}.cascade-actions .el-button+.el-button{margin-left:0}.cascade-link{display:flex;gap:8px;flex-wrap:wrap;margin-bottom:24px}@media(max-width:900px){.cascade-rule{grid-template-columns:1fr 1fr}.cascade-settings{grid-template-columns:1fr}.cascade-rule-actions{justify-content:flex-end}}@media(max-width:480px){.cascade-rule{grid-template-columns:1fr}}
</style>
