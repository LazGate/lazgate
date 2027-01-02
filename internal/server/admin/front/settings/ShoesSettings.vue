<script setup lang="ts">
import { computed, inject, ref, watch } from 'vue';
import { regionOptions } from '@shared/region';
import { useI18n } from '@shared/i18n';
import { adminContext } from '../context';
import { useRoute } from 'vue-router';
import { ElAlert, ElButton, ElSelect, ElOption, ElFormItem } from 'element-plus';
import { uiText } from '@shared/uiText';
import SettingField from './SettingField.vue';
import { shoesSections } from './shoes';
import ShoesDNS from "./ShoesDNS.vue";
import ByteSize from './ByteSize.vue';
import { get, set, randomSecret, type SettingsModel } from './model';
const props=defineProps<{model:SettingsModel;active:string;errors:Record<string,string>}>();
const {locale}=useI18n();
const session=inject(adminContext)!;
const route=useRoute();
const countries=computed(()=>regionOptions(JSON.parse(document.getElementById('country-codes')?.textContent||'[]'),locale.value));
const failed=ref(false);
async function loadFragments(){
  const target=props.model;
  failed.value=false;
  try {
    const data=await session.json<{acl_yaml:string;outbound_yaml:string}>(`/nodes/${encodeURIComponent(String(route.params.id))}/shoes-settings?read_fragments=1`,{method:'POST',body:{}});
    if(props.model!==target)return;
    if(target.acl_set)target.settings.acl_yaml=data.acl_yaml;
    if(target.outbound_set)target.settings.outbound_yaml=data.outbound_yaml;
    target.fragments_loaded=true;
  }catch{failed.value=true}
}
function benchmark(entry:boolean){
  Object.assign(props.model.settings.windows,{quic_send_window:(entry?1:4)*1048576,quic_receive_window:(entry?4:2)*1048576,quic_stream_window:1048576});
  if(entry)Object.assign(props.model.settings.client,{datagram_tx_queue:262144,datagram_rx_queue:262144});
  Object.assign(props.model.settings,{algorithm:'abcgh',stream_policy:'adaptive',datagram_tx_queue:1048576,datagram_rx_queue:262144});
}
const byteField=(path:string)=>/\.(?:quic_(?:send_window|receive_window|stream_window|socket_buffer|memory_bytes|dns_memory_bytes)|datagram_(?:tx|rx)_queue)$/.test(path);
watch(()=>props.model.web_enabled,enabled=>{if(enabled&&!props.model.settings.masquerade.content)void sonnet(true)});
async function sonnet(onlyEmpty=false){
  const m=props.model.settings.masquerade;
  const choices=(await import('./sonnets.json')).default.filter(s=>s!==m.content);
  if(onlyEmpty&&m.content)return;
  m.content=choices[Math.floor(Math.random()*choices.length)];
}
</script>
<template>
  <div class="settings-grid">
    <slot v-if="active==='main'" name="main-endpoint"/>
    <template v-if="active==='routing'">
      <ElFormItem :label="uiText('Block access to IP addresses in selected countries')" class="settings-field-wide">
        <ElSelect v-model="model.settings.blocked_countries" multiple clearable filterable>
          <ElOption v-for="c in countries" :key="c.value" :value="c.value" :label="c.label"/>
        </ElSelect>
      </ElFormItem>
      <ElButton v-if="(model.acl_set||model.outbound_set)&&!model.fragments_loaded" @click="loadFragments">{{ uiText('Load saved rules and outbound groups') }}</ElButton>
      <ElAlert v-if="failed" type="error" :title="uiText('Could not load routing settings')"/>
    </template>
    <template v-if="active==='windows'">
      <ElButton @click="benchmark(true)">{{ uiText('Apply F66 entry settings') }}</ElButton>
      <ElButton @click="benchmark(false)">{{ uiText('Apply F66 exit settings') }}</ElButton>
    </template>
    <template v-for="field in shoesSections.find(s=>s.id===active)?.fields" :key="field.path">
      <template v-if="$slots['main-endpoint'] && ['endpoint_host','endpoint_port'].includes(field.path)"/>
      <ShoesDNS v-else-if="field.path==='dns_json'" :model="model" :errors="errors"/>
      <SettingField v-else-if="byteField(field.path)" :model="model" :field="field" :errors="errors">
        <template #control>
          <ByteSize :value="get(model,field.path)" :label="uiText(field.label)" :placeholder="uiText(field.path==='settings.global.quic_memory_bytes'?'Unlimited':active==='global'?'Default':'Inherit')" @change="set(model,field.path,$event)"/>
        </template>
      </SettingField>
      <SettingField v-else :model="model" :field="field" :errors="errors"/>
      <ElButton v-if="field.path==='settings.salamander' && model.obfs_enabled" @click="model.settings.salamander=randomSecret()">{{ uiText('Generate password') }}</ElButton>
      <ElButton v-if="field.path==='settings.masquerade.content' && model.web_enabled" @click="sonnet()">{{ uiText('Choose a random sonnet') }}</ElButton>
    </template>
  </div>
  <ElAlert v-if="active==='global'" type="info" :closable="false" :title="uiText('Empty admission limits are unlimited. QUIC allows 4096 bidirectional streams per connection by default. Windows default to 2 MiB send, 2 MiB receive and 256 KiB per stream.')"/>
  <ElAlert v-if="active==='performance'" :closable="false" type="info" :title="uiText('Zero selects automatic sizing. Workers follow available CPUs and endpoints follow workers.')"/>
  <ElAlert v-if="active==='main'" :closable="false" type="info" :title="uiText('Shoes accepts the current terms of the certificate authority when requesting a certificate.')"/>
  <ElAlert v-if="active==='web' && model.web_enabled && model.obfs_enabled" :closable="false" type="warning" :title="uiText('Browsers cannot use HTTP/3 directly on a Salamander port.')"/>
  <ElAlert v-if="active==='windows'" :closable="false" type="info" :title="uiText('Leave a field empty to inherit its global value.')"/>
</template>
