import { uiText } from '@shared/uiText';
import { stepName, type OperationAction } from './operationProgress';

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
  return name ? stepName(action.step) : command.split('\n')[0];
}
