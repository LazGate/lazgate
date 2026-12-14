"""Host-local UFW transaction primitives shared by the installer and release executor."""
import base64
import contextlib
import datetime
import fcntl
import gettext
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import re
import runpy
import stat
import subprocess
import sys
import time
import uuid


def command(*args, timeout=30, **kwargs):
    return subprocess.check_output(args, text=True, timeout=timeout, **kwargs).strip()


def enabled_at_boot():
    values = re.findall(r'^ENABLED=(yes|no)\s*$', Path('/etc/ufw/ufw.conf').read_text(), re.M)
    if len(values) != 1:
        raise RuntimeError('Cannot determine configured UFW state')
    return values[0] == 'yes'


def recovery_units(state, directory, exec_start):
    unit = 'lazgate-settings-ufw-' + state['id']
    deadline = datetime.datetime.fromtimestamp(state['deadline'], datetime.timezone.utc)
    after = ['ufw.service']
    if state.get('ordered_vpn_recovery'):
        components = {e.get('component') for e in state['plan']['entries']}
        after.extend(unit_name for component, unit_name in
                     [('amnezia','awg-quick@awg0.service'), ('masque','laz-masque.service')]
                     if component in components)
    service = ('[Unit]\nDescription=Restore unconfirmed installer UFW changes\nAfter='+' '.join(after)+'\n'
               '[Service]\nType=oneshot\nRestart=on-failure\nRestartSec=5s\n'
               'ExecStart=' + exec_start + '\n')
    timer = ('[Unit]\nDescription=UFW confirmation deadline\n[Timer]\nOnCalendar=' +
             deadline.strftime('%Y-%m-%d %H:%M:%S UTC') + '\nPersistent=true\nAccuracySec=1s\n'
             '[Install]\nWantedBy=timers.target\n')
    return unit, str(directory / unit), {'timer': timer.encode(), 'service': service.encode()}


@contextlib.contextmanager
def rule_file_lock():
    fd = os.open('/run/ufw.lock', os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, 'r+') as lock:
        info = os.fstat(fd)
        if info.st_uid != 0 or info.st_mode & 0o022 or not stat.S_ISREG(info.st_mode):
            raise RuntimeError('Unsafe UFW lock')
        fcntl.lockf(fd, fcntl.LOCK_EX)
        yield lock


def configuration_digest():
    paths = [Path('/etc/default/ufw')]
    paths.extend(Path('/etc/ufw') / name for name in (
        'ufw.conf', 'user.rules', 'user6.rules', 'before.rules', 'after.rules',
        'before6.rules', 'after6.rules', 'before.init', 'after.init', 'sysctl.conf'))
    digest = hashlib.sha256()
    for path in paths:
        body = path.read_bytes() if path.exists() else b''
        digest.update(hashlib.sha256(body).digest())
    return digest.hexdigest()


def enable_checked(expected, read, persist, life):
    import ufw.util
    with rule_file_lock() as lock:
        if configuration_digest() != expected or enabled_at_boot() or layout_changes(life):
            raise RuntimeError('UFW configuration changed after planning')
        state = read()
        if state['phase'] != 'preparing' or time.time() >= state['deadline']:
            raise RuntimeError('UFW activation deadline expired')
        state['enable_intent'] = True
        persist(state, 'preparing')
        # Execute the native command while retaining its normal process lock
        # across the final comparison and enable.
        def inherited_lock(lockfile, dryrun):
            if lockfile != '/run/ufw.lock' or dryrun:
                raise RuntimeError('Unexpected UFW lock')
            return lock

        ufw.util.create_lock = inherited_lock
        ufw.util.release_lock = lambda _lock: None
        sys.argv = ['/usr/sbin/ufw', '--force', 'enable']
        runpy.run_path(sys.argv[0], run_name='__main__')


