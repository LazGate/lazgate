import { uiText } from '@shared/uiText';
import { type OperationAction } from './operationProgress';

const unitProperties: Record<string, string> = {
  DropInPaths: 'Check configuration overrides for {target}',
  FragmentPath: 'Check the unit file path for {target}',
  ExecStart: 'Check the effective start command for {target}',
  ActiveState: 'Check whether {target} is active',
  LoadState: 'Check whether systemd loaded {target}',
  RequiredBy: 'Find units that require {target}',
  BoundBy: 'Find units bound to {target}',
  ConsistsOf: 'Find units that are part of {target}',
  PropagatesStopTo: 'Find units stopped together with {target}',
};

const serviceCommands: Record<string, string> = {
  stop: 'Stop service {target}', start: 'Start service {target}',
  restart: 'Restart service {target}', disable: 'Disable autostart for {target}',
  reload: 'Reload the configuration of {target}',
};

export function operationActionTitle(action: OperationAction): string | undefined {
  const name = action.name || '';
  const command = action.command || '';
  if (action.executor==='root (systemd)' && name) {
    const titles:Record<string,string> = {
      upgrade:'Upgrade installed packages', packages:'Install VPN dependencies', 'compiler-packages':'Preparing the compiler',
      sources:'Preparing VPN sources','dkms-build':'Build the AmneziaWG module','module-and-tools':'Install the AmneziaWG module and tools',
      'release-package-guard':'Finish package verification',hysteria:'Download and install the Hysteria2 binary',masque:'Download and install the MASQUE binary',
    };
    if (titles[name]) return uiText(titles[name]) + (action.stageAttempt ? ' · '+uiText('Attempt')+' '+action.stageAttempt : '');
  }
  if (action.kind==='stage') return uiText('Stage output');
  if (name==='Verify dependency') {
    const dependency=command.match(/command -v ['"]?([\w.-]+)/)?.[1];
    if (dependency) return uiText(name)+' · '+dependency;
  }
  if (name==='DNS provider API' && command.startsWith('GET ')) return uiText('Read DNS records');
  if (name==='SSH command') {
    if (/LAZGATE_MARKER_CONT|LAZGATE_OPERATION_MARKER/.test(command)) {
      const mode=command.split('LAZGATE_OPERATION_MARKER')[0]?.match(/'(probe|claim|inspect|finish|replace)'/)?.[1];
      if (mode==='probe') return uiText('Look for an existing operation marker');
      if (mode==='inspect') return uiText('Read the initial operation marker');
      if (mode==='claim'||mode==='replace') return uiText('Claim the operation marker');
      if (mode==='finish') return uiText('Finalize the operation marker');
      return uiText('Check the operation marker');
    }
    if (command.includes('lazgate-amnezia-agent-install.service')) return uiText('Check the previous installer');
    if (command.includes('LAZGATE_ALLOW_UPDATE_CLEANUP')) return uiText('Prepare removal procedures');
    // Historical records have no purpose field. Never display raw scripts as titles.
    if (command.includes('caddy-sites')) return uiText('Check shared Caddy configuration');
    if (command.includes('launch.lock') && action.step.endsWith('.certificate')) return uiText('Request or check the TLS certificate');
    if (command.includes('command -v python3') && command.includes('command -v flock')) return uiText('Check Python and flock availability');
    if (command.includes('LAZGATE_UFW_REPORT')) return uiText('Compare UFW policy with preflight');
    if (action.step.endsWith('.bootstrap') && command.includes('dpkg')) return uiText('Check and recover package manager state');
    if (command.endsWith(' ufw-stage')) return uiText('Prepare UFW rules and rollback');
    if (command.endsWith(' ufw-enable')) return uiText('Enable UFW on the server');
    if (command.endsWith(' ufw-commit')) return uiText('Commit verified UFW rules');
    if (action.step.startsWith('hysteria.install.')) {
      if (command.startsWith('systemctl cat ')) return uiText('Locate the Hysteria2 systemd unit');
      if (command.includes('sudo install') && command.includes('/etc/hysteria/config.yaml')) return uiText('Write Hysteria2 configuration and set permissions');
      if (command.includes('lazgate-hysteria-agent') && action.step.endsWith('.install_agent')) return uiText('Install agent files and service');
      if (command.includes('systemctl enable')) return uiText('Enable and start Hysteria2');
      if (command.includes('hysteria version')) return uiText('Check the service, configuration and Hysteria2 binary');
      if (command.startsWith('sudo cat ') && action.step.endsWith('.verify')) return uiText('Check the traffic statistics listener');
      if (command.includes('openssl x509')) return uiText('Verify certificate validity, domain and key');
    }
    if (command.startsWith('ip -j')) return uiText('Read network interfaces');
    if (command.trim()==='true') return uiText('Check SSH access');
    if (command.includes('curl') && action.step.endsWith('ufw_rules')) return uiText('Check outgoing connectivity');
    const rule = /\bufw-(inspect|open|confirm)\s+'?[\da-f-]+'?\s+([46])\s+(\d+).*?'(udp|tcp|route\/[^']+)'/.exec(command);
    if (rule) {
      const verb = rule[1]==='open' ? 'Ensure UFW permission' : rule[1]==='inspect' ? 'Check UFW permission' : 'Confirm UFW permission';
      const [,input,output,...subnet] = rule[4]!.split('/');
      const target = input ? subnet.join('/')+' · '+input+' → '+output : rule[4]!.toUpperCase()+'/'+rule[3];
      return uiText(verb)+' · IPv'+rule[2]+' · '+target;
    }
  }
  const cleanup = /^VPS cleanup command$/i.test(name);
  if (action.step === 'release.observe' || cleanup) {
    const show = /^systemctl show -p (\w+) --value ([\w.@:-]+)$/.exec(command);
    if (show && unitProperties[show[1]!]) return uiText(unitProperties[show[1]!]!, { target: show[2]! });
    const service = /^systemctl (\w+) ([\w.@:-]+)$/.exec(command);
    if (service && serviceCommands[service[1]!]) return uiText(serviceCommands[service[1]!]!, { target: service[2]! });
    const active = /^systemctl is-active --quiet ([\w.@:-]+)$/.exec(command);
    if (active) return uiText('Check whether {target} is active', { target: active[1]! });
    const version = /^([\w./+-]+) --version$/.exec(command);
    if (version && name.startsWith('Compare with release version - ')) {
      return uiText('Compare the version of {target} with {version}', {
        target: version[1]!, version: name.slice('Compare with release version - '.length),
      });
    }
    if (version) return uiText('Check the version reported by {target}', { target: version[1]! });
    if (command === 'systemctl daemon-reload') return uiText('Reload systemd unit definitions');
    if (name === 'Check bash' && command.includes('lazgate_migration_catalogue'))
      return uiText('Check the migration list against the release manifest');
    if (action.kind === 'filesystem' && name === 'Replace binary') {
      const target = command.match(/ -> (\/[^\n]+)$/)?.[1];
      return target ? uiText('Replace executable {target}', { target }) : uiText('Replace executable file');
    }
    if (cleanup) {
      if (command === 'ip -j link show') return uiText('List network interfaces after tunnel removal');
      const target = command.match(/^[\w./+-]+(?=\s|$)/)?.[0];
      return target ? uiText('Run {target} during VPN removal', { target }) : uiText('Remove VPN installation resources');
    }
    if (/^env .* lazgate-migration /.test(command)) return uiText('Apply migration {target}', { target: name });
  }
  if (name && name !== 'SSH command') {
    const [purpose, ...target] = name.split(' - ');
    return [uiText(purpose!), ...target].join(' - ');
  }
  if (action.kind==='http') return command.split('\n')[0] || uiText('Action');
  return uiText(action.kind && !action.kind.startsWith('ssh') ? 'Action' : 'SSH command');
}
