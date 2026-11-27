<script setup lang="ts">
import { message } from '@shared/uiText';

import {computed,inject,onUnmounted,ref,watch} from 'vue';
import {useRoute,useRouter} from 'vue-router';
import {useI18n} from '@shared/i18n';
import {ElAlert,ElButton,ElDropdown,ElDropdownMenu,ElDropdownItem,ElSkeleton,ElTableColumn} from 'element-plus';
import {Ellipsis} from '@lucide/vue';
import AppTable from '@shared/AppTable';
import ConfirmDialog from '@shared/ConfirmDialog.vue';
import {uiText} from '@shared/uiText';
import {publicError} from '@shared/error';
import {formatRegion} from '@shared/region';
import {formatDateTime} from '@shared/datetime';
import {adminContext} from '../context';
import PageHeader from '../PageHeader.vue';
type Node={id:string;name:string;status:string};
type View={node:Node;sources:Node[];targets:Node[];membership:{id:string;name:string;created_at_ms:number;updated_at_ms:number;policy:{default:string;rules:{kind:string;values:string[];action:string}[]}};link:{exit_node_id:string;user_id:string};members:string[];operation?:{id:string;state:string}};
const session=inject(adminContext)!,route=useRoute(),router=useRouter(),{t,locale}=useI18n();
const id=computed(()=>String(route.params.id)),view=ref<View>(),loading=ref(false),busy=ref(false),error=ref(''),confirm=ref<'detach'|'rotate'>();
const exit=computed(()=>view.value?.sources.find(n=>n.id===view.value?.link.exit_node_id));
let controller:AbortController;
async function load(){controller?.abort();controller=new AbortController();const {signal}=controller;loading.value=true;error.value='';try{const value=await session.json<View>(`/cascades/${id.value}`,{signal});if(!signal.aborted)view.value=value}catch(e){if(!signal.aborted)error.value=publicError(e,t)}finally{if(!signal.aborted)loading.value=false}}
function action(value:string){if(value==='edit')void router.push(`/cascades/${id.value}/edit`);else if(value==='journal')void router.push({path:'/nodes/operations',query:{node:view.value?.node.id}});else confirm.value=value as 'detach'|'rotate'}
async function submit(){if(!confirm.value||busy.value)return;busy.value=true;error.value='';try{const result=await session.json<{operation_id:string}>(`/cascades/${id.value}`,{method:'POST',body:{action:confirm.value}});await router.push(`/nodes/operations/${result.operation_id}`)}catch(e){error.value=publicError(e,t)}finally{busy.value=false;confirm.value=undefined}}
watch(id,load,{immediate:true});onUnmounted(()=>controller?.abort());
</script>
<template>
 <PageHeader :title="view?.membership.name||uiText('Cascade')" back="/cascades" refresh :loading="loading" @refresh="load"><template #actions><ElDropdown v-if="view" trigger="click" @command="action"><ElButton text :icon="Ellipsis" :title="t('Actions')" :aria-label="t('Actions')"/><template #dropdown><ElDropdownMenu><ElDropdownItem command="journal">{{t("Journal")}}</ElDropdownItem><ElDropdownItem v-if="session.can('nodes:write')" command="edit" divided :disabled="!!view.operation">{{uiText("Edit cascade")}}</ElDropdownItem><ElDropdownItem v-if="session.can('nodes:write')" command="rotate" :disabled="!!view.operation">{{uiText("Rotate credentials")}}</ElDropdownItem><ElDropdownItem v-if="session.can('nodes:write')" command="detach" divided :disabled="!!view.operation">{{uiText("Disable cascade")}}</ElDropdownItem></ElDropdownMenu></template></ElDropdown></template></PageHeader>
 <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon class="form-error"/>
 <ElSkeleton v-if="!view&&loading" :rows="5" animated/>
 <template v-if="view">
  <ElAlert v-if="view.node.status==='maintenance'||exit?.status==='maintenance'" type="info" :closable="false" show-icon class="form-error" :title="uiText('Changes for servers under maintenance are saved until they resume. Active participants sharing the tunnel are updated immediately.')"/>
  <p v-if="view.operation"><RouterLink :to="`/nodes/operations/${view.operation.id}`">{{uiText("Operation progress")}}</RouterLink></p>
  <dl class="cascade-summary">
   <dt>{{uiText("Entry server")}}</dt><dd><RouterLink :to="`/nodes/${view.node.id}`">{{view.node.name}}</RouterLink></dd>
   <dt>{{uiText("Exit server")}}</dt><dd><RouterLink :to="`/nodes/${view.link.exit_node_id}`">{{exit?.name||view.link.exit_node_id}}</RouterLink></dd>
   <dt>{{uiText("System user")}}</dt><dd><RouterLink :to="`/user/${view.link.user_id}`">{{uiText("Open")}}</RouterLink></dd>
   <dt>{{uiText("Remaining traffic")}}</dt><dd>{{uiText(view.membership.policy.default==='tunnel'?"Through the exit server":"Direct")}}</dd>
   <dt>{{t(message("Created", "record"))}}</dt><dd>{{formatDateTime(view.membership.created_at_ms||null,locale)}}</dd>
  </dl>
  <p v-if="view.members.length>1" class="subline">{{uiText("Shared tunnel for {count} servers",{count:view.members.length})}}</p>
  <h2>{{uiText("Routing rules")}}</h2>
  <AppTable :data="view.membership.policy.rules">
   <ElTableColumn :label="uiText('Condition')" min-width="150"><template #default="{row}">{{uiText(row.kind==='country'?"Destination countries":row.kind==='domain'?"Domain and subdomains":"IP / subnet")}}</template></ElTableColumn>
   <ElTableColumn :label="uiText('Values')" min-width="220"><template #default="{row}">{{row.values.map((v:string)=>row.kind==='country'?formatRegion(v,locale):v).join(', ')}}</template></ElTableColumn>
   <ElTableColumn :label="uiText('Destination')" min-width="180"><template #default="{row}">{{uiText(row.action==='tunnel'?"Through the exit server":"Direct")}}</template></ElTableColumn>
  </AppTable>
 </template>
 <ConfirmDialog v-if="confirm" :title="uiText(confirm==='rotate'?'Rotate credentials':'Disable cascade')" :message="uiText(confirm==='rotate'?'The shared tunnel credentials will be updated for every cascade using it. Active connections may be interrupted.':'The cascade rules will be removed. The shared tunnel will remain if other cascades use it.')" :confirm="uiText('Continue')" :action="submit" @close="confirm=undefined"/>
</template>
<style scoped>
.cascade-summary{display:grid;grid-template-columns:minmax(130px,220px) minmax(0,1fr);gap:12px 24px;margin:0 0 24px}.cascade-summary dt{color:var(--el-text-color-secondary)}.cascade-summary dd{margin:0;overflow-wrap:anywhere}h2{font-size:18px;margin:24px 0 16px}@media(max-width:480px){.cascade-summary{grid-template-columns:130px minmax(0,1fr);gap:10px 12px}}
</style>