def layout_changes(life):
    # The stock enable command rewrites both user files to add logging chains.
    import ufw.backend_iptables
    import ufw.util
    gettext.install('ufw')
    # The backend validates argv[0] as its on-disk executable. SSH review and
    # update control scripts arrive on stdin and have no executable filename.
    caller = sys.argv[0]
    try:
        sys.argv[0] = '/usr/sbin/ufw'
        backend = ufw.backend_iptables.UFWBackendIptables(False)
    finally:
        sys.argv[0] = caller
    backend.initcaps()
    backend.dryrun = True
    changes = {}
    for ipv6, name in ((False, 'user.rules'), (True, 'user6.rules')):
        path = Path('/etc/ufw') / name
        life.safe(str(path), False)
        original = path.read_bytes()
        parts = []
        writer = ufw.util.write_to_file
        try:
            ufw.util.write_to_file = lambda _fd, text: parts.append(text)
            backend._write_rules(ipv6)
        finally:
            ufw.util.write_to_file = writer
        normalized = ''.join(parts).encode()
        if normalized != original:
            if original != (Path('/usr/share/ufw/iptables') / name).read_bytes():
                raise RuntimeError('UFW would rewrite non-stock configuration: ' + name)
            changes[name] = (original, normalized)
    return changes


def prepare_layout(state, life, persist):
    with rule_file_lock():
        changes = layout_changes(life)
        state['layouts'] = {
            name: dict(file=life.settings_file('/etc/ufw/' + name),
                       normalized=hashlib.sha256(normalized).hexdigest())
            for name, (_, normalized) in changes.items()
        }
        persist(state, 'preparing')
        for name, (original, normalized) in changes.items():
            path = Path('/etc/ufw') / name
            if path.read_bytes() != original:
                raise RuntimeError('UFW configuration changed during preparation')
            replacement = dict(state['layouts'][name]['file'],
                               content=base64.b64encode(normalized).decode())
            life.restore_settings_file(str(path), replacement)


def restore_layout(state, life):
    with rule_file_lock():
        for name, layout in state.get('layouts', {}).items():
            path = Path('/etc/ufw') / name
            original = base64.b64decode(layout['file']['content'])
            current = path.read_bytes()
            if hashlib.sha256(current).hexdigest() == layout['normalized']:
                life.restore_settings_file(str(path), layout['file'])
            elif current != original:
                state.setdefault('external_edits', []).append(name)


def rule(life, change, action, expected_mode="inactive"):
    family = change['family']
    path = Path('/etc/ufw/user6.rules' if family == 6 else '/etc/ufw/user.rules')
    digest = hashlib.sha256(path.read_bytes()).hexdigest()
    args = list(change['args']) + ['comment', 'lazgate-' + change['marker']]
    if action == 'remove':
        args.insert(1 if args[0] == 'route' else 0, 'delete')
    command('/usr/bin/python3', '-', action, str(family), digest, *args,
            input=life.UFW_CHANGE_SOURCE, stderr=subprocess.PIPE, env=dict(os.environ, LC_ALL='C', LAZGATE_EXPECTED_UFW_MODE=expected_mode))


