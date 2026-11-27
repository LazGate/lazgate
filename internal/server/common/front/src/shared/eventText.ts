import { uiLanguage, serverMessage } from './uiText';

export interface TextEvent { type?: string; message: string; payload?: unknown }

const states: Record<string, string> = {
  pending: 'pending', scheduled: 'scheduled', running: 'in progress', applied: 'completed', ok: 'completed',
  waiting: 'waiting for server confirmation',
  done: 'completed', failed: 'failed', expired: 'timed out', restoring: 'restoring previous settings',
  restored: 'failed; previous settings restored', restore_failed: 'failed to restore previous settings',
};
const kinds: Record<string, string> = {
  'agent.settings': 'Telemetry and VPN health-check settings update',
  'hysteria2.install': 'Hysteria2 installation', 'amneziawg.install': 'AmneziaWG installation',
  'hysteria2.uninstall': 'Hysteria2 removal',
  'hysteria2.update': 'Hysteria2 settings update', 'amneziawg.update': 'AmneziaWG settings update',
  'hysteria2.restart': 'Hysteria2 restart', 'amneziawg.restart': 'AmneziaWG restart',
};
const steps: Record<string, string> = {
  'settings.apply': 'Apply settings', 'settings.publish': 'Publish settings', 'settings.rollback': 'Restore previous settings',
  'node.restart': 'Restart VPN service',
  'hysteria.install.connect': 'Connect to server', 'hysteria.install.check_system': 'Check system',
  'hysteria.install.create_user': 'Create service account', 'hysteria.install.install_or_detect': 'Install or detect Hysteria2',
  'hysteria.install.write_config': 'Write configuration', 'hysteria.install.install_agent': 'Install agent',
  'hysteria.install.start_service': 'Start service', 'hysteria.install.verify': 'Verify service',
  'hysteria.install.register_node': 'Register server', 'hysteria.install.wait_agent': 'Wait for agent',
  'hysteria.install.done': 'Finish installation',
  'awg.install.prepare': 'Prepare server', 'awg.install.launch': 'Start installer',
  'awg.install.poll': 'Check installation progress', 'awg.install.handoff': 'Complete installer handoff',
  'awg.install.register': 'Register server', 'awg.install.agent': 'Install agent',
  'awg.install.verify': 'Verify service', 'awg.install.wait_agent': 'Wait for agent',
  'awg.install.apply_settings': 'Apply settings', 'awg.install.done': 'Finish installation',
};

// Bootstrap currently emits only these application-owned messages, with no dynamic values.
const bootstrap: Record<string, string> = {
  "SSH access is ready. Installation has been queued.": 'SSH access is ready. Installation queued.',
  "Failed to prepare the server over SSH": 'Could not prepare the server over SSH',
  "The server rejected SSH authentication. Check the username and password": 'The server rejected SSH authentication. Check the username and password',
  "The server refused the connection to the SSH port": 'The server refused the SSH connection',
  "The server did not respond in time during SSH setup": 'The server timed out during SSH preparation',
};

function record(value: unknown): Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};
}
function string(value: unknown): string { return typeof value === 'string' ? value : '' }
function lookup(values: Record<string, string>, key: string): string | undefined {
  return Object.hasOwn(values, key) ? values[key] : undefined;
}
function named(label: string, name: string): string { return name ? `${label} ${name}` : label }

/** Localize event descriptions only; user values and diagnostic payloads are never translated. */
export function eventText(event: TextEvent): string {
  if (uiLanguage.value === 'ru') return event.message;
  const p = record(event.payload);
  const node = string(p.node_name) || string(record(p.node).name);
  const suffix = node ? `: ${node}` : '';
  switch (event.type) {
    case 'operations.changed': {
      // Empty journal invalidations must not become notifications for other administrators.
      if (!event.message) return '';
      const state = lookup(states, string(p.state));
      return state ? `${lookup(kinds, string(p.kind)) || 'Operation'} ${state}${suffix}` : event.message;
    }
    case 'node.install.bootstrap': return lookup(bootstrap, serverMessage(event.message)) ?? event.message;
    case 'connection.created':
    case 'connection.applied': {
      const action = event.type === 'connection.created' ? 'scheduled' : lookup({ active: 'activated', held: 'blocked', deleted: 'deleted', updated: 'updated' }, string(p.action) || string(p.applied_status));
      if (!action) return event.message;
      const user = string(p.user_name);
      return `${named('Connection', string(p.connection_name))}${user ? ` for ${user}` : ''} ${action}${node ? ` on ${node}` : ''}.`;
    }
    case 'user.enrolled': {
      const user = record(p.user);
      return `${named('User', string(user.display_name) || string(user.username))} created${p.partial === true ? ', but connections were only partially created' : ''}.`;
    }
    case 'settings.operation.changed':
    case 'node.restart.changed':
    case 'hysteria.install.step.applied':
    case 'hysteria.install.step.failed':
    case 'awg.install.applied':
    case 'awg.install.failed': {
      const fallback = event.type.startsWith('hysteria.') ? 'Hysteria2 installation step' : event.type.startsWith('awg.') ? 'AmneziaWG installation step' : event.type === 'node.restart.changed' ? 'Restart VPN service' : 'Settings update';
      const status = string(p.status) || (event.type.endsWith('.failed') ? 'failed' : event.type.endsWith('.applied') ? 'applied' : '');
      const state = lookup(states, status);
      return state ? `${lookup(steps, string(p.step_type)) || fallback}: ${state}${suffix}` : event.message;
    }
    case 'hysteria.install.scheduled': return `Hysteria2 installation scheduled${suffix}.`;
    case 'awg.install.scheduled': return `AmneziaWG installation scheduled${suffix}.`;
    case 'hysteria.install.done': return `Hysteria2 server ready${suffix}.`;
    case 'awg.install.done': return `AmneziaWG server ready${suffix}.`;
    case 'hysteria.uninstall.scheduled': return `Hysteria2 removal scheduled${suffix}.`;
    case 'hysteria.uninstall.done': return `Hysteria2 removal completed${suffix}.`;
    case 'hysteria.uninstall.failed': return `Hysteria2 removal failed${suffix}.`;
    default: return event.message;
  }
}
