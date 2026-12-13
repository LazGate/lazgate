<script setup lang="ts">
import { computed } from 'vue';
import { uiText } from '@shared/uiText';
import { operationKind } from '../nodes/operationProgress';
import { configurationRows, type Configuration } from './configuration';
import { amneziaSections } from './amnezia';
import { hysteriaSections, outboundFields } from './hysteria';
import { masqueSections } from './masque';

const props = defineProps<{view: Configuration; heading?:string; result?:boolean; compact?:boolean}>();
const protocol = computed(() => props.view.kind.split('.')[0] ?? '');
const protocols: Record<string,string> = {hysteria2:'Hysteria2',amneziawg:'AmneziaWG',masque:'MASQUE'};
const sections = computed(() => protocol.value === 'amneziawg' ? amneziaSections : protocol.value === 'masque' ? masqueSections : hysteriaSections);
const labels: Record<string,string> = {
  node_name:'Name',exit_node_name:'Exit server',rotate:'Rotate keys',detach:'Detach cascade',remove_link:'Remove link',
  revision:'Revision',retention_days:'Retention period (days)',collection_interval_seconds:'Collection interval (seconds)',heartbeat_interval_seconds:'Heartbeat interval (seconds)',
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
const release = computed(() => ['release.vps','release.lazgate'].includes(props.view.kind));
const cascade = computed(() => props.view.kind.startsWith('cascade.'));
function technical(path:string) {
  if (props.result || props.heading) return false;
  if (release.value) return path !== 'activate_ufw' && !/^components\.\d+\.target$/.test(path);
  if (props.view.kind === 'agent.settings') return ['installation_id','revision'].includes(path);
  return cascade.value && ['node_id','exit_node_id','link_id','cascade_id'].includes(path);
}
const groups = computed(() => {
  const fields = sections.value.flatMap(s => s.fields.map(field => ({...field,group:s.title})));
  return configurationRows(props.view).flatMap(row => {
    const {view} = props;
    if (!props.result && cascade.value && ['rotate','detach','remove_link'].includes(row.path) && row.value !== true) return [];
    if (!props.result && cascade.value && ['node_id','exit_node_id'].includes(row.path)) {
      const nameKey = row.path.replace('_id','_name');
      if (!view.requested[nameKey] || (view.before && !view.before[nameKey]) ||
          (row.changed && view.before?.[nameKey] === view.requested[nameKey])) {
        return [{...row, label:uiText(row.path === 'node_id' ? 'Entry server' : 'Exit server'),group:'Servers',order:0}];
      }
    }
    if (!props.result && release.value) {
      if (row.path === 'activate_ufw') {
        if (row.value !== true) return [];
        return [{...row, changed:true, label:uiText('Enable UFW during this update'), group:'General settings', order:1}];
      }
      const target = /^components\.(\d+)\.target$/.exec(row.path);
      if (target) {
        const component = view.requested.components[Number(target[1])];
        const from = component.from;
        return [{...row, changed:from !== row.value, value:from ? from+' → '+display(row.value) : row.value,
          label:String(component.component), group:'Components', order:0}];
      }
      row.changed = false;
    }
    if (row.path === 'settings.listen_port' && view.requested.endpoint_port === row.value &&
        (!view.before || view.before.endpoint_port === row.before)) return [];
    const path = protocol.value === 'amneziawg' ? row.path.replace(/^settings\./,'') : row.path;
    const outbound = /^settings\.outbounds\.(\d+)\./.exec(path);
    const outboundField = outbound && outboundFields(Number(outbound[1])).find(f => f.path === path);
    const field = fields.find(f => f.path === path || path.startsWith(f.path+'.'));
    const suffix = field ? path.slice(field.path.length).replace(/^\./,'') : '';
    const words = (s:string) => s.split('.').map(k => uiText(labels[k] ?? k.replaceAll('_',' '))).join(' · ');
    const cascadeLabel = cascade.value && ({node_name:'Entry server',exit_node_name:'Exit server','policy.default':'Remaining traffic'}[path]
      || (/^policy\.rules\.\d+\.(kind|values|action)$/.test(path) ? uiText('Routing rules')+' · '+(Number(path.split('.')[2])+1)+' · '+words(path.split('.').at(-1)!) : ''));
    const label = cascadeLabel ? uiText(cascadeLabel) : outboundField ? uiText('Outbound')+' '+(Number(outbound![1])+1)+' · '+uiText(outboundField.label)
      : field ? uiText(field.label)+(suffix ? ' · '+words(suffix) : '') : words(path);
    return [{...row, label,group:field?.group ?? 'General settings',order:field ? fields.indexOf(field) : -1}];
  }).sort((a,b) => a.order-b.order);
});
function category(row:typeof groups.value[number]) {
  if (technical(row.path) && row.group !== 'Servers') return 'technical';
  return row.changed ? 'changes' : 'other';
}
function sectionsFor(section:string) {
  const result = new Map<string, typeof groups.value>();
  for (const row of groups.value.filter(r => category(r) === section)) {
    if (!result.has(row.group)) result.set(row.group,[]);
    result.get(row.group)!.push(row);
  }
  return [...result];
}
function display(value:unknown):string {
  if (value == null || value === '') return '—';
  if (Array.isArray(value)) return value.length ? value.map(display).join(', ') : uiText('Empty');
  if (typeof value === 'boolean') return uiText(value ? 'Yes' : 'No');
  if (cascade.value && (value === 'tunnel' || value === 'direct')) return uiText(value === 'tunnel' ? 'Through the exit server' : 'Direct');
  if (value === 'auto') return uiText('Automatic');
  return typeof value === 'object' ? JSON.stringify(value) : String(value);
}
</script>
<template>
  <section class="configuration">
    <h3 v-if="!result && !compact">{{ protocols[protocol] ?? operationKind(view.kind) }} · {{ view.name }}
      <small v-if="view.requested.ssh_host">SSH {{ view.requested.ssh_host }}:{{ view.requested.ssh_port }}</small>
    </h3>
    <details v-if="!result && (view.node_id || view.installation_id || view.service)"><summary>{{ uiText('Object details') }}</summary>
      <dl><template v-for="[label,value] in [['Server ID',view.node_id],['Instance ID',view.instance_id],['Installation ID',view.installation_id],['Service',view.service]]" :key="label">
        <template v-if="value"><dt>{{ uiText(label!) }}</dt><dd>{{ value }}</dd></template>
      </template></dl>
    </details>
    <h4>{{ uiText(heading ?? (!view.before && !view.defaults && !release && !result ? 'Requested parameters' : 'Parameters')) }}</h4>
    <p v-if="!groups.some(r => category(r) === 'changes')">{{ uiText(view.before ? 'No changes' : 'Default settings') }}</p>
    <component v-for="section in (result ? ['changes'] : ['changes','other','technical']).filter(s => sectionsFor(s).length)" :key="section" :is="section === 'changes' ? 'div' : 'details'">
      <summary v-if="section !== 'changes'">{{ uiText(section === 'technical' ? 'Operation details' : 'Other parameters') }}</summary>
      <section v-for="[title,rows] in sectionsFor(section)" :key="title">
        <h5>{{ uiText(title) }}</h5>
        <dl><template v-for="row in rows" :key="row.path"><dt>{{ row.label }}</dt>
          <dd><template v-if="view.before && section === 'changes'">{{ display(row.before) }} → </template>{{ row.privateChange && row.value ? uiText('Changed') : display(row.value) }}</dd>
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
