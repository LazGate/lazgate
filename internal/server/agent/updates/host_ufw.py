"""One host-local activation transaction, also invoked by its independent systemd timer."""
import hashlib
import json
import os
import pathlib
import subprocess
import sys
import time
import uuid

import lifecycle as life
import ufw_transaction as ufw_txn


def read(path):
    life.safe(path, False)
    return json.loads(pathlib.Path(path).read_text())


def save(path, value):
    life.atomic(path, json.dumps(value, sort_keys=True).encode())


def conflicting(identity):
    if os.path.lexists('/var/lib/lazgate/update-block.json') or ufw_txn.pending_installation(life, identity):
        return True
    path = '/var/lib/lazgate-installer/ufw.json'
    return os.path.lexists(path) and read(path)['phase'] not in ('rolled_back','already_active','confirmed','failed')


def transit_state(entries):
    """Preserve routing prerequisites and NAT for each existing routed VPN."""
    families = {}
    for entry in entries:
        if entry['direction'] != 'routed':
            continue
        family = entry['family']
        interfaces = families.setdefault(family, set())
        interfaces.update((entry['input_interface'], entry['output_interface']))
    result = {}
    for family, interfaces in families.items():
        key = 'net.ipv4.ip_forward' if family == 4 else 'net.ipv6.conf.all.forwarding'
        if ufw_txn.command('sysctl', '-n', key) != '1':
            raise RuntimeError(f'IPv{family} forwarding is disabled')
        for interface in sorted(interfaces):
            link, = json.loads(ufw_txn.command('ip', '-j', 'link', 'show', 'dev', interface))
            if 'UP' not in link['flags'] or link['operstate'] == 'DOWN':
                raise RuntimeError(f'VPN interface {interface} is down')
        tool = 'iptables' if family == 4 else 'ip6tables'
        rules = ufw_txn.command(tool, '-w', '5', '-t', 'nat', '-S')
        result[str(family)] = hashlib.sha256(rules.encode()).hexdigest()
    return result


