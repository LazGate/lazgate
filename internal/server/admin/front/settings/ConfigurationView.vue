<script setup lang="ts">
import { computed } from 'vue';
import { uiText } from '@shared/uiText';
import { operationKind } from '../nodes/operationProgress';
import { configurationRows, type Configuration } from './configuration';
import { amneziaSections } from './amnezia';
import { hysteriaSections, outboundFields } from './hysteria';
import { masqueSections } from './masque';

const props = defineProps<{view: Configuration; heading?:string; result?:boolean}>();
const protocol = computed(() => props.view.kind.split('.')[0] ?? '');
const protocols: Record<string,string> = {hysteria2:'Hysteria2',amneziawg:'AmneziaWG',masque:'MASQUE'};
const sections = computed(() => protocol.value === 'amneziawg' ? amneziaSections : protocol.value === 'masque' ? masqueSections : hysteriaSections);
const labels: Record<string,string> = {
  ssh_port:'SSH port', ssh_host:'SSH', region:'Region', endpoint_port:'Public UDP port', endpoint_host:'Public address',
  outgoing_ipv6:'Allow outbound IPv6', enable_ufw:'Enable UFW if it is disabled', bootstrap_user:'Username',
  bootstrap_password:'Password set', allow_package_upgrade:'Allow system package upgrades', ddns:'DDNS',
  file_set_id:'Masquerade files', subdomain:'Subdomain', ip_mode:'IP version', ipv4:'IPv4', ipv6:'IPv6',
  id:'ID',entry_id:'DDNS ID', plan_id:'Plan ID', entry_name:'DDNS', expected_records:'Expected records',
  host_id:'VPS ID',node_id:'Server ID',node_ids:'Servers',installation_id:'Installation ID',name:'Name',
  from:'Before',target:'Target',stops:'Services to stop',versions:'Versions',version:'Version',
  components:'Components',component:'Component',network:'Network',addresses:'Addresses',region_code:'Region',
  servers:'Servers',configuration:'Configuration',confirmed:'Confirmed results',restored:'Previous settings restored',
  applied:'Applied settings',installed:'Installed configuration',cleanup_stages:'Cleanup stages',
  remove_registration:'Remove panel registration',service_name:'Service',policy:'Routing policy',
  resources:'Resources',account:'Account',shared:'Shared resources',vps_cleanup:'VPS cleanup',protocol:'Protocol',
  settings:'Settings',zone:'Zone',desired:'Requested records',observed:'Observed records',plan:'DNS plan',
  release_version:'Release version',architecture:'Architecture',allow_upgrade:'Allow system package upgrades',
};
const groups = computed(() => {
  const fields = sections.value.flatMap(s => s.fields.map(field => ({...field,group:s.title})));
  return configurationRows(props.view).flatMap(row => {
    const {view} = props;
    if (row.path === 'settings.listen_port' && view.requested.endpoint_port === row.value &&
        (!view.before || view.before.endpoint_port === row.before)) return [];
    const path = protocol.value === 'amneziawg' ? row.path.replace(/^settings\./,'') : row.path;
    const outbound = /^settings\.outbounds\.(\d+)\./.exec(path);
    const outboundField = outbound && outboundFields(Number(outbound[1])).find(f => f.path === path);
    const field = fields.find(f => f.path === path || path.startsWith(f.path+'.'));
    const suffix = field ? path.slice(field.path.length).replace(/^\./,'') : '';
    const words = (s:string) => s.split('.').map(k => uiText(labels[k] ?? k.replaceAll('_',' '))).join(' · ');
    const label = outboundField ? uiText('Outbound')+' '+(Number(outbound![1])+1)+' · '+uiText(outboundField.label)
      : field ? uiText(field.label)+(suffix ? ' · '+words(suffix) : '') : words(path);
    return [{...row, label,group:field?.group ?? 'General settings',order:field ? fields.indexOf(field) : -1}];
  }).sort((a,b) => a.order-b.order);
});
function sectionsFor(changed:boolean) {
  const result = new Map<string, typeof groups.value>();
  for (const row of groups.value.filter(r => r.changed === changed)) {
    if (!result.has(row.group)) result.set(row.group,[]);
    result.get(row.group)!.push(row);
  }
  return [...result];
}
function display(value:unknown) {
  if (value == null || value === '') return '—';
  if (typeof value === 'boolean') return uiText(value ? 'Yes' : 'No');
  if (value === 'auto') return uiText('Automatic');
  return typeof value === 'object' ? JSON.stringify(value) : String(value);
}
</script>
<template>
  <section class="configuration">
    <h3 v-if="!result">{{ protocols[protocol] ?? operationKind(view.kind) }} · {{ view.name }}
      <small v-if="view.requested.ssh_host">SSH {{ view.requested.ssh_host }}:{{ view.requested.ssh_port }}</small>
    </h3>
    <details v-if="!result && (view.node_id || view.installation_id || view.service)"><summary>{{ uiText('Object details') }}</summary>
      <dl><template v-for="[label,value] in [['Server ID',view.node_id],['Instance ID',view.instance_id],['Installation ID',view.installation_id],['Service',view.service]]" :key="label">
        <template v-if="value"><dt>{{ uiText(label!) }}</dt><dd>{{ value }}</dd></template>
      </template></dl>
    </details>
    <h4>{{ uiText(heading ?? 'Parameters') }}</h4>
    <p v-if="!groups.some(r => r.changed)">{{ uiText(view.before ? 'No changes' : 'Default settings') }}</p>
    <component v-for="changed in (result ? [true] : [true,false])" :key="String(changed)" :is="changed ? 'div' : 'details'">
      <summary v-if="!changed">{{ uiText('Other parameters') }}</summary>
      <section v-for="[title,rows] in sectionsFor(changed)" :key="title">
        <h5>{{ uiText(title) }}</h5>
        <dl><template v-for="row in rows" :key="row.path"><dt>{{ row.label }}</dt>
          <dd><template v-if="view.before && changed">{{ display(row.before) }} → </template>{{ row.privateChange && row.value ? uiText('Changed') : display(row.value) }}</dd>
        </template></dl>
      </section>
    </component>
  </section>
</template>
<style scoped>
dl {display:grid;grid-template-columns:minmax(8em,1fr) 2fr;gap:.45rem 1rem}
dd {margin:0;white-space:pre-wrap;overflow-wrap:anywhere}
summary {cursor:pointer}
</style>
