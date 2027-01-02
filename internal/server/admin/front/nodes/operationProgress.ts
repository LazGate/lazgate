import type { Configuration } from '../settings/configuration';
import { message } from '@shared/uiText';
import { uiText, serverMessage } from '@shared/uiText';
import { serviceName } from '@shared/serviceName';

export interface OperationStep { attempt_id?: string | null; type: string; state: string; reason?: string; completed_at_ms: number }
export interface OperationAction { history?: OperationAction[]; stageAttempt?: string; attempt_id?: string | null; full_output?: boolean; kind?: string; http_status?: number; host?: string; command?: string; output?: string; truncated?: boolean; name?: string; id: string; step: string; executor: string; state: string; started_at_ms: number; finished_at_ms?: number; exit_code?: number }
export interface Operation {
 input_settings_url?: string;
 reinstallation?: {available: boolean; reason?: string};
 continuation?: {available: boolean; reason?: string};
 attempt_id?: string | null;
 attempts?: {confirmed_by?:Record<string,number>; source_operation_id?:string; configuration?:Configuration; outcome?:string; confirmed?:Record<string,unknown>; id: string; number: number; started_at_ms: number; step: string}[];

 wait_reason?: string; retry_at_ms?: number;
 cleanup_operation_id?: string | null;
 cancel_requested?: boolean;
  actions?: OperationAction[];
	planned_steps?: string[];
  cascade_id?: string;
  id: string; node_id: string; node_name: string; kind: string; state: string; current_step: string;
  started_at_ms: number; finished_at_ms?: number; steps?: OperationStep[];
}
export function operationTarget(op: Pick<Operation, 'kind' | 'node_name'>) {
  return op.kind === 'release.lazgate' && op.node_name === 'LazGate' ? serviceName.value : op.node_name;
}
export const inProgress = (state: string) => ['running', 'waiting', 'restoring'].includes(state);
export const operationState = (state: string) => uiText(({ unknown: 'Result unknown', cancelled: "Cancelled", running: "In progress", waiting: "Awaiting server confirmation", done: message("Completed", "operation"), applied: "Done", failed: "Error", expired: "Timed out", restoring: "Restoring", restored: "Previous settings restored", restore_failed: "Restore failed" }[state] || state));
export const operationKind = (kind: string) => kind.endsWith('.reinstall') ? (kind === 'cascade.reinstall' ? 'Очистка и переустановка каскада' : 'Очистка и переустановка VPN') : uiText(({
  'firewall.transit.reconcile': 'Актуализация маршрутов UFW',
  'release.vps': 'Server component update', 'release.lazgate': 'Panel update',
  'node.resume': message("Returning to service", "operation"),
	'cascade.update':"Cascade routing",
  'agent.settings': "VPN statistics and health check settings",
  'shoes.release':'Update Shoes', 'shoes.install': "Install Shoes", 'shoes.restart': "Restart Shoes", 'shoes.update': "Update Shoes", 'shoes.addresses.update':"Shoes IP address change",
  'masque.install': "Install MASQUE" , 'masque.restart': "Restart MASQUE", 'masque.update': "Update MASQUE",
  'hysteria2.install': "Hysteria2 installation", 'amneziawg.install': "AmneziaWG installation",
  'hysteria2.update': "Update Hysteria2", 'amneziawg.update': "Update AmneziaWG",
  'hysteria2.addresses.update': "Hysteria2 IP address change", 'amneziawg.addresses.update': "AmneziaWG IP address change",
  'hysteria2.uninstall': "VPN cleanup",
  'vpn.cleanup': "VPN cleanup",
  'vpn.cleanup.adopt': "Prepare legacy cleanup",
  'hysteria2.restart': "Restart Hysteria2", 'amneziawg.restart': "Restart AmneziaWG",
}[kind] || kind));