def transition(directory, action, timer_attempt=None):
    """Called under the host operation lock, including from the local boot timer."""
    path = directory + '/ufw.json'
    def persist(state, phase):
        state['phase'] = phase
        save(path, state)

    def mode():
        return ufw_txn.inspect_mode(INSPECT_UFW)

    def units(state):
        callback = '/usr/bin/python3 ' + directory + '/worker.py ufw-timeout ' + state['id']
        return ufw_txn.recovery_units(state, pathlib.Path(directory), callback)

    def restore(state, reason):
        state.setdefault('reason', reason)
        persist(state, 'restoring')
        try:
            ufw_txn.restore_changes(state, life, mode)
            ufw_txn.rollback_ownership(life,state)
        except Exception:
            persist(state, 'restore_failed')
            raise
        persist(state, 'rolled_back')
        life.remove_recovery_units(*units(state))

    state = read(path) if os.path.exists(path) else None
    if action == 'ufw-package':
        plan = read(directory+'/plan.json')
        review = plan.get('ufw_activation')
        if (not review or review.get('blockers') or plan['inventory'].get('ufw_mode') != 'absent'
                or conflicting(plan['id'])):
            raise RuntimeError('No confirmed UFW package selection for this host')
        if state:
            print('transaction_started')
            return
        receipt_path = directory+'/ufw-package.json'
        if not os.path.exists(receipt_path) and mode() != 'absent':
            raise RuntimeError('UFW package state changed after review')
        ufw_txn.install_package(pathlib.Path(directory), mode, lambda path,value: save(str(path), value))
        package = read(receipt_path)
        if 'recovery_baseline' not in package:
            package['recovery_baseline'] = ufw_txn.recovery_baseline(life)
            save(receipt_path, package)
        print('installed_inactive')
        return
    if action == 'ufw-timeout':
        if not state or state['id'] != timer_attempt:
            return
        if state['phase'] in ('confirmed', 'rolled_back'):
            life.remove_recovery_units(*units(state))
        elif time.time() >= state['deadline'] or state['phase'] in ('restoring','restore_failed'):
            restore(state, 'ssh_timeout')
        return
    if state:
        if state['phase'] == 'rolled_back' and action in ('ufw-rollback','ufw-stage'):
            return
        if state['phase'] in ('rolled_back','restore_failed','restoring'):
            if state['phase'] != 'rolled_back':
                restore(state, 'recovery_interrupted')
            raise RuntimeError('Host UFW verification failed: ' + state['reason'])
        if state['phase'] == 'confirmed':
            life.remove_recovery_units(*units(state))
            return
        if state['phase'] == 'preparing' or time.time() >= state['deadline']:
            restore(state, 'activation_interrupted' if state['phase']=='preparing' else 'ssh_timeout')
            if action in ('ufw-stage', 'ufw-rollback'):
                return
            raise RuntimeError('Unconfirmed host UFW changes restored')
        if action == 'ufw-rollback':
            restore(state, 'verification_failed')
            return
    plan = read(directory + '/plan.json')
    review = plan.get('ufw_activation')
    if not review or review.get('blockers') or plan['inventory'].get('ufw_mode') not in ('absent','inactive'):
        raise RuntimeError('Missing accepted UFW activation plan')
    if conflicting(plan['id']):
        raise RuntimeError('Conflicting host operation during UFW activation')
    if action == 'ufw-stage':
        if state:
            return
        baseline = (read(directory+'/ufw-package.json')['recovery_baseline'] if plan['inventory']['ufw_mode']=='absent'
                    else review['recovery_baseline'])
        if mode() != 'inactive' or ufw_txn.recovery_baseline(life) != baseline:
            raise RuntimeError('UFW recovery baseline changed before activation')
        for change in review.get('changes', []):
            owner = change.get('owner')
            if owner:
                life.ufw_installation_owner(owner['component'], owner['installation'])
                if ufw_txn.existing_owner(life,change) is not None:
                    raise RuntimeError('Existing lifecycle record conflicts with proposed UFW rule')
        state = dict(id=str(uuid.uuid4()), deadline=int(time.time())+120, intent=[], enable_intent=False, ordered_vpn_recovery=True,
                     operation=plan['id'], plan=dict(changes=review.get('changes', []), entries=review['entries']))
        state['vpn_nat'] = transit_state(review['entries'])
        persist(state, 'preparing')
        try:
            state['staged_digest'] = ufw_txn.stage(state, life, persist, units(state), ufw_txn.inspect_kernel)
            persist(state, 'staged')
        except Exception as error:
            # Only fixed diagnostic codes leave the host. A subprocess can
            # include its inputs, paths or script contents in its exception.
            detail = getattr(error, 'stderr', None) or str(error)
            if isinstance(detail, bytes):
                detail = detail.decode(errors='replace')
            for message, code in (
                    ('UFW rule has external or uncertain ownership','ownership'),
                    ('Invalid installed VPN firewall marker','vpn_marker'),
                    ('UFW would rewrite unrelated persistent firewall configuration','rewrite'),
                    ('UFW would rewrite non-stock configuration','rewrite'),
                    ('UFW permanent rules changed','changed'),
                    ('Kernel filters changed','changed'),
                    ('UFW permanent and live rule presence differs','drift'),
                    ('Active kernel filter requires a coordinated host firewall plan','foreign_filter')):
                if message in detail:
                    state['stage_problem'] = code
                    break
            if isinstance(error, subprocess.CalledProcessError):
                state['stage_exit'] = int(error.returncode)
            restore(state, 'staging_failed')
        return
    if not state:
        raise RuntimeError('Missing host UFW receipt')
    if action == 'ufw-enable':
        if state['phase'] == 'waiting':
            return
        if state['phase'] != 'staged':
            raise RuntimeError('UFW rules are not staged')
        try:
            if ufw_txn.inspect_kernel() != state['kernel'] or ufw_txn.sysctl_settings() != state['sysctls']:
                raise RuntimeError('Kernel state changed after staging UFW rules')
            persist(state, 'preparing')
            # ufw.main exits its interpreter. Only this child runs the CLI.
            subprocess.run(['/usr/bin/python3', directory+'/worker.py', 'ufw-native-enable',state['id']],
                           check=True, timeout=30, pass_fds=(7,))
            state = read(path)
            if mode() != 'active':
                raise RuntimeError('Host UFW activation failed')
            state['active_digest'] = ufw_txn.configuration_digest()
            persist(state, 'waiting')
        except BaseException:
            restore(read(path), 'enable_failed')
            raise
        return
    if action != 'ufw-commit' or state['phase'] != 'waiting' or mode() != 'active' or time.time() >= state['deadline']:
        raise RuntimeError('Host firewall verification is no longer pending')
    if ufw_txn.configuration_digest() != state['active_digest']:
        restore(state, 'configuration_changed')
        raise RuntimeError('Host UFW configuration changed during verification')
    try:
        if transit_state(review['entries']) != state.get('vpn_nat', {}):
            raise RuntimeError('VPN NAT changed during UFW activation')
        ufw_txn.verify_listeners(state)
        ufw_txn.publish_ownership(life,state)
        with ufw_txn.rule_file_lock():
            if ufw_txn.configuration_digest() != state['active_digest']:
                state['reason'] = 'configuration_changed'
                raise RuntimeError('Host UFW configuration changed during verification')
            if time.time() >= state['deadline']:
                raise RuntimeError('UFW confirmation deadline expired')
            persist(state, 'confirmed')
    except BaseException:
        restore(state, 'verification_failed')
        raise
    life.remove_recovery_units(*units(state))


if __name__ == '__main__':
    directory = os.path.dirname(os.path.abspath(__file__))
    action = sys.argv[1]
    if action == 'ufw-native-enable':
        if not os.path.samestat(os.fstat(7), os.stat(life.LOCK)):
            raise RuntimeError('Missing host lock')
        path = directory+'/ufw.json'
        state = read(path)
        if state['id'] != sys.argv[2]:
            raise RuntimeError('Stale activation attempt')
        ufw_txn.enable_checked(state['staged_digest'], lambda: read(path),
                               lambda value,phase: save(path,dict(value,phase=phase)), life)
    else:
        with life.locked():
            transition(directory,action,sys.argv[2] if action=='ufw-timeout' else None)
            if action not in ('ufw-timeout','ufw-package'):
                receipt = read(directory+'/ufw.json')
                if action=='ufw-stage' and receipt['phase']=='rolled_back' and receipt.get('reason')=='staging_failed':
                    print('staging_failed:'+receipt.get('stage_action','preparation')+':'+str(receipt.get('stage_exit',''))+':'+receipt.get('stage_problem',''))
                else:
                    print(receipt['phase'])
