"""Web installer's UFW change. The installation result is independent of this receipt."""
import ipaddress
import json
import os
from pathlib import Path
import pwd
import re
import runpy
import secrets
import socket
import ssl
import subprocess
import sys
import time
import uuid

import ufw_transaction as txn
from ufw_transaction import check_package_install, command, enabled_at_boot
from runner import ASSETS, atomic

STATE = Path('/var/lib/lazgate-installer')
BINARY = STATE / 'lazgate-installer'
RECEIPT = STATE / 'ufw.json'
TIMEOUT = 120
life = runpy.run_path(str(ASSETS / 'migration-baseline.py'))['lifecycle']


def read():
    return json.loads(RECEIPT.read_text())


def persist(state, phase):
    state['phase'] = phase
    atomic(RECEIPT, state)


def mode():
    report = command('/bin/sh', str(ASSETS / 'inspect-ufw.sh'))
    if report not in ('UFW: active', 'UFW: inactive', 'UFW: absent'):
        raise RuntimeError('Invalid UFW status report')
    return report.split()[1]


def recovery(state):
    return txn.recovery_units(state, STATE, str(BINARY) + ' -mode ufw-timeout -attempt ' + state['id'])


def install_package():
    with life.locked():
        if RECEIPT.exists():
            receipt = read()
            if receipt.get('phase') == 'confirmed':
                operation = os.environ.get('LAZ_INSTALLER_OPERATION')
                if not operation or receipt.get('operation') != operation:
                    raise RuntimeError('UFW receipt belongs to a different operation')
                if mode() != 'active':
                    raise RuntimeError('Confirmed UFW is no longer active')
                return
        txn.install_package(STATE, mode, atomic)


def active_panel_plan(release, console):
    binary = BINARY
    if console:
        # The single-file console installer has no permanently installed helper.
        # Cache the release-matched verifier only inside its private runtime.
        binary = ASSETS/'panel-ufw-verifier'
        if not binary.exists():
            import hashlib
            import platform
            import tempfile
            if platform.machine() != 'x86_64':
                raise RuntimeError('LazGate requires Linux amd64')
            artifact = 'lazgate-installer-linux-amd64'
            base = 'https://github.com/ro-gri/lazgate/releases/download/'+release+'/'
            with tempfile.TemporaryDirectory(dir=ASSETS) as staging:
                for name in (artifact,'checksums.txt'):
                    subprocess.run(['curl','--proto','=https','--proto-redir','=https','-fsSL','--retry','3',
                                    '--connect-timeout','15','--max-time','300',base+name,'-o',str(Path(staging)/name)],check=True)
                payload = Path(staging)/artifact
                hashes = [line.split()[0] for line in (Path(staging)/'checksums.txt').read_text().splitlines()
                          if len(line.split())==2 and line.split()[1]==artifact]
                if hashes != [hashlib.sha256(payload.read_bytes()).hexdigest()]:
                    raise RuntimeError('Installer verifier checksum mismatch')
                payload.chmod(0o700)
                if command(str(payload),'-version')!=release:
                    raise RuntimeError('Installer verifier release mismatch')
                payload.replace(binary)

    try:
        return json.loads(command(str(binary), '-mode','ufw-active-plan',stderr=subprocess.PIPE))
    except subprocess.CalledProcessError as error:
        raise RuntimeError(error.stderr.strip()[:1024] or 'UFW planning failed') from error


class UFWPreparationError(RuntimeError):
    """Diagnostic safe to show in the wizard."""


def check_host(connection):
    if txn.pending_installation(life):
        raise UFWPreparationError('VPN installation UFW verification or recovery in progress')
    if os.path.lexists('/var/lib/lazgate/update-block.json'):
        raise UFWPreparationError('A release update is in progress on this VPS')
    if mode() != 'absent':
        txn.inspect_kernel()
        txn.sysctl_settings()
    try:
        result = command(str(BINARY), '-mode', 'ufw-plan', '-connection', connection, stderr=subprocess.PIPE)
    except subprocess.CalledProcessError as error:
        # The planner emits bounded, sanitized descriptions of policy conflicts.
        raise UFWPreparationError(error.stderr.strip()[:1024] or 'UFW planning failed') from error
    plan = json.loads(result)
    registry = life.registry()['components']
    for change in plan['changes']:
        owner = change.get('owner')
        if owner:
            row = registry.get(owner['component'], {})
            if row.get('origin') != 'lazgate' or not row.get('installation_id'):
                raise UFWPreparationError('Cannot establish firewall ownership for '+owner['component'])
            owner['installation'] = row['installation_id']
            life.ufw_installation_owner(owner['component'], owner['installation'])
            if txn.existing_owner(life, change) is not None:
                raise UFWPreparationError('Conflicting firewall ownership for '+owner['component'])
    return plan


