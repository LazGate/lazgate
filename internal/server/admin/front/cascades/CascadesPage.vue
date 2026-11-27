<script setup lang="ts">
import { message } from '@shared/uiText';

import {computed,inject,onUnmounted,ref} from 'vue';
import {useI18n} from '@shared/i18n';
import {ElAlert,ElButton,ElInput,ElSkeleton,ElTableColumn} from 'element-plus';
import {Plus,Search} from '@lucide/vue';
import AppTable from '@shared/AppTable';
import {uiText} from '@shared/uiText';
import {publicError} from '@shared/error';
import {formatDateTime} from '@shared/datetime';
import {adminContext} from '../context';
import PageHeader from '../PageHeader.vue';
type Node={id:string;name:string;status:string};
type Item={id:string;name:string;node:Node;exit:Node;rules_count:number;created_at_ms:number;operation?:{id:string;state:string}};
const session=inject(adminContext)!,{t,locale}=useI18n();
const items=ref<Item[]>([]),search=ref(''),loading=ref(false),loaded=ref(false),error=ref('');
const rows=computed(()=>items.value.filter(x=>`${x.name} ${x.node.name} ${x.exit.name}`.toLocaleLowerCase().includes(search.value.toLocaleLowerCase())));
let controller:AbortController;
async function load(){controller?.abort();controller=new AbortController();const {signal}=controller;loading.value=true;error.value='';try{const data=await session.json<{items:Item[]}>('/cascades',{signal});if(!signal.aborted){items.value=data.items;loaded.value=true}}catch(e){if(!signal.aborted)error.value=publicError(e,t)}finally{if(!signal.aborted)loading.value=false}}
onUnmounted(()=>controller?.abort());void load();
</script>
<template>
 <PageHeader :title="uiText('Cascades')" back="/" refresh :loading="loading" @refresh="load"/>
 <div v-if="session.can('nodes:write')" class="action-bar"><RouterLink to="/cascades/new"><ElButton :icon="Plus">{{uiText("Create cascade")}}</ElButton></RouterLink></div>
 <ElAlert v-if="error" :title="error" type="error" :closable="false" show-icon class="form-error"/>
 <div class="table-toolbar"><ElInput v-model="search" :prefix-icon="Search" :placeholder="uiText('Search cascades')" :aria-label="uiText('Search cascades')" clearable class="table-search"/><span class="helper">{{t("Records: {count}",{count:rows.length})}}</span></div>
 <ElSkeleton v-if="loading&&!loaded" :rows="5" animated/>
 <AppTable v-else-if="loaded" :data="rows" row-key="id">
  <ElTableColumn :label="uiText(message('Name', 'resource'))" min-width="180"><template #default="{row}"><RouterLink :to="row.pending?`/nodes/operations/${row.operation.id}`:`/cascades/${row.id}`">{{row.name}}</RouterLink></template></ElTableColumn>
  <ElTableColumn :label="uiText('Entry server')" min-width="160"><template #default="{row}"><RouterLink :to="`/nodes/${row.node.id}`">{{row.node.name}}</RouterLink></template></ElTableColumn>
  <ElTableColumn :label="uiText('Exit server')" min-width="160"><template #default="{row}"><RouterLink :to="`/nodes/${row.exit.id}`">{{row.exit.name}}</RouterLink></template></ElTableColumn>
  <ElTableColumn :label="t('Status')" min-width="180"><template #default="{row}"><RouterLink v-if="row.operation" :to="`/nodes/operations/${row.operation.id}`">{{uiText("Operation progress")}}</RouterLink><span v-else>{{uiText(row.node.status==='maintenance'||row.exit.status==='maintenance'?"In maintenance":"Configured")}}</span></template></ElTableColumn>
  <ElTableColumn :label="uiText('Rules')" prop="rules_count" min-width="90"/>
  <ElTableColumn :label="t(message('Created', 'record'))" min-width="150"><template #default="{row}">{{formatDateTime(row.created_at_ms||null,locale)}}</template></ElTableColumn>
 </AppTable>
</template>
