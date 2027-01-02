<script setup lang="ts">
import {computed,inject,ref} from 'vue';
import {ElAlert,ElButton,ElCheckbox,ElInput,ElOption,ElSelect} from 'element-plus';
import {uiText as t} from '@shared/uiText';
import {adminContext} from '../context';
import {displayValue,networkPlan,vixenProfile,type Values,type Inspection,type Snapshot} from './linux';
const props=defineProps<{id?:string;inspectHost?:(name:string)=>Promise<Inspection>;saved?:any}>();
const emit=defineEmits<{busy:[value:boolean];plan:[value:unknown]}>();
const session=inject(adminContext)!;
const url='/nodes/'+encodeURIComponent(props.id||'')+'/linux-settings';
const info=ref<Inspection>(),snapshot=ref<Snapshot>();
const draft=ref<Values>({}),selected=ref('system'),confirmed=ref(false),busy=ref(false);
const result=ref(''),error=ref(''),warnings=ref<string[]>([]);
const profile=computed(()=>snapshot.value&&vixenProfile(snapshot.value,selected.value==='800'?800:1500));
const selectedProfile=ref<Values>();
const changes=computed(()=>snapshot.value&&networkPlan(snapshot.value,draft.value,selectedProfile.value));
const disable=computed(()=>selected.value==='disable');
const canApply=computed(()=>confirmed.value&&!info.value?.pending&&!!changes.value&&(disable.value||Object.keys(changes.value).length>0));
function setBusy(state:boolean){busy.value=state;emit('busy',state)}
function choose(mode:string){
  selected.value=mode;confirmed.value=false;
  selectedProfile.value=['800','1500'].includes(mode)?profile.value:undefined;
  const fields:Values={};
  for(const [group,items] of Object.entries(snapshot.value?.values||{})){
    fields[group]={};
    for(const [key,value] of Object.entries(items)){
      const recommended=mode==='buffers'&&group==='buffers'?Math.max(Number(value),info.value!.socket.requested):
        selectedProfile.value?.[group]?.[key];
      fields[group]![key]=displayValue(key,recommended??value);
    }
  }
  draft.value=fields;
}
async function inspect(name=''){
  error.value='';confirmed.value=false;snapshot.value=undefined;info.value=undefined;
  setBusy(true);
  try{
    const response=props.inspectHost?await props.inspectHost(name):await session.json<Inspection>(url+'?interface='+encodeURIComponent(name));
    info.value=response;
    const {pending,active,socket,ambiguous,...rest}=response;
    if(!ambiguous){snapshot.value=rest;choose('system')}
  }catch{error.value=t('Cannot inspect Linux network settings')}
  finally{setBusy(false)}
}
async function apply(){
  if(!canApply.value||!snapshot.value)return;
  if(props.inspectHost){
    emit('plan',{interface:snapshot.value.interface,snapshot:snapshot.value,confirmed:true,changes:changes.value,disable:false});
    confirmed.value=false;return
  }
  setBusy(true);result.value='';warnings.value=[];error.value='';
  const name=snapshot.value.interface;
  try{
    const data=await session.json<{warnings:string[]}>(url,{method:'POST',body:{interface:name,snapshot:snapshot.value,confirmed:true,changes:changes.value,disable:disable.value}});
    result.value=disable.value?t('Current values stay in effect until reboot.'):t('Connection verified. Review the actual values below.');
    warnings.value=data.warnings||[];
    await inspect(name);
  }catch(e){
    error.value=e instanceof Error?t(e.message):t('Network recovery unconfirmed. Verify the host before retrying.');
    snapshot.value=undefined;
  }finally{setBusy(false);confirmed.value=false}
}
</script>
<template>
  <section class="network-panel" @keydown.enter.stop.prevent>
    <ElAlert :closable="false" type="warning" :title="t('Changes affect every service on this VPS and can interrupt connectivity. The host rolls back after 120 seconds without confirmation.')" />
    <template v-if="inspectHost && saved">
      <strong>{{t('Selected')}} · {{saved.interface}}</strong>
      <p v-for="(fields,name) in saved.changes" :key="name">{{name}} · <span v-for="(v,k) in fields" :key="k">{{k}} = {{k==='gro_flush_timeout'?Number(v)/1000+' µs':v}} </span></p>
      <ElButton @click="emit('plan',undefined)">{{t('Remove from installation plan')}}</ElButton>
    </template>
    <div class="toolbar">
      <ElButton :loading="busy" @click="inspect()">{{ t('Read host settings') }}</ElButton>
      <ElSelect v-if="info" :disabled="busy" :model-value="info.interface" :placeholder="t('Choose a physical interface')" @change="inspect">
        <ElOption v-for="name in info.interfaces" :key="name" :label="name" :value="name"/>
      </ElSelect>
    </div>
    <ElAlert v-if="error" :closable="false" type="error" :title="error"/>
    <ElAlert v-if="result" :closable="false" :type="warnings.length?'warning':'success'" :title="result"/>
    <p v-if="warnings.length">{{ t('Groups rolled back') }} · {{ warnings.join(', ') }}</p>
    <template v-if="snapshot && info">
      <strong>{{snapshot.driver}} · Linux {{snapshot.kernel}} · MTU {{snapshot.mtu}} · {{snapshot.cpus}} vCPU · {{t('Queue limit')}} {{snapshot.max_queues||'—'}}</strong>
      <p>{{t('New UDP socket, requested / effective RX / TX in bytes')}} · {{info.socket.requested}} / {{info.socket.receive}} / {{info.socket.send}}. {{t('Existing sockets need to be reopened to use higher limits.')}}</p>
      <ElSelect :model-value="selected" :disabled="busy" @change="choose">
        <ElOption value="system" :label="t('System settings')"/>
        <ElOption value="buffers" :label="t('Raise socket limits if needed')"/>
        <ElOption value="balance" disabled :label="t('Balance · Go only, incomplete evidence')"/>
        <ElOption value="800" :disabled="!profile" :label="t('CPU savings · 800 µs')"/>
        <ElOption value="1500" :disabled="!profile" :label="t('Maximum CPU savings · 1500 µs')"/>
        <ElOption value="manual" :label="t('Manual')"/>
        <ElOption v-if="info.active && !inspectHost" value="disable" :label="t('Remove persistent settings')"/>
      </ElSelect>
      <p v-if="disable">{{t('Current values stay in effect until reboot.')}}</p>
      <p v-if="selected==='800'||selected==='1500'">{{t('Vixen, Shoes S12, 1 vCPU, VirtIO, UDP 1350 B without Salamander. Results on this build may differ.')}}
        {{selected==='800'?t('Download 269.95 Mbps, CPU 1.162 s/Gbit, loss up to 0.0127%, echo p95/p99 5.41/7.37 ms. Upload and data latency remain unconfirmed.'):t('Three minutes per direction. Upload / download in Mbps 324.67 / 269.89, CPU in s/Gbit 0.829 / 1.118, loss up to 0.0971% / 0.0379%. Echo p95/p99 in ms 7.19/16.50 and 8.95/11.20. Separate 350 Mbps test increased data p99 from 108 to 147 ms. Data p95 unavailable.')}}
      </p>
      <div class="scroll"><table>
        <thead><tr><th>{{t('Parameter')}}</th><th>{{t('Actual')}}</th><th>{{t('Persistent')}}</th><th>{{t('Suggested')}}</th><th>{{t('Selected')}}</th></tr></thead>
        <tbody v-for="(fields,group) in draft" :key="group">
          <tr v-for="(_,key) in fields" :key="key">
            <td>{{key}}{{key==='gro_flush_timeout'?' (µs)':''}}</td>
            <td>{{displayValue(key,snapshot.values[group]?.[key])}}</td>
            <td>{{displayValue(key,info.active?.[group]?.[key])}}</td>
            <td>{{displayValue(key,group==='buffers'?Math.max(Number(snapshot.values[group]?.[key]),info.socket.requested):['800','1500'].includes(selected)?profile?.[group]?.[key]:undefined)}}</td>
            <td><ElInput v-model="fields[key]" :disabled="busy||disable||snapshot.fixed.includes(key)||(group==='queues'&&snapshot.driver!=='virtio_net')" :aria-label="key" @input="confirmed=false;selected='manual'"/></td>
          </tr>
        </tbody>
      </table></div>
      <ElAlert v-if="info.pending" :closable="false" type="warning" :title="t('Another network change is pending.')"/>
      <ElAlert v-if="!changes" :closable="false" type="error" :title="t('Invalid network plan')"/>
      <ElCheckbox v-model="confirmed" :disabled="busy">{{t('I confirm the selected host changes')}}</ElCheckbox>
      <ElButton :disabled="!canApply||busy" @click="apply">{{t(inspectHost?'Include in installation plan':'Apply Linux settings separately')}}</ElButton>
    </template>
  </section>
</template>
<style scoped>
.network-panel{display:grid;gap:14px;min-width:0;margin-block:16px}
.toolbar{display:flex;flex-wrap:wrap;gap:10px}.toolbar .el-select{width:260px}
.scroll{overflow:auto}table{width:100%;text-align:left;border-collapse:collapse}
td,th{padding:8px 12px;border-bottom:1px solid var(--el-border-color-lighter)}
td:last-child{min-width:110px}.network-panel p{margin:0;line-height:1.55}
</style>
