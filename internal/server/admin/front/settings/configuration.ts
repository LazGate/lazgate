import schema from '../../../agent/operations/configview/fields.json';
import type { SettingsModel } from './model';

export interface Configuration {
  cleanup?:SettingsModel;
  changed_private?: string[];
  node_id?:string;
  instance_id?:string;
  installation_id?:string;
  service?:string;
  version: number;
  kind: string;
  name: string;
  requested: SettingsModel;
  before?: SettingsModel;
  defaults?: SettingsModel;
}
type Rule = string | Rule[] | { [key: string]: Rule };
function project(rule: Rule, value: any): any {
  if (rule === 'address') return typeof value === 'string' && /^(?:[a-z0-9.-]+|\[[a-f0-9:]+\]):\d{1,5}$/i.test(value) ? value : '';
  if (rule === 'presence') return typeof value === 'object' && value !== null ? Object.keys(value).length > 0 : Boolean(value);
  if (typeof rule === 'string') return ['boolean', 'number', 'string'].includes(typeof value) ? value : null;
  if (Array.isArray(rule)) return Array.isArray(value) ? value.map(item => project(rule[0]!, item)) : [];
  return Object.fromEntries(Object.entries(rule).filter(([key]) => value && key in value).map(([key, child]) => [key, project(child, value[key])]));
}
// Compare masked leaves while the editor still has the original values.
// Like the persisted snapshot, the review receives only their paths.
export function changedPrivatePaths(protocol: keyof typeof schema, before: SettingsModel, after: SettingsModel): string[] {
  const paths: string[] = [];
  function visit(rule: Rule, left: any, right: any, path: string) {
    if (typeof rule === 'string') {
      if (rule !== 'presence' || left === right) return;
      // Header maps compare by entries, independently of JSON property order.
      if (left && right && typeof left === 'object' && typeof right === 'object' &&
          Object.keys(left).length === Object.keys(right).length &&
          Object.keys(left).every(key => left[key] === right[key])) return;
      paths.push(path);
    } else if (Array.isArray(rule)) {
      for (let i = 0; i < Math.min(left?.length ?? 0, right?.length ?? 0); i++) {
        visit(rule[0]!, left[i], right[i], path+'.'+i);
      }
    } else {
      for (const [key, child] of Object.entries(rule)) {
        visit(child, left?.[key], right?.[key], path ? path+'.'+key : key);
      }
    }
  }
  if (protocol === 'amneziawg') visit(schema[protocol], before, after, '');
  else visit(schema[protocol], before.settings, after.settings, 'settings');
  return paths.sort();
}
const common: Record<string, Rule> = Object.fromEntries('endpoint_host endpoint_port region ssh_host ssh_port bootstrap_user allow_package_upgrade enable_ufw outgoing_ipv6 file_set_id'.split(' ').map(key => [key, 'value']));
common.bootstrap_password = 'presence';
const dns = Object.fromEntries('entry_id subdomain ip_mode ipv4 ipv6 plan_id adopt_existing'.split(' ').map(key => [key,'value']));
common.ddns = dns;
common.network = { outgoing_ipv6: 'value', ddns: dns };
export function reviewValues(protocol: keyof typeof schema, input: SettingsModel): SettingsModel {
  const values = project(common, input);
  if (!input.ddns && 'ddns' in input) values.ddns=null;
  if (input.network && !input.network.ddns) values.network.ddns=null;
  if ('public_domain' in input) values.endpoint_host = input.public_domain;
  if ('hysteria_port' in input) values.endpoint_port = input.hysteria_port;
  if (input.settings) values.settings = project(schema[protocol], input.settings);
  else if (protocol === 'amneziawg') Object.assign(values, project(schema.amneziawg, input));
  return values;
}
export function configurationRows(view: Configuration) {
  function flatten(value: SettingsModel, other: SettingsModel) {
    const rows = new Map<string, unknown>();
    function visit(path: string, value: any, peer: any) {
      if (Array.isArray(value)) {
        const items = [...value, ...(Array.isArray(peer) ? peer : [])];
        if (items.every(item => item === null || typeof item !== 'object')) {
          rows.set(path,value);
          return;
        }
        const identified = (list: any[]) => list.every(item => typeof item?.id === 'string' && item.id) &&
          new Set(list.map(item => item.id)).size === list.length;
        const byId = identified(value) && (!Array.isArray(peer) || identified(peer));
        value.forEach((item,index) => {
          const key = byId ? encodeURIComponent(item.id).replaceAll('.', '%2E') : index;
          visit(path+'.'+key,item,byId && Array.isArray(peer) ? peer.find((p:any) => p.id === item.id) : peer?.[index]);
        });
        return;
      }
      if (value !== null && typeof value === 'object' && Object.keys(value).length) {
        for (const [k,v] of Object.entries(value)) visit(path ? path+'.'+k : k, v, peer?.[k]);
      } else if (path && !(value && typeof value === 'object' && peer && typeof peer === 'object' && Object.keys(peer).length)) rows.set(path, value);
    }
    visit('', value, other);
    return rows;
  }
  const baseline = view.before ?? view.defaults ?? {};
  const requested = flatten(view.requested, baseline), reference = flatten(baseline,view.requested);
  const keys = view.before ? new Set([...requested.keys(), ...reference.keys()]) : requested.keys();
  return [...keys].map(path => {
    const value = requested.get(path), before = reference.get(path);
    const privateChange = view.changed_private?.includes(path) === true;
    return {path, value, before, privateChange, changed: privateChange || JSON.stringify(value) !== JSON.stringify(before)};
  });
}