# iptables -S canonicalizes module ordering and prints owner IDs numerically.
def lazgate_filter_rule(line, family):
    import ipaddress
    import shlex
    fields = shlex.split(line)
    chains = {'LZ_MASQUE_IN':'INPUT', 'LZ_MASQUE_FWD':'FORWARD',
              'LZC_GUARD_IN':'FORWARD', 'LZC_GUARD_OUT':'OUTPUT'}
    if any(fields in (['-N',chain], ['-A',base,'-j',chain]) for chain,base in chains.items()):
        return True
    if len(fields) < 4 or fields[0] != '-A':
        return False
    chain, target = fields[1], fields[-1]
    if fields[-2] != '-j':
        return False
    args = fields[2:-2]
    if chain in ('INPUT','FORWARD') and target=='DROP':
        set_name = 'lz'+hashlib.sha256(b'awg0').hexdigest()[:12]+str(family)
        return args == ['-i','awg0','-m','set','--match-set',set_name,'dst','-m','comment','--comment','lazgate-awg-geoip']
    if len(args)%2:
        return False
    pairs = list(zip(args[::2],args[1::2]))
    if chain in ('INPUT','FORWARD'):
        for pair in (('-m','comment'),('--comment','lazgate-awg')):
            if pair not in pairs: return False
            pairs.remove(pair)
        iface = 'awg0'
    else:
        iface = 'masque0'
    if chain in ('INPUT','LZ_MASQUE_IN') and target=='ACCEPT':
        for proto in (('udp',) if chain=='INPUT' else ('tcp','udp')):
            ports = [v for k,v in pairs if k=='--dport' and v.isdecimal() and 0<int(v)<65536]
            if ports and sorted(pair for pair in pairs if pair!=('-m',proto))==sorted([('-p',proto),('--dport',ports[0])]):
                return True
    if chain in ('FORWARD','LZ_MASQUE_FWD') and target=='ACCEPT':
        for k, v in pairs:
            if k not in ('-s','-d'): continue
            try: net = ipaddress.ip_network(v, strict=True)
            except ValueError: continue
            if net.version!=family or not net.prefixlen: continue
            expected = [(k,v),('-i' if k=='-s' else '-o',iface)]
            if k=='-d':
                state=next((v for k,v in pairs if k=='--ctstate'), '')
                if set(state.split(','))!={'RELATED','ESTABLISHED'}: continue
                expected += [('-m','conntrack'),('--ctstate',state)]
            if sorted(pairs)==sorted(expected): return True
    if chain=='LZC_GUARD_IN':
        if target=='DROP': return pairs in ([('-i','awg0')],[('-i','masque0')])
        if target=='RETURN':
            for src in ('awg0','masque0'):
                for proto,flag,values in [('icmp','--icmp-type',('3/4','fragmentation-needed')),
                                         ('ipv6-icmp','--icmpv6-type',('2','packet-too-big'))]:
                    for value in values:
                        expected=[('-i',src),('-o','lz-awg-out'),('-p',proto),
                                  ('-m','icmp6' if proto=='ipv6-icmp' else 'icmp'),(flag,value),('-m','conntrack'),('--ctstate','RELATED')]
                        if sorted(pairs)==sorted(expected): return True
    if chain=='LZC_GUARD_OUT':
        if target=='RETURN':
            return pairs in ([('-m','addrtype'),('--dst-type','LOCAL')],[('-m','mark'),('--mark','0x40000000/0x40000000')])
        if target=='DROP':
            return (sorted(pairs)==sorted([('-m','mark'),('--mark','0x40000000/0x40000000'),('-o','lz-awg-out')]) or
                    len(pairs)==2 and pairs[0]==('-m','owner') and pairs[1][0]=='--uid-owner' and
                    (pairs[1][1]=='masque' or pairs[1][1].isdecimal()))
    return False


def verify_native_filters(state):
    for tool, baseline in state.get('kernel', {}).items():
        family = 4 if tool=='iptables' else 6
        expected = [line for line in baseline if lazgate_filter_rule(line,family)]
        current = command(tool,'-w','5','-S').splitlines()
        actual = [line for line in current if lazgate_filter_rule(line,family)]
        if actual != expected:
            raise RuntimeError('Installed VPN filter rules or their order changed during UFW activation')
        for chain,guard in [('OUTPUT','LZC_GUARD_OUT'),('FORWARD','LZC_GUARD_IN')]:
            jump = '-A '+chain+' -j '+guard
            if jump in expected:
                first = next(line for line in current if line.startswith('-A '+chain+' '))
                if first != jump:
                    raise RuntimeError('Cascade guard must precede other rules in '+chain)


def inspect_kernel():
    snapshots = {}
    for tool, prefix in (('iptables', 'ufw'), ('ip6tables', 'ufw6')):
        lines = command(tool, '-w', '5', '-S').splitlines()
        stock = stock_hooks(prefix)
        for line in lines:
            if line.startswith('-P ') and line.endswith(' ACCEPT'):
                continue
            if line not in stock and not lazgate_filter_rule(line,4 if tool=='iptables' else 6):
                raise RuntimeError('Active kernel filter requires a coordinated host firewall plan')
        snapshots[tool] = lines
    return snapshots


def stock_hooks(prefix):
    lines = []
    for direction in ('input', 'output', 'forward'):
        for group in ('before-logging', 'before', 'after', 'after-logging', 'reject', 'track'):
            name = prefix + '-' + group + '-' + direction
            lines.extend(('-A ' + direction.upper() + ' -j ' + name, '-N ' + name))
    return lines