const plans: Record<string, string[]> = {
  'vpn.cleanup': ['hysteria.uninstall.cleanup'],
  'vpn.cleanup.adopt': ['vpn.cleanup.adopt'],
  'node.resume': ['connect','network','dns','dns_wait','cascade_prepare','apply','agent_settings','credentials','cascade','verify'].map(s=>`resume.${s}`),
	'cascade.update':['prepare','credentials','wait_credentials','apply','verify','publish','cleanup'].map(s=>`cascade.${s}`),
  'shoes.install': ['shoes.install.bootstrap', 'install.system_packages', ...['addresses','dns','binary','dns_wait','ufw_rules','config','register','agent','start','wait_agent','certificate','verify'].map(s=>'shoes.install.'+s)],
  'shoes.release':['node.restart'], 'shoes.restart':['node.restart'],
  'masque.install': ['masque.install.bootstrap', 'install.system_packages', ...['addresses', 'dns', 'binary', 'dns_wait', 'ufw_certificate', 'certificate', 'ufw_rules', 'config', 'register', 'agent', 'start', 'verify', 'wait_agent'].map(s => `masque.install.${s}`)],
  'masque.restart': ['node.restart'],
  'hysteria2.install': ['hysteria.install.bootstrap', 'install.system_packages', ...['addresses', 'dns', 'install_or_detect', 'dns_wait', 'ufw_certificate', 'certificate', 'ufw_rules', 'write_config', 'register_node', 'install_agent', 'start_service', 'verify', 'wait_agent', 'done'].map(s => `hysteria.install.${s}`)],
  'amneziawg.install': ['awg.install.bootstrap', 'install.system_packages', ...['addresses', 'dns', 'prepare', 'launch', 'poll', 'ufw_rules', 'handoff', 'register', 'agent', 'verify', 'wait_agent', 'apply_settings', 'dns_wait', 'done'].map(s => `awg.install.${s}`)],
  'hysteria2.update': ['settings.check','settings.network','settings.dns','settings.dns_wait','settings.apply','settings.cleanup_dns','settings.publish'],
  'masque.update': ['settings.check','settings.network','settings.dns','settings.dns_wait','settings.apply','settings.cleanup_dns','settings.publish'],
  'amneziawg.update': ['settings.check','settings.network','settings.dns','settings.dns_wait','settings.apply','settings.cleanup_dns','settings.publish'],
  'hysteria2.restart': ['node.restart'], 'amneziawg.restart': ['node.restart'],
  'firewall.transit.reconcile': ['firewall.transit.reconcile'],
  'agent.settings': ['agent.settings.apply'],
};
const labels: Record<string, string> = {
  cascade_prepare: "Preparing linked cascades", tunnel_apply: "Updating outgoing tunnels", tunnel_verify: "Checking outgoing tunnels", routing_apply: "Updating routing", routing_verify: "Checking routing", cascade_cleanup: "Finalizing cascade updates",
  connect: "Check server connection", credentials: "Connection synchronization", cascade: "Apply saved routes", agent_settings: "Applying VPN statistics and health check settings",
  binary: "Install MASQUE", certificate: "Issue TLS certificate", config: "Configure MASQUE", start: "Starting VPN",
  network:"Checking server networking",cleanup_dns:"Removing previous DNS records",
  addresses: "Detecting public addresses", dns: "Creating DNS records", dns_wait: "Checking DNS records",
  ufw_activation: "UFW activation", ufw_certificate: "UFW rules for certificates", ufw_rules: "VPN firewall rules", system_packages: "System packages and reboot", bootstrap: "Preparing SSH access", prepare: "Preparing the server",
  install_or_detect: "Hysteria2 installation", write_config: "Configuring Hysteria2",
  register_node: "Registering the server", register: "Registering the server",
  install_agent: "Configuring server management", agent: "Configuring server management",
  start_service: "Starting VPN", verify: "Checking VPN", wait_agent: "Checking service connectivity",
  done: "Finishing", launch: "Starting the installer", poll: "AmneziaWG installation",
  handoff: "Configure and start the Amnezia network interface", apply_settings: "Applying AmneziaWG settings",
  check: "Settings checks", apply: "Applying and checking VPN", publish: "Publishing client configurations",
  rollback: "Restoring and checking VPN", restart: "VPN restart",
};
plans['shoes.update']=plans['hysteria2.update']!;
plans['shoes.addresses.update']=plans['shoes.update']!.filter(step=>step!=='settings.check');
plans['hysteria2.addresses.update']=plans['hysteria2.update']!.filter(step=>step!=='settings.check');
plans['amneziawg.addresses.update']=plans['amneziawg.update']!.filter(step=>step!=='settings.check');
const cascadeLabels:Record<string,string>={ufw_rules:'Cascade firewall rules',prepare:"Preparing cascade",credentials:"Creating credentials",wait_credentials:"Waiting for the exit server to confirm credentials",tunnel:"Updating the outgoing tunnel",tunnel_verify:"Checking the outgoing tunnel",routing_verify:"Checking routing",apply:"Applying routes",verify:"Checking cascade connectivity",publish:"Saving cascade",cleanup:"Finalizing the cascade update",rollback:"Restoring cascade"};
const stageLabels: Record<string,string> = {compiler:'Preparing the compiler',system:'System upgrade',dependencies:'VPN packages and dependencies',prepare:'Preparing VPN sources',build:'Building VPN',install:'Installing VPN'};
const releaseLabels: Record<string,string> = {
  'awg.install.ufw_rules':'Configure UFW for incoming AmneziaWG connections and forwarding',
  'shoes.install.binary':'Install Shoes','shoes.install.config':'Configure Shoes','shoes.install.ufw_rules':'Configure the Shoes firewall','shoes.install.linux':'Apply Linux network settings',
  'masque.install.ufw_rules':'Configure UFW for incoming MASQUE connections and forwarding',
  'hysteria.install.ufw_rules':'Configure UFW for incoming Hysteria2 connections',
  'cascade.ufw_rules':'Configure UFW for cascade forwarding',
  'settings.routing_ufw':'Configure UFW for cascade forwarding',
  'release.resume':'Resuming the update','release.ufw':'UFW activation','firewall.transit.reconcile':'Актуализация маршрутов UFW','cascade.reinstall.prepare':'Подготовка переустановки каскада','cascade.reinstall.cleanup_ufw':'Cascade firewall rules','cascade.reinstall.cleanup_routing':'Очистка маршрутов каскада','cascade.reinstall.cleanup_tunnel':'Очистка туннеля каскада','reinstall.cascade_prepare':'Подготовка восстановления каскадов','reinstall.cascade_apply':'Восстановление каскадных связей','reinstall.access':'Сохранение управляющего доступа','reinstall.cleanup':'Очистка для переустановки','reinstall.verify_access':'Проверка нового SSH-соединения','operation.marker.finish':'Finalizing the operation marker on the server','release.admission':'Checking the approved update plan','release.not_started':'Исполнитель не запущен — можно продолжить подготовку','release.launch':'Preparing artifacts and launching executor','release.observe':'Executing and verifying components','release.confirm':'Confirming update result','release.ack':'Completing update'};