def grant(state, action):
    account = pwd.getpwnam(state['user'])
    command('/usr/sbin/runuser', '-u', account.pw_name, '--', '/usr/bin/python3', '-I', '-c',
            (ASSETS / 'probe_key.py').read_text(), action, input=json.dumps({k: state[k] for k in ('id', 'public', 'deadline', 'challenge')}))


def register(user, connection, public):
    # Input comes from the authenticated remote bootstrap, never from browser JSON.
    pwd.getpwnam(user)
    fields = connection.split()
    if len(fields) != 4 or not all(0 < int(fields[i]) <= 65535 for i in (1, 3)):
        raise ValueError('invalid SSH management connection')
    ipaddress.ip_address(fields[0])
    ipaddress.ip_address(fields[2])
    if not re.fullmatch(r'ssh-ed25519 [A-Za-z0-9+/]{68}', public):
        raise ValueError('invalid launcher public key')
    with life.locked():
        if RECEIPT.exists():
            state = read()
            if state['phase'] == 'preparing':
                # The active writer holds the same host lock until it reaches
                # waiting. A preparing receipt here belongs to a stopped writer.
                state['reason'] = 'apply_failed'
                restore(state)
            if state['phase'] == 'waiting' and time.time() < state['deadline']:
                if user != state['user']:
                    raise ValueError('reconnect as the original SSH user')
                grant(state, 'remove')
                state['public'] = public
                persist(state, 'waiting')
                grant(state, 'add')
        atomic(STATE / 'launcher.json', dict(user=user, connection=connection, public=public))


def restore(state):
    persist(state, 'restoring')
    try:
        txn.restore_changes(state, life, mode)
        txn.rollback_ownership(life,state)
        if 'challenge' in state:
            grant(state, 'remove')
    except Exception:
        persist(state, 'restore_failed')
        raise
    persist(state, 'rolled_back')
    life.remove_recovery_units(*recovery(state))


def timeout(attempt):
    with life.locked():
        state = read()
        if state['id'] != attempt:
            return
        if state['phase'] in ('confirmed', 'rolled_back'):
            life.remove_recovery_units(*recovery(state))
            return
        if time.time() >= state['deadline'] or state['phase'] in ('restoring', 'restore_failed'):
            state.setdefault('reason','ssh_timeout')
            restore(state)