def restore_kernel(state):
    # UFW deliberately leaves empty primary chains and jumps on disable.
    # Remove just stock hooks that this activation added, preserving the
    # ordering and presence of hooks from any earlier manual activation.
    for tool, baseline in state.get('kernel', {}).items():
        current = command(tool, '-w', '5', '-S').splitlines()
        hooks = stock_hooks('ufw' if tool == 'iptables' else 'ufw6')
        for action, inverse in (('-A', '-D'), ('-N', '-X')):
            for line in hooks:
                if line.startswith(action + ' ') and line not in baseline and line in current:
                    parts = line.split()
                    chain = parts[-1]
                    if any(item.startswith('-A ' + chain + ' ') for item in current):
                        continue
                    command(tool, '-w', '5', inverse, *parts[1:])


def native_repair_commands(baseline, current, family, markers):
    """Merge missing rules from the managed boot paths into the live chains."""
    amnezia = '/etc/lazgate-amnezia-ufw' in markers
    masque = '/etc/masque/.lazgate-ufw-listeners' in markers

    def managed(line):
        return lazgate_filter_rule(line, family) and (
            amnezia and line.startswith(('-A INPUT ', '-A FORWARD ')) and line.endswith(' -j ACCEPT') or
            masque and 'LZ_MASQUE_' in line)

    commands = [line for line in baseline if line.startswith('-N ') and
                managed(line) and line not in current]
    chains = {line.split()[1] for line in baseline if line.startswith('-A ') and managed(line)}
    for chain in sorted(chains):
        prefix = '-A '+chain+' '
        expected = [line for line in baseline if line.startswith(prefix)]
        actual = [line for line in current if line.startswith(prefix)]
        # Work backwards from surviving native anchors. Foreign rules keep
        # their relative order and are never copied from the old snapshot.
        anchors = [(i, line) for i, line in enumerate(actual) if line in expected or lazgate_filter_rule(line, family)]
        position = len(actual) + 1
        for line in reversed(expected):
            if anchors and anchors[-1][1] == line:
                index, _ = anchors.pop()
                position = index + 1
            elif managed(line):
                commands.append('-I '+chain+' '+str(position)+' '+line[len(prefix):])
        if anchors:
            raise RuntimeError('Installed VPN filter order changed during recovery')
    return commands


def recover_native_filters(state):
    markers = {item['marker'] for item in state.get('vpn_boot', [])}
    for tool, baseline in state.get('kernel', {}).items():
        current = command(tool, '-w', '5', '-S').splitlines()
        commands = native_repair_commands(baseline, current, 4 if tool == 'iptables' else 6, markers)
        if commands:
            command(tool+'-restore', '--wait', '5', '--noflush',
                    input='*filter\n'+'\n'.join(commands)+'\nCOMMIT\n')


def sysctl_settings():
    defaults = Path('/etc/default/ufw').read_text()
    for setting, allowed in (('IPT_SYSCTL', '/etc/ufw/sysctl.conf'), ('IPT_MODULES', ''), ('IPV6', 'yes')):
        values = re.findall(r'^' + setting + r'=(.*)$', defaults, re.M)
        if len(values) != 1 or values[0].strip().strip('"') != allowed:
            raise RuntimeError('Unsupported UFW setting: ' + setting)
    config = Path('/etc/ufw/sysctl.conf')
    package = command('dpkg-query', '-W', '-f=${Conffiles}', 'ufw')
    if not any(row.split() == [str(config), hashlib.md5(config.read_bytes()).hexdigest()] for row in package.splitlines()):
        raise RuntimeError('Custom UFW sysctl configuration requires a host plan')
    values = {}
    for line in config.read_text().splitlines():
        if line.strip() and not line.lstrip().startswith('#'):
            key, target = line.split('=', 1)
            path = Path('/proc/sys') / key.strip()
            if path.exists():
                values[str(path)] = [path.read_text().strip(), target.strip()]
    return values


def restore_sysctls(state):
    for path, (original, target) in state.get('sysctls', {}).items():
        setting = Path(path)
        if original != target and setting.exists() and setting.read_text().strip() == target:
            setting.write_text(original + '\n')