export const stepName = (type: string): string => type.startsWith('reinstall.run.') ? `Установка · ${stepName(type.slice(14))}` : uiText(releaseLabels[type] || (type === 'hysteria.uninstall.cleanup' ? "VPN cleanup" : type === 'vpn.cleanup.adopt' ? "Prepare legacy cleanup" : type.startsWith('provision.') ? stageLabels[type.slice(10).replace(/^cascade-amnezia-/, '')] || type : type.startsWith('cascade.') ? cascadeLabels[type.split('.').at(-1)!]||type : type === 'agent.settings.apply'
  ? "Applying VPN statistics and health check settings"
  : labels[type.split('.').at(-1) || ''] || type));
export function stepDescription(type: string): string {
  const suffix = type.split('.').at(-1);
  if (suffix === 'agent' || suffix === 'install_agent') return uiText("Configuring the management service and connection to {service}.", { service: serviceName.value });
  if (suffix === 'wait_agent') return uiText("Awaiting confirmation of the connection to {service}.", { service: serviceName.value });
  if (suffix === 'poll') return uiText("The installer is running on the server. This step may take several minutes.");
  if (suffix === 'rollback') return uiText("Restoring previous settings and checking VPN health.");
  return '';
}
const settingsFailurePhases = new Set([
  "Parameter validation", "Reading the current configuration", "TLS verification",
  "Preparing masquerade files", "Writing the VPN configuration", "Configuring the AmneziaWG interface",
  "Configuring the IP address and firewall/NAT", "Saving the interface state",
  "Saving the startup configuration", "Restart Hysteria2", "VPN restart", "Checking VPN operation",
  "Restoring the previous configuration", "VPN settings applied",
]);
const settingsFailureReasons = new Set([
  "The UDP port is already in use. Choose another port", "The agent has insufficient permissions for this action",
  "VPN rejected the parameters. Check the values at this step",
  "The TLS certificate does not cover the public domain. Check the domain and certificate",
  "Timed out waiting for a response", "Failed to complete the step",
]);

function settingsFailureReason(reason: string): string | undefined {
  if (settingsFailureReasons.has(serverMessage(reason))) return uiText(reason);
  const occupied = /^UDP-порт ([1-9]\d{0,4}) уже занят\. Выберите другой порт$/.exec(reason);
  const listening = /^Не подтверждено прослушивание UDP-порта ([1-9]\d{0,4})$/.exec(reason);
  const port = (occupied || listening)?.[1];
  if (!port || Number(port) > 65535 || (occupied || listening)?.[0] !== reason) return;
  return uiText(occupied ? "UDP port {port} is already in use. Choose another port" : "Could not confirm that UDP port {port} is listening", { port });
}