def start(operation):
    with life.locked():
        if RECEIPT.exists():
            state = read()
            if state['operation'] != operation:
                raise RuntimeError('UFW receipt belongs to a different operation')
            if state['phase'] == 'preparing':
                state['reason'] = 'apply_failed'
                restore(state)
            return
        operation_file = STATE / 'state.json'
        saved = json.loads(operation_file.read_text())
        accepted = saved.get('ufw_selection')
        if (saved.get('id') != operation or saved.get('config', {}).get('enable_ufw') is not True
                or not isinstance(accepted, dict)):
            raise UFWPreparationError('No confirmed UFW selection for this installation')
        if mode() == 'active':
            atomic(RECEIPT, dict(operation=operation, phase='already_active'))
            return
        if mode() != 'inactive':
            raise UFWPreparationError('UFW package is not installed')
        if enabled_at_boot():
            raise UFWPreparationError('UFW is configured to start at boot but is currently inactive')
        launcher = json.loads((STATE / 'launcher.json').read_text())
        plan = check_host(launcher['connection'])
        if accepted.get('mode') == 'absent' and not (STATE/'ufw-package.json').exists():
            raise UFWPreparationError('Missing UFW package installation receipt')
        if accepted.get('mode') not in ('absent','inactive') or accepted.get('plan') != plan:
            raise UFWPreparationError('UFW permissions or policies changed after confirmation')
        state = dict(operation=operation, id=str(uuid.uuid4()), deadline=int(time.time())+TIMEOUT,
                     plan=plan, intent=[], enable_intent=False, ordered_vpn_recovery=True, **launcher)
        package_receipt = STATE / 'ufw-package.json'
        if package_receipt.exists():
            state['package_installed'] = json.loads(package_receipt.read_text())['status'] == 'installed_inactive'
        state['panel_running'] = subprocess.run(['systemctl','is-active','--quiet','lazgate.service']).returncode == 0
        persist(state, 'preparing')
        try:
            def verify_prepared():
                if check_host(launcher['connection'])['changes']:
                    raise RuntimeError('UFW permissions changed before activation')

            txn.apply(state, life, persist, recovery(state), verify_prepared, txn.inspect_kernel,
                      lambda digest: command(sys.executable, __file__, 'enable', digest))
            state = read()
            if mode() != 'active':
                raise RuntimeError('UFW activation did not take effect')
            state['active_digest'] = txn.configuration_digest()
            command(str(BINARY), '-mode', 'ufw-verify', '-connection', state['connection'])
            # Only a response to a challenge issued after activation can commit.
            state['challenge'] = secrets.token_hex(32)
            persist(state, 'waiting')
            grant(state, 'add')
        except BaseException:
            state = read()
            state['reason'] = 'apply_failed'
            restore(state)
            raise


def check_health_url(url):
    status = command('curl', '--noproxy', '*', '--silent', '--show-error', '--max-time', '5',
                     '--output', '/dev/null', '--write-out', '%{http_code}', url)
    if status != '200':
        raise ValueError('Health endpoint returned HTTP ' + status)


def check_panel_paths(state):
    config = json.loads((STATE / 'initial-settings.json').read_text())
    domain = config['domain']
    checks = [
        ('panel_http', lambda: check_health_url('http://127.0.0.1:8088/healthz')),
        ('public_https', lambda: check_health_url('https://' + domain + '/healthz')),
        ('agent_grpc_tls', lambda: check_local_grpc_tls(domain)),
    ]
    state['verified'] = ['management_ssh']
    for name, check in checks:
        try:
            check()
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            state['failed_check'] = name
            state['reason'] = 'network_check_failed'
            restore(state)
            raise RuntimeError('Panel connectivity check failed: ' + name) from error
        state['verified'].append(name)


def check_local_grpc_tls(domain):
    # The native panel provisions a dedicated self-signed TLS certificate.
    # Require the expected server identity and HTTP/2 at the agent endpoint.
    trust = ssl.create_default_context(cafile='/opt/lazgate/keys/agent-grpc.crt')
    trust.set_alpn_protocols(['h2'])
    families = json.loads(command(str(BINARY), '-mode','grpc-families'))
    for family in families:
        address = '127.0.0.1' if family==4 else '::1'
        with socket.create_connection((address, 9443), timeout=4) as connection:
            with trust.wrap_socket(connection, server_hostname=domain) as tls:
                if tls.selected_alpn_protocol() != 'h2':
                    raise ValueError('Agent endpoint did not negotiate HTTP/2')



