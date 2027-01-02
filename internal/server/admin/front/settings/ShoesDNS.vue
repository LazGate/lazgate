<script setup lang="ts">
import {computed} from 'vue';
import {ElAlert,ElButton,ElFormItem,ElInput,ElInputNumber,ElOption,ElSelect} from 'element-plus';
import {uiText as t} from '@shared/uiText';
import type {SettingsModel} from './model';
const props=defineProps<{model:SettingsModel;errors:Record<string,string>}>();
interface Resolver {
 url:string;server_name?:string;bootstrap_url?:string;ip_strategy?:string;
 timeout_secs?:number;connect_timeout_secs?:number;attempts?:number;native_cache_secs?:number;
}
const entries=computed<Resolver[]>(()=>props.model.settings.dns??[]);
function publish(next:Resolver[]){
  props.model.settings.dns=next;
  props.model.dns_json=JSON.stringify(next);
}
function remove(index:number){publish(entries.value.filter((_,i)=>i!==index))}
function change(index:number,key:keyof Resolver,value:unknown){
  const next=entries.value.slice();
  const entry:Resolver={...next[index]!,[key]:value==null||value===''&&key!=='url'?undefined:value};
  if(key==='url'){
    if(entry.url!=='system')delete entry.native_cache_secs;
    else{delete entry.bootstrap_url;delete entry.connect_timeout_secs;delete entry.ip_strategy;delete entry.attempts}
    if(!/^(tls|https):\/\//.test(entry.url))delete entry.server_name;
  }
  next[index]=entry;publish(next);
}
const strategies=['ipv4_only','ipv6_only','ipv4_and_ipv6','ipv4_then_ipv6','ipv6_then_ipv4'];
</script>
<template>
  <div class="settings-field-wide resolver-list">
    <ElAlert :closable="false" :title="t('An empty list uses the system resolver with a 60-second cache.')" type="info" />
    <template v-for="(row, i) in entries" :key="i">
    <div class="settings-grid resolver">
      <ElFormItem :label="`DNS ${i+1}`">
        <ElInput :model-value="row.url" placeholder="system · udp · tcp · tls · https" @input="change(i,'url',$event)"/>
      </ElFormItem>
      <ElFormItem v-if="row.url!=='system'" :label="t('IP strategy')">
        <ElSelect clearable :model-value="row.ip_strategy" placeholder="ipv4_then_ipv6" @change="change(i,'ip_strategy',$event)">
          <ElOption v-for="item in strategies" :key="item" :label="item" :value="item"/>
        </ElSelect>
      </ElFormItem>
      <ElFormItem v-if="row.url.startsWith('tls:')||row.url.startsWith('https:')" label="SNI">
        <ElInput :model-value="row.server_name" @input="change(i,'server_name',$event)"/>
      </ElFormItem>
      <ElFormItem v-if="row.url!=='system'" :label="t('Bootstrap resolver')">
        <ElInput :model-value="row.bootstrap_url" placeholder="UDP DNS" @input="change(i,'bootstrap_url',$event)"/>
      </ElFormItem>
      <ElFormItem :label="t('timeout_secs')">
        <ElInputNumber :model-value="row.timeout_secs" :precision="0" :min="0" :max="4294967295" controls-position="right" @change="change(i,'timeout_secs',$event)"/>
      </ElFormItem>
      <ElFormItem v-if="row.url!=='system'" :label="t('attempts')">
        <ElInputNumber :model-value="row.attempts" :precision="0" :min="1" :max="4294967295" controls-position="right" @change="change(i,'attempts',$event)"/>
      </ElFormItem>
      <ElFormItem v-if="row.url!=='system'" :label="t('connect_timeout_secs')">
        <ElInputNumber :model-value="row.connect_timeout_secs" :precision="0" :min="0" :max="4294967295" controls-position="right" @change="change(i,'connect_timeout_secs',$event)"/>
      </ElFormItem>
      <ElFormItem v-if="row.url==='system'" :label="t('native_cache_secs')">
        <ElInputNumber :model-value="row.native_cache_secs" :precision="0" :min="0" :max="4294967295" controls-position="right" @change="change(i,'native_cache_secs',$event)"/>
      </ElFormItem>
      <ElButton @click="remove(i)">{{t('Remove DNS server')}}</ElButton>
    </div></template>
    <ElAlert v-if="errors.dns_json" type="error" :closable="false" :title="errors.dns_json"/>
    <ElButton @click="publish([...entries,{url:'system'}])">{{t('Add DNS server')}}</ElButton>
  </div>
</template>
<style scoped>
.resolver-list {display:grid;gap:14px}
.resolver {padding-block:12px;border-bottom:1px solid var(--el-border-color)}
.resolver-list .el-button{justify-self:start}
</style>