def recovery_baseline(life):
    """Fingerprint the state needed to reverse activation before touching the host."""
    if enabled_at_boot():
        raise RuntimeError('UFW is configured to start at boot but is currently inactive')
    configuration = configuration_digest()
    layout_changes(life)
    state = dict(configuration=configuration, kernel=inspect_kernel(), sysctls=sysctl_settings())
    if configuration_digest() != configuration:
        raise RuntimeError('UFW configuration changed during inspection')
    return hashlib.sha256(json.dumps(state, sort_keys=True).encode()).hexdigest()


def public_listeners():
    listeners = set()
    for family in ('-4', '-6'):
        for row in command('ss', family, '-H', '-lntu').splitlines():
            fields = row.split()
            address = fields[4].rsplit(':', 1)[0].strip('[]').split('%')[0]
            if address != '*' and ipaddress.ip_address(address).is_loopback:
                continue
            listeners.add(' '.join((family, fields[0], fields[4])))
    return sorted(listeners)


def verify_listeners(state):
    verify_native_filters(state)
    missing = set(state.get('listeners', [])) - set(public_listeners())
    if missing:
        raise RuntimeError('Previously listening socket disappeared: ' + ', '.join(sorted(missing)))


def ownership_record(life, change):
    owner = change['owner']
    return dict(installation=owner['installation'], family=str(change['family']), port=owner['port'],
                transport=owner['transport'], marker=change['marker'], phase='confirmed',
                watchdog_version=life.VERSION)

def existing_owner(life, change):
    owner = change['owner']
    return life.ufw_record(owner['installation'], str(change['family']), owner['port'], owner['transport'])

def publish_ownership(life, state):
    for change in state['intent']:
        if not change.get('owner'):
            continue
        owner = change['owner']
        life.ufw_installation_owner(owner['component'], owner['installation'])
        item = ownership_record(life, change)
        current = existing_owner(life, change)
        if current is not None and current != item:
            raise RuntimeError('Firewall rule ownership changed during verification')
        life.ufw_change_listener(item, 'verify', mode='active')
        if current is None:
            life.save_ufw_record(item)

def rollback_ownership(life,state):
    for change in state['intent']:
        if change.get('owner') and existing_owner(life,change)==ownership_record(life,change):
            life.remove(life.ufw_owned_record_path(ownership_record(life,change)))


AWG_CONFIG = Path('/etc/amnezia/amneziawg/awg0.conf')
AWG_DIRECT_GUARD = 'if test -x /usr/sbin/ufw; then ufw_status=$(LC_ALL=C /usr/sbin/ufw status) || exit $?; case "$ufw_status" in "Status: inactive"*) ;; *) echo "AmneziaWG with active UFW requires a clean LazGate VPN installation" >&2; exit 1 ;; esac; fi'


def awg_hook_edits(content, identity):
    # Patch only generated filter commands. NAT, forwarding sysctls, ACLs and
    # credentials stay on disk. The receipt contains only the matched fragments.
    edits = []
    filt = re.compile(r'(?<![\w/-])(?:ip6tables|iptables) -(?:I|D) (?:INPUT|FORWARD) [^;\n]*? -m comment --comment lazgate-awg -j ACCEPT(?=;|$)')
    for line in content.splitlines():
        if not re.match(r'^\s*(?:PreUp|PostUp|PostDown)\s*=',line):
            continue
        fragments = [AWG_DIRECT_GUARD] if AWG_DIRECT_GUARD in line else []
        fragments += [match.group() for match in filt.finditer(line)]
        for original in fragments:
            if original != AWG_DIRECT_GUARD:
                tool, action, rest = original.split(' ',2)
                if not lazgate_filter_rule('-A '+rest,6 if tool=='ip6tables' else 4):
                    raise RuntimeError('Unrecognized AmneziaWG boot hook')
            if not any(item[0]==original for item in edits):
                edits.append([original, ': lazgate-ufw-'+identity+'-'+str(len(edits))+'-end'])
    return edits