def confirm(attempt, proof):
    with life.locked():
        state = read()
        if state.get('id') != attempt or state['phase'] != 'waiting':
            raise RuntimeError('SSH confirmation no longer pending')
        if time.time() >= state['deadline']:
            restore(state)
            raise RuntimeError('SSH confirmation deadline expired')
        if not secrets.compare_digest(proof, state['challenge']):
            raise RuntimeError('SSH verification failed')
        if mode() != 'active':
            raise RuntimeError('UFW state changed')
        state['verified'] = ['management_ssh']
        failed_check = 'listener'
        try:
            txn.verify_listeners(state)
            failed_check = 'ufw_rules'
            if state.get('active_digest') != txn.configuration_digest():
                raise RuntimeError('UFW configuration changed during verification')
            failed_check = 'vpn_paths'
            # Three independent idle observers can each wait 12 seconds.
            state['unobserved'] = command(str(BINARY), '-mode', 'ufw-verify-paths', '-connection',
                                           state['connection'], timeout=max(1, min(60, state['deadline'] - time.time())))
        except (RuntimeError, subprocess.SubprocessError):
            state['reason'] = 'network_check_failed'
            state['failed_check'] = failed_check
            restore(state)
            raise
        if state.get('panel_running', True):
            check_panel_paths(state)
        if time.time() >= state['deadline']:
            restore(state)
            raise RuntimeError('SSH confirmation deadline expired')
        failed_check = 'ufw_rules'
        try:
            command(str(BINARY), '-mode','ufw-verify','-connection',state['connection'])
            failed_check = 'ownership'
            txn.publish_ownership(life,state)
            failed_check = 'ssh_key_cleanup'
            grant(state, 'remove')
            failed_check = 'ufw_rules'
            with txn.rule_file_lock():
                if state['active_digest'] != txn.configuration_digest():
                    state.update(reason='network_check_failed', failed_check='ufw_rules')
                    raise RuntimeError('UFW configuration changed during verification')
                failed_check = 'confirmation'
                if time.time() >= state['deadline']:
                    raise RuntimeError('SSH confirmation deadline expired')
                persist(state, 'confirmed')
        except Exception:
            state.setdefault('reason', 'verification_failed')
            state['failed_check'] = failed_check
            restore(state)
            raise
        life.remove_recovery_units(*recovery(state))


def uninstall():
    if not os.path.samestat(os.fstat(3), os.stat(life.LOCK)):
        raise RuntimeError('Expected the installer host lock')
    os.dup2(3, 7)
    with life.locked():
        state = read()
        if state['phase'] in ('rolled_back', 'already_active', 'failed'):
            return
        if state['phase'] != 'confirmed':
            raise RuntimeError('UFW verification or recovery still in progress')
        # SSH remains a host management permission. Other installed protocols
        # can retain a port even while their service is temporarily stopped.
        ssh_port = state['connection'].split()[3]
        shared_web = any(Path('/opt/lazgate/caddy-sites').glob('*.caddy'))
        registry = life.registry()['components']
        shared = shared_web or os.path.lexists('/etc/masque/masque.toml') or any(name in registry or life.exists_before(name) for name in life.PROFILES)
        consumers = json.loads(command(str(BINARY), '-mode','ufw-consumers','-shared='+str(shared).lower())) or []
        observed = mode()
        for change in list(state['intent']):
            if change.get('owner'):
                continue
            args = change['args']
            port = int(args[args.index('port')+1])
            proto = args[args.index('proto')+1]
            direction = 'outgoing' if args[1]=='out' else 'incoming'
            if direction=='incoming':
                if proto=='tcp' and (str(port)==ssh_port or shared_web and port in (80,443)):
                    continue
                covered = proto=='tcp' and port in (80,443,9443)
                consumer = life.remaining_ufw_listener_consumer('panel',port,proto,ignore_socket=covered,masque_checked=shared)
                if consumer:
                    continue
            dest = ipaddress.ip_network(args[args.index('to')+1])
            if any(f['family']==change['family'] and f['direction']==direction and
                   f.get('transport',proto)==proto and f.get('port',port)==port and
                   (not f.get('destination') or ipaddress.ip_network(f['destination']).overlaps(dest))
                   for f in consumers):
                continue
            if observed != 'absent':
                txn.rule(life, change, 'remove', observed)
            state['intent'].remove(change)
            persist(state, 'confirmed')


if __name__ == '__main__':
    action, identity = sys.argv[1:3]
    if action == 'package':
        install_package()
    elif action == 'uninstall':
        uninstall()
    elif action == 'enable':
        txn.enable_checked(identity, read, persist, life)
    elif action == 'start':
        try:
            start(identity)
        except UFWPreparationError as error:
            (STATE / 'error.txt').write_text(str(error)[:4096])
            raise
    elif action == 'register':
        register(identity, sys.argv[3], sys.argv[4])
    elif action == 'timeout':
        timeout(identity)
    elif action == 'confirm':
        confirm(identity, sys.stdin.readline().strip())
    else:
        raise ValueError('unknown UFW action')