export function operationReason(code: string): string {
  const staged = /^UFW preparation failed: ([^:;(]+?)(?:: ([^;(]+?))?(?: \(exit (-?\d+)\))?; UFW changes rolled back$/.exec(code);
  if (staged) {
    let detail = uiText(staged[1]!);
    if (staged[2]) detail += ': ' + uiText(staged[2]);
    if (staged[3]) detail += ' (' + uiText('exit {status}', {status: staged[3]}) + ')';
    return uiText('UFW preparation failed: {detail}. UFW changes rolled back.', {detail});
  }
  const incompatible = /^node (.+): agent compatibility with the new (?:LazGate|panel version) is not confirmed$/.exec(code);
  if (incompatible) return uiText('Agent compatibility with the new panel version is unconfirmed for {node}', {node: incompatible[1]!});
  const recheck = /^Could not revalidate the plan: ([\s\S]+)\. Retry after a temporary failure; if the host changed, review a new plan$/.exec(code);
  if (recheck) return uiText('Could not revalidate the plan: {reason}. Retry after a temporary failure; if the host changed, review a new plan', {reason: operationReason(recheck[1]!)});
  const dependency = /^Panel update ([a-f0-9-]+) did not complete: ([\s\S]+)$/.exec(code);
  if (dependency) return uiText('Panel update {id} did not complete', {id: dependency[1]!}) + ': ' + operationReason(dependency[2]!);
  const delivery = /^(Waiting to deliver finalization failure|Waiting to acknowledge failed executor); ([\s\S]*)$/.exec(code);
  if (delivery) return uiText(delivery[1]!) + '. ' + operationReason(delivery[2]!);
  const reconnect = /^waiting for agent ([\w.-]+) to reconnect$/.exec(code);
  if (reconnect) return uiText('Waiting for agent {agent} to reconnect', {agent: reconnect[1]!});
  const version = /^waiting for ([\w.-]+) version ([\w.+-]+)$/.exec(code);
  if (version) return uiText('Waiting for {agent} version {version}', {agent: version[1]!, version: version[2]!});
  const check = /^(Параметры конфигурации|Сетевые параметры|Совместимость с каскадом|Связь с сервером|Доступ к серверу|Итоговая конфигурация)( \([^\n]+\))?: ([\s\S]*)$/.exec(code);
  if (check) return `${uiText(check[1]!)}${check[2] || ''}: ${operationReason(check[3]!)}`;
  const subnets = /^Подсети исходного и выходного серверов пересекаются: (\S+) и (\S+)$/.exec(code);
  if (subnets) return uiText("Source and exit server subnets overlap: {source} and {exit}", {source: subnets[1], exit: subnets[2]});
  // Only split the backend's known phase/reason format; native diagnostics stay intact.
  const separator = code.indexOf(': ');
  const phase = serverMessage(code.slice(0, separator));
  if (separator >= 0 && ['Waiting to acknowledge successful executor', 'Launch acknowledgement unavailable; observing saved host state', 'Waiting to observe the existing executor; no actions are restarted', 'No executor was launched'].includes(phase)) {
    return uiText(phase) + ': ' + code.slice(separator + 2);
  }
  if (separator >= 0 && settingsFailurePhases.has(phase)) {
    const reason = settingsFailureReason(code.slice(separator + 2));
    if (reason !== undefined) return phase === "VPN settings applied"
      ? uiText("Applying VPN settings: {reason}", { reason })
      : `${uiText(phase)}: ${reason}`;
  }
  return uiText(({ SSH_HOST_KEY_UNTRUSTED: "The SSH key is unconfirmed or has changed. Check and confirm the server key again.", UNSUPPORTED_OS: "The operating system is not supported.", UNSUPPORTED_KERNEL: "The kernel version is not supported.", MISSING_KERNEL_HEADERS: "Kernel headers were not found.", DKMS_BUILD_FAILED: "Failed to build the kernel module.", REBOOT_TIMEOUT: "The server did not reconnect after rebooting.", INSTALLER_FAILED: "The AmneziaWG installer failed.", INSTALLER_DOWNLOAD_FAILED: "Failed to download the AmneziaWG installer.", INSTALLER_CHECKSUM_FAILED: "The downloaded component checksum does not match.", HOST_CHECK_FAILED: "Server check failed.", SSH_CONNECTION_FAILED: "Failed to connect over SSH.", AWG_INTERFACE_FAILED: "Failed to configure the AmneziaWG interface.", FIREWALL_CONFIGURATION_FAILED: "Failed to configure firewall rules.", AGENT_INSTALL_FAILED: "Failed to install the management service.", AGENT_CONNECTION_FAILED: uiText("The VPN server did not connect to {service}.", { service: serviceName.value }), AWG_PROVISIONING_FAILED: "Failed to complete the AmneziaWG installation step." }[code] || code));
}

export type ProgressStatus = 'success' | 'active' | 'error' | 'pending' | 'skipped' | 'deferred' | 'unknown';
export interface ProgressStep extends OperationStep { started_at_ms?: number; title?: string; phase?: string; launcher?: boolean; summaryOnly?: boolean; parentType?: string; status: ProgressStatus }
function rebootObserved(action:OperationAction) {
  return action.step==='provision.system' && action.exit_code===75 && action.state==='failed' &&
    action.output?.includes('Server rebooted; previous action result requires verification');
}

export function progressSteps(op: Operation): ProgressStep[] {
  const latest = new Map<string, OperationStep>();
  for (const row of op.steps || []) latest.set(row.type, row);
  const protocolKind = op.kind.replace(/\.reinstall$/,'.install');
  const installation = protocolKind.endsWith('.install') && plans[protocolKind];
  const reinstall = !!installation && op.kind.endsWith('.reinstall');
  const known = new Set([...(op.planned_steps ?? []), ...latest.keys(), op.current_step]);
  let order = [...(installation || op.planned_steps || plans[op.kind] || [])];
  const input=op.attempts?.find(a=>a.id===op.attempt_id)?.configuration?.requested;
  if (installation) {
    if(protocolKind==='shoes.install'&&[...known].some(k=>k?.endsWith('shoes.install.linux')))order.push('shoes.install.linux');
    if (input && 'ddns' in input && !input.ddns && protocolKind!=='masque.install' && protocolKind!=='shoes.install')
      order=order.filter(t=>known.has(t) || !/\.(addresses|dns|dns_wait)$/.test(t));
    if (known.has('install.bootstrap')) order[0] = 'install.bootstrap';
    if (known.has('install.ufw_activation') || known.has('reinstall.run.install.ufw_activation') || input?.enable_ufw)
      order.splice(1,0,'install.ufw_activation');
    if (!known.has('awg.install.launch') && !known.has('awg.install.poll')) {
      for (const step of ['awg.install.launch','awg.install.poll']) {
        const index=order.indexOf(step);
        if (index>=0) order.splice(index,1);
      }
    }
    if (reinstall) {
      order=['reinstall.access','reinstall.cleanup','reinstall.verify_access',...order.map(t=>'reinstall.run.'+t),'reinstall.cascade_prepare','reinstall.cascade_apply'];
    }
    if (!order.some(t=>t.endsWith('.done')) || reinstall) order.push('operation.marker.finish');
  } else if (op.kind==='cascade.reinstall' && !op.planned_steps?.length) {
    order=['cascade.reinstall.prepare','cascade.reinstall.cleanup_routing','cascade.reinstall.cleanup_ufw','cascade.reinstall.cleanup_tunnel',
      'cascade.credentials','cascade.wait_credentials','cascade.tunnel','cascade.tunnel_verify','cascade.ufw_rules','cascade.apply','cascade.routing_verify','cascade.publish','cascade.cleanup'];
  } else if (op.kind.startsWith('release.') && !op.planned_steps?.length && known.has('release.admission')) {
    order=['release.admission',...(input?.activate_ufw || known.has('release.ufw') ? ['release.ufw'] : []),'release.launch','release.observe','release.confirm','release.ack'];
  }
  // Unknown/conditional steps remain visible, including rollback and future protocols.
  for (const type of [...known].filter(Boolean)) if (!order.includes(type)) order.push(type);
  const nested = new Map<string,string>();
  const parents = new Set<string>();
  function addStages(parent:string, children:string[], indent:boolean) {
    const index = order.indexOf(parent);
    if (index < 0) return;
    const types = children.map(id => 'provision.'+id);
    order.splice(index+1,0,...types.filter(type => !order.includes(type)));
    if (indent) {
      parents.add(parent);
      types.forEach(type => nested.set(type,parent));
    }
  }
  const packages = order.find(type => type.endsWith('install.system_packages'));
  if (packages) {
    // The package job can schedule UFW activation on its first delivery and
    // resume afterwards. Its remote system/dependency stages run after both.
    const activation = order.find(type => type.endsWith('install.ufw_activation'));
    const anchor = activation && order.indexOf(activation) > order.indexOf(packages) ? activation : packages;
    addStages(anchor,['system','dependencies'],false);
  }
  for (const [parent, children] of [
    ['awg.install.prepare',['compiler','prepare','build','install']],
    ['hysteria.install.install_or_detect',['prepare','build','install']],
    ['masque.install.binary',['prepare','build','install']],
  ] as const) {
    const owner = order.find(type => type === parent || type.endsWith('.'+parent));
    if (!owner) continue;
    if (parent === 'awg.install.prepare') {
      const legacySteps = ['awg.install.launch','awg.install.poll'];
      if (legacySteps.some(step => latest.has(step) || op.current_step === step)) continue;

    }
    addStages(owner,[...children],true);
  }
  const actions = op.actions ?? [];
  const cascadeStages = ['dependencies','compiler','prepare','build','install']
    .map(id => 'cascade-amnezia-'+id).filter(id => actions.some(a=>a.step==='provision.'+id));
  if (cascadeStages.length) {
    const owner = order.find(type => ['cascade.tunnel','settings.tunnel_apply','resume.cascade','reinstall.cascade_apply'].includes(type));
    if (owner) addStages(owner,cascadeStages,true);
  }
  // An executor can publish evidence before the queue has acknowledged its step.
  // Keep that evidence visible at its observed time, even in a failed attempt.
  const observed = new Map<string,number>();
  for (const a of actions) {
    if (!a.step || (op.kind.startsWith('release.') && /^release\.confirm\.\d+$/.test(a.step)) || a.kind==='cleanup_stage' || a.step.startsWith('cleanup.')) continue;
    const type = order.includes('reinstall.run.'+a.step) ? 'reinstall.run.'+a.step : a.step;
    observed.set(type,Math.min(observed.get(type) ?? Infinity,a.started_at_ms));
  }
  for (const [type,time] of [...observed].sort((a,b)=>a[1]-b[1])) {
    if (order.includes(type)) continue;
    const index = order.findIndex(t=>(observed.get(t) ?? latest.get(t)?.completed_at_ms ?? 0)>time);
    order.splice(index<0 ? order.length : index,0,type);
  }
  const active = inProgress(op.state), current = order.indexOf(op.current_step);
  const rows = order.map((type, i): ProgressStep => {
    if (type.startsWith('provision.')) {
      const actions=stageActions(op,type);
      const last=actions.filter(a=>a.kind==='stage').at(-1) ?? actions.filter(a=>a.kind==='internal').at(-1);
      if (!last) {
        const na=['provision.prepare','provision.build'].includes(type) && ['hysteria2.install','masque.install'].includes(protocolKind);
        return {type,state:na?'not_applicable':'planned',completed_at_ms:0,status:na?'skipped':'pending'};
      }
      if (active && op.current_step.endsWith('install.system_packages') && rebootObserved(last)) {
        return {type,state:'verifying',completed_at_ms:0,status:'active'};
      }
      const state=last.state;
      const running=['running','waiting','waiting_reboot','verifying','recovering'].includes(state);
      const status:ProgressStatus=state==='done'?'success':state==='not_applicable'?'skipped':running&&active?'active':['failed','stopped','intervention','plan_mismatch'].includes(state)||running&&!active?'error':'pending';
      return {type,state,completed_at_ms:last.finished_at_ms||0,status,reason:last.output};
    }
    const row = latest.get(type);
    if (active && type === op.current_step) return { type, state: op.state, completed_at_ms: 0, status: 'active' };
    if (row && !active && type===op.current_step && ['failed','expired','restore_failed'].includes(op.state) && ['done','applied','ok'].includes(row.state)) {
      return {...row,state:op.state,status:'error'};
    }
    if (row) return { ...row, status: ['applied', 'done', 'ok'].includes(row.state) ? (["Under maintenance: changes are saved and will be applied when the server resumes","The connection check is deferred until the exit server resumes"].includes(serverMessage(row.reason || '')) ? 'deferred' : 'success') : ['failed', 'expired'].includes(row.state) ? 'error' : 'pending' };
    if (!active && type === op.current_step && ['failed', 'expired', 'restore_failed'].includes(op.state)) return { type, state: op.state, completed_at_ms: 0, status: 'error' };
    if (observed.has(type)) return {type,state:'unknown',completed_at_ms:0,status:'unknown'};
    return { type, state: '', completed_at_ms: 0, status: !active || (current >= 0 && i < current) ? 'skipped' : 'pending' };
  });
  for (const row of rows) {
    row.parentType = nested.get(row.type);
    if (parents.has(row.type)) row.launcher = true;
  }
  if (op.kind.startsWith('release.')) {
    const attempts = actions.filter(a=>a.kind==='release_confirmation')
      .sort((a,b)=>a.started_at_ms-b.started_at_ms || a.step.localeCompare(b.step));
    if (attempts.length) {
      const cards = attempts.map((a,i):ProgressStep=>{
        const running = a.state==='running' && active && i===attempts.length-1;
        return {type:a.step,phase:'release.confirm',state:a.state,started_at_ms:a.started_at_ms,
          title:stepName('release.confirm')+' · '+uiText('Attempt')+' '+(i+1),
          status:running?'active':a.state==='done'?'success':'error',
          completed_at_ms:a.finished_at_ms||0,reason:a.output};
      });
      const slot = rows.findIndex(row=>row.type==='release.confirm');
      if (slot>=0) rows.splice(slot,1,...cards);
      else rows.push(...cards);
    }
  }
  const wrapper=rows.findIndex(row=>row.type.endsWith('install.system_packages'));
  if(wrapper>=0 && (installation || op.actions?.some(a=>['provision.system','provision.dependencies'].includes(a.step)))){
    const system = rows.find(row=>row.type==='provision.system');
    const dependencies = rows.find(row=>row.type==='provision.dependencies');
    const currentStage = dependencies?.status!=='pending' || system?.status==='skipped' || system?.status==='success' ? dependencies : system;
    if(currentStage && op.current_step.endsWith('install.system_packages') && (currentStage.status==='pending' || rows[wrapper]!.status==='error')){
      currentStage.status=rows[wrapper]!.status; currentStage.state=op.state;
    }
    rows.splice(wrapper,1);
  }
  if (installation && input?.allow_package_upgrade===false) {
    const system=rows.find(row=>row.type==='provision.system');
    if (system && system.status==='pending') Object.assign(system,{state:'not_applicable',status:'skipped'});
  }
  const marker = rows.findIndex(row=>row.type==='operation.marker.finish');
  const finish = rows.find(row=>row.type.endsWith('.install.done'));
  if (!reinstall && finish && marker>=0) {
    const final = rows[marker]!;
    if (final.status!=='skipped' && finish.status!=='error') Object.assign(finish,final,{type:finish.type});
    rows.splice(marker,1);
  }
  const titles: Record<string,string> = {
    resources: 'Очистка ресурсов VPN', shared: 'Очистка общих компонентов',
    account: 'Управляющая учётная запись', confirm: 'Подтверждение результата',
  };
  // Prebuilt protocols have one installation job. Keep its evidence under the launcher.
  const binary = rows.find(row=>isBinaryStep(row.type));
  if (binary) {
    for (const child of rows.filter(row=>row.parentType===binary.type)) {
      if (child.type==='provision.install') {
        if (binary.status==='active' && child.status==='error') binary.reason=child.reason;
        rows.splice(rows.indexOf(child),1);
      } else if (child.state==='not_applicable') rows.splice(rows.indexOf(child),1);
    }
    binary.launcher=rows.some(row=>row.parentType===binary.type);
  }
  const runs = (op.actions || []).filter(a => a.kind === 'cleanup_stage');
  if (!runs.length) return summarizeParents(rows,actions);
  const index = rows.findIndex(row => ['hysteria.uninstall.cleanup','reinstall.cleanup'].includes(row.type));
  if (index >= 0) rows[index] = {...rows[index]!, title: uiText('Starting VPN removal on the server'), launcher: true};
  const stages: ProgressStep[] = [];
  for (const [phase, title] of Object.entries(titles)) {
    const attempts = runs.filter(a => a.name === phase);
    if (!attempts.length) stages.push({type: 'cleanup.' + phase, title, phase, state: 'planned', completed_at_ms: 0, status: active ? 'pending' : 'skipped'});
    for (const action of attempts) {
      stages.push({
        type: action.step, phase, title, state: action.state,
        reason: action.output && [...new Set(action.output.split('; '))].join('; '),
        started_at_ms: action.started_at_ms, completed_at_ms: action.finished_at_ms || 0,
        status: action.state === 'done' ? 'success' : action.state === 'running' && active && action === runs.at(-1) ? 'active' : 'error',
      });
    }
  }
  stages.sort((a,b)=>(a.started_at_ms ?? Infinity)-(b.started_at_ms ?? Infinity));
  const wrapperRow = rows[index];
  const lastRun = runs.at(-1)!;
  // Retain a diagnostic card for failures outside the stage protocol.
  const failedLaunch = wrapperRow && actions.some(a=>a.step===wrapperRow.type &&
    a.state==='failed' && a.started_at_ms > (lastRun.finished_at_ms ?? Infinity));
  if (wrapperRow && !failedLaunch && (wrapperRow.status!=='error' || lastRun.state==='failed')) {
    rows.splice(index,1,...stages);
  } else {
    rows.splice(index<0 ? rows.length : index+1,0,...stages);
  }
  return summarizeParents(rows,actions);
}

function summarizeParents(rows:ProgressStep[],actions:OperationAction[]) {
  for (const parent of rows.filter(row=>row.launcher)) {
    const children = rows.filter(row=>row.parentType===parent.type && row.state!=='planned' && row.state!=='not_applicable');
    if (!children.length) continue;
    const last = children.at(-1)!;
    const direct = actions.filter(a=>a.step===parent.type);
    const failed = children.filter(row=>row.status==='error').at(-1);
    // Keep diagnostics for a new launch that failed before emitting a child.
    if (parent.status==='error' && (!failed || direct.some(a=>a.state==='failed' && a.started_at_ms>(failed.completed_at_ms || Infinity)))) continue;
    parent.summaryOnly = true;
    parent.started_at_ms = direct[0]?.started_at_ms ?? children[0]?.started_at_ms;
    parent.reason = failed && (parent.status==='error' || (parent.status==='active' && last===failed))
      ? failed.title || stepName(failed.type) : undefined;
    if (!parent.completed_at_ms && parent.status!=='active') parent.completed_at_ms = last.completed_at_ms;
  }
  return rows;
}
export function stepGroup(type: string): string {
  if (type.startsWith('provision.cascade-amnezia-')) return uiText('Outgoing tunnel');
  if (type.endsWith('.rollback')) return uiText("Rolling back changes");
  if (['cascade.credentials','cascade.wait_credentials','cascade.tunnel','cascade.tunnel_verify','settings.tunnel_apply','settings.tunnel_verify'].includes(type)) return uiText("Outgoing tunnel");
  if (['cascade.apply','cascade.routing_verify','settings.routing_apply','settings.routing_verify'].includes(type)) return uiText("Routing");
  if (['cascade.publish','cascade.cleanup','settings.publish','settings.cascade_cleanup','settings.cleanup_dns'].includes(type)) return uiText("Finishing");
  if (type === 'settings.apply') return uiText("VPN settings");
  return uiText("Preparation");
}
export function elapsedTime(start: number, end: number): string {
  if (end >= start && end - start < 1000) return uiText("< 1 s");
  const seconds = Math.max(0, Math.floor((end - start) / 1000));
  const hours = Math.floor(seconds / 3600), minutes = Math.floor(seconds % 3600 / 60);
  return `${hours ? `${hours} ${uiText("h")} ` : ''}${minutes ? `${minutes} ${uiText("min")} ` : ''}${seconds % 60} ${uiText("sec")}`;
}

function isBinaryStep(type:string) {
  return type.endsWith('hysteria.install.install_or_detect') || type.endsWith('masque.install.binary');
}

export function stageActions(op:Operation,type:string):OperationAction[] {
 const actions=op.actions||[];
 const dependencyStart=actions.find(a=>a.step==='provision.dependencies')?.started_at_ms ?? Infinity;
 const hasPackageStages=op.kind.endsWith('.install') || op.kind.endsWith('.reinstall') || actions.some(item=>item.step==='provision.system'||item.step==='provision.dependencies');
 const legacy=(a:OperationAction)=>a.step.endsWith('install.system_packages') && hasPackageStages && type===(a.started_at_ms<dependencyStart?'provision.system':'provision.dependencies');
 return actions.filter(a=>a.kind !== 'cleanup_stage' && a.kind !== 'release_confirmation' && (a.step===type || (isBinaryStep(type) && a.step==="provision.install") || (op.kind.endsWith('.install') && type.endsWith('.install.done') && a.step==='operation.marker.finish') || type==='reinstall.run.'+a.step || legacy(a))).sort((a,b)=>a.started_at_ms-b.started_at_ms || (a.finished_at_ms||0)-(b.finished_at_ms||0));
}

// systemd timestamps have second precision. Match only unambiguous single-command
// attempts. Keep the summary ID for the full-output endpoint.
function combineStages(actions:OperationAction[]) {
  const merged=new Map<OperationAction,OperationAction>();
  const hidden=new Set<OperationAction>();
  const commands=actions.filter(a=>a.executor==='root (systemd)');
  const summaries=actions.filter(a=>a.kind==='stage' && !['absent','not_applicable'].includes(a.state));
  for (const stage of summaries) {
    const same=(a:OperationAction)=>a.step===stage.step && a.host===stage.host && a.attempt_id===stage.attempt_id;
    const peers=summaries.filter(same);
    const runs=commands.filter(same);
    if (runs.length!==peers.length) continue;
    const command=runs[peers.indexOf(stage)];
    if (!command || command.output || command.full_output || !stage.name?.includes(' / '+command.name+' / ') ||
        command.state!==stage.state || Math.abs(command.started_at_ms-stage.started_at_ms)>=1000) continue;
    const reboot=rebootObserved(stage);
    merged.set(stage,{...command,...stage,kind:command.kind,command:command.command,executor:command.executor,
      name:command.name,stageAttempt:peers.length>1 ? stage.name.match(/attempt (\d+)$/)?.[1] : undefined,state:reboot?'rebooted':stage.state});
    hidden.add(command);
  }
  return actions.filter(a=>!hidden.has(a)).map(a=>merged.get(a)??a);
}

export function journalActions(op:Operation,row:ProgressStep) {
  const main:OperationAction[] = [], service:OperationAction[] = [];
  const groups=new Map<string,{list:OperationAction[],index:number,history:OperationAction[]}>();
  for (const action of combineStages(stageActions(op,row.type))) {
    if (action.kind==='stage' && ['absent','not_applicable'].includes(action.state)) continue;
    if (row.summaryOnly && action.name==='Clean VPS; preserve node registration') continue;
    const command=action.command ?? '';
    const diagnostic = /LAZGATE_MARKER_CONT|LAZGATE_OPERATION_MARKER|LAZGATE_ALLOW_UPDATE_CLEANUP|lazgate-amnezia-agent-install[.]service/.test(command)
      || action.name?.startsWith('Запуск этапа «') || action.name?.startsWith('Восстановление ')
      || /\bufw-(inspect|confirm)\b/.test(command);
    const check=diagnostic || (action.kind==='http' && command.startsWith('GET ')) ||
      (action.name==='SSH command' && /caddy-sites|launch\.lock|command -v python3 .*command -v flock/.test(command)) ||
      ['Check shared Caddy configuration','Request or check the TLS certificate','Check Python and flock availability'].includes(action.name??'');
    const list=diagnostic && ['done','running','pending'].includes(action.state) ? service : main;
    if (check && command && command!=='<redacted>') {
      const key=JSON.stringify([action.attempt_id,action.step,action.host,action.executor,action.kind,action.name,command]);
      const prior=groups.get(key);
      if (!['running','done'].includes(action.state)) groups.delete(key);
      else if (prior && prior.list===list && prior.list[prior.index]?.state==='done') {
        const {history:_, ...previous}=prior.list[prior.index]!;
        prior.history.push(previous);
        prior.list[prior.index]={...action,history:prior.history};
        continue;
      } else groups.set(key,{list,index:list.length,history:[]});
    }
    list.push(action);
  }
  return {main,service};
}