def write_awg_hooks(life, edits, reverse):
    import tempfile
    life.safe(str(AWG_CONFIG),False)
    info=AWG_CONFIG.stat()
    if info.st_uid or info.st_mode & 0o077 or not stat.S_ISREG(info.st_mode):
        raise RuntimeError('Unsafe AmneziaWG configuration')
    original=AWG_CONFIG.read_text()
    lines=original.splitlines(keepends=True)
    for i,line in enumerate(lines):
        if not re.match(r'^\s*(?:PreUp|PostUp|PostDown)\s*=',line): continue
        for before,after in edits:
            line=line.replace(after,before) if reverse else line.replace(before,after)
        lines[i]=line
    content=''.join(lines)
    if content==original: return
    fd,tmp=tempfile.mkstemp(dir=AWG_CONFIG.parent)
    try:
        with os.fdopen(fd,'w') as dst:
            os.fchown(dst.fileno(),info.st_uid,info.st_gid)
            os.fchmod(dst.fileno(),stat.S_IMODE(info.st_mode))
            dst.write(content)
            dst.flush()
            os.fsync(dst.fileno())
        os.replace(tmp,AWG_CONFIG)
        sync_directory(AWG_CONFIG.parent)
    finally:
        if os.path.exists(tmp): os.unlink(tmp)


def sync_directory(path):
    fd=os.open(path,os.O_DIRECTORY)
    try: os.fsync(fd)
    finally: os.close(fd)


def prepare_vpn_boot(state,life,persist):
    import tempfile
    components={e.get('component') for e in state['plan'].get('entries',[])}
    for component,config,marker,mode in (
            ('amnezia',AWG_CONFIG,Path('/etc/lazgate-amnezia-ufw'),0o644),
            ('masque',Path('/etc/masque/masque.toml'),Path('/etc/masque/.lazgate-ufw-listeners'),0o600)):
        if component not in components or not config.exists(): continue
        life.safe(str(config),False)
        life.safe(str(marker))
        if marker.exists():
            st=marker.stat()
            if st.st_uid or not stat.S_ISREG(st.st_mode) or stat.S_IMODE(st.st_mode)!=mode:
                raise RuntimeError('Invalid installed VPN firewall marker')
            continue
        owner=life.registry()['components'].get(component,{})
        life.ufw_installation_owner(component,owner.get('installation_id'))
        edits=awg_hook_edits(config.read_text(),state['id']) if component=='amnezia' else []
        item=dict(marker=str(marker),edits=edits)
        state.setdefault('vpn_boot',[]).append(item)
        persist(state,'preparing')
        fd,tmp=tempfile.mkstemp(dir=marker.parent)
        try:
            with os.fdopen(fd,'w') as f:
                os.fchmod(f.fileno(),mode)
                f.write(state['id']);f.flush();os.fsync(f.fileno())
            os.link(tmp,marker)
            sync_directory(marker.parent)
        finally: os.unlink(tmp)
        if edits:
            item['before_sha256']=hashlib.sha256(config.read_bytes()).hexdigest()
            write_awg_hooks(life,edits,False)
            item['after_sha256']=hashlib.sha256(config.read_bytes()).hexdigest()
            persist(state,'preparing')


def restore_vpn_boot(state,life):
    for item in reversed(state.get('vpn_boot',[])):
        marker=Path(item['marker'])
        life.safe(str(marker))
        if marker.exists():
            if marker.read_text()!=state['id']:
                raise RuntimeError('VPN firewall marker changed during recovery')
            if item['edits']: write_awg_hooks(life,item['edits'],True)
            marker.unlink()
            sync_directory(marker.parent)


def stage(state, life, persist, units, kernel_snapshot):
    """The host lock is held by the caller through preparation and activation."""
    state['stage_action'] = 'listeners'
    state['listeners'] = public_listeners()
    state['stage_action'] = 'watchdog'
    life.install_recovery_units(*units)
    state['stage_action'] = 'kernel'
    state['kernel'] = kernel_snapshot()
    persist(state, 'preparing')
    state['stage_action'] = 'vpn_boot'
    prepare_vpn_boot(state,life,persist)
    state['stage_action'] = 'layout'
    prepare_layout(state, life, persist)
    for change in state['plan']['changes']:
        change = dict(change, marker=str(uuid.uuid4()))
        state['intent'].append(change)
        persist(state, 'preparing')
        state['stage_action'] = 'rule'
        rule(life, change, 'append')
    state['stage_action'] = 'configuration'
    digest = configuration_digest()
    if kernel_snapshot() != state['kernel']:
        raise RuntimeError('Kernel filters changed during UFW preparation')
    state['stage_action'] = 'sysctl'
    state['sysctls'] = sysctl_settings()
    persist(state, 'preparing')
    return digest


def apply(state, life, persist, units, verify_prepared, kernel_snapshot, enable):
    digest = stage(state, life, persist, units, kernel_snapshot)
    verify_prepared()
    enable(digest)


def restore_changes(state, life, mode):
    if state.get('enable_intent') and (enabled_at_boot() or mode() == 'active'):
        command('ufw', '--force', 'disable')
    if enabled_at_boot() or mode() != 'inactive':
        raise RuntimeError('Previous inactive UFW state could not be restored')
    restore_vpn_boot(state,life)
    if state.get('enable_intent'):
        restore_kernel(state)
        restore_sysctls(state)
    for change in reversed(state['intent']):
        rule(life, change, 'remove')
    restore_layout(state, life)
    if state.get('vpn_boot'):
        recover_native_filters(state)
    verify_native_filters(state)


def check_package_install():
    # openssh-server can own applications.d before ufw is installed.
    root = Path('/etc/ufw')
    if root.is_symlink() or (root.exists() and any(
            item.name != 'applications.d' for item in root.iterdir())):
        raise RuntimeError('Existing UFW configuration requires review before installing the package')
    if os.path.lexists('/etc/default/ufw') or os.path.lexists('/etc/systemd/system/ufw.service'):
        raise RuntimeError('Existing UFW configuration requires review before installing the package')
    if command('dpkg', '--audit'):
        raise RuntimeError('Complete the pending package operation before installing UFW')


def install_package(directory, mode, atomic):
    import tempfile
    receipt = directory / 'ufw-package.json'
    previous = json.loads(receipt.read_text()) if receipt.exists() else {}
    if previous.get('status') != 'installing':
        observed = mode()
        if observed != 'absent':
            if previous and (observed != 'inactive' or enabled_at_boot()):
                raise RuntimeError('UFW package activation state changed during installation')
            return
        check_package_install()
        atomic(receipt, dict(previous='absent', status='installing'))
    elif Path('/etc/ufw/ufw.conf').exists() and enabled_at_boot():
        raise RuntimeError('UFW package activation state changed during installation')
    # Override only this package's debconf question for the lifetime of
    # apt. A host-wide preseed may otherwise enable UFW in postinst.
    with tempfile.TemporaryDirectory(dir=directory) as tmp:
        db = Path(tmp) / 'debconf'
        db.write_text('Name: ufw/enable\nTemplate: ufw/enable\nValue: false\nOwners: ufw\nFlags: seen\n\n')
        env = dict(os.environ, DEBIAN_FRONTEND='noninteractive',
                   DEBCONF_DB_OVERRIDE='File{filename:' + str(db) + ' readonly:true}')
        subprocess.run(['apt-get', '-y', '--no-remove', '--no-install-recommends',
                        'install', 'ufw', 'nftables'], env=env, check=True)
    if mode() != 'inactive' or enabled_at_boot():
        raise RuntimeError('UFW did not install in the inactive state')
    atomic(receipt, dict(previous='absent', status='installed_inactive'))

def pending_installation(life, ignore=None):
    """Use the host's existing operation receipts to detect a pending change."""
    root = Path(life.PROVISIONING_ROOT)
    if not os.path.lexists(root):
        return False
    life.safe(str(root))
    for receipt in root.glob('*/firewall/ufw.json'):
        life.safe(str(receipt), False)
        operation = receipt.parents[1].name
        if ignore == operation:
            continue
        state = json.loads(receipt.read_text())
        if state['operation'] != operation or state['phase'] not in ('confirmed', 'rolled_back'):
            return True
    return False


def inspect_mode(script):
    report = command('/bin/sh', '-c', script)
    if report not in ('UFW: absent', 'UFW: inactive', 'UFW: active'):
        raise RuntimeError('Invalid UFW status report')
    return report.split()[1]
