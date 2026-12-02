#!/bin/sh
set -eu
LAZGATE_PROCEDURE_PATH=$0
export LAZGATE_PROCEDURE_PATH
exec python3 - 'caddy' "$@" 3<&0 <<'LAZGATE_UNINSTALL_PYTHON'
"""Versioned LazGate host lifecycle procedure; no control-plane credentials."""
import contextlib
import fcntl
import glob
import hashlib
import json
import os
import pathlib
import re
import shutil
import stat
import subprocess
import sys
import tempfile
import uuid

ROOT = '/var/lib/lazgate'
LOCK = '/run/lazgate-host.lock'
VERSION = '1.0.0'
CADDY_SITES = '/opt/lazgate/caddy-sites'
OWNERS = '/var/lib/lazgate-provisioning/owners'
SYSTEMD_DIRS = ('/etc/systemd/system', '/run/systemd/system', '/usr/lib/systemd/system', '/lib/systemd/system')
NETWORK_INTEGRATION_DIRS = ('/etc/network/interfaces.d', '/etc/NetworkManager/system-connections', '/etc/modules-load.d')
PROFILES = {
    'hysteria': ('hysteria-server', 'lazgate-hysteria-agent', '/etc/hysteria',
                 ['/usr/local/bin/hysteria'], ['/var/lib/hysteria', '/var/lib/lazgate-hysteria-files'], 'hysteria'),
    'amnezia': ('awg-quick@awg0', 'lazgate-amnezia-agent', '/etc/amnezia/amneziawg/awg0.conf',
                [], [], None),
    'masque': ('laz-masque', 'lazgate-masque-agent', '/etc/masque',
               ['/usr/local/bin/laz-masque-server', '/usr/local/bin/laz-masque-probe'],
               ['/var/lib/masque', '/usr/local/libexec/lazgate-masque-network'], 'masque'),
}
COMPONENTS = set(PROFILES) | {'cascade', 'caddy', 'amnezia-module', 'amnezia-tools'}


def safe(path, absent=True):
    """Reject symlinks in every ancestor, including dangling links."""
    for p in reversed(pathlib.Path(path).parents):
        if p.is_symlink():
            raise RuntimeError('symlink ancestor: ' + str(p))
    if os.path.islink(path):
        raise RuntimeError('symlink at managed path: ' + path)
    if not os.path.exists(path):
        if absent:
            return
        raise RuntimeError('missing managed path: ' + path)


def private_directory(path):
    safe(path)
    os.makedirs(path, mode=0o700, exist_ok=True)
    s = os.stat(path)
    if s.st_uid != 0 or not stat.S_ISDIR(s.st_mode) or s.st_mode & 0o077:
        raise RuntimeError('unsafe private directory: ' + path)


def atomic(path, content, mode=0o600):
    safe(path)
    parent = os.path.dirname(path)
    private_directory(parent)
    fd, pending = tempfile.mkstemp(prefix='.pending-', dir=parent)
    try:
        os.fchmod(fd, mode)
        with os.fdopen(fd, 'wb') as out:
            out.write(content)
            out.flush()
            os.fsync(out.fileno())
        os.replace(pending, path)
        d = os.open(parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(d)
        finally:
            os.close(d)
    finally:
        if os.path.exists(pending):
            os.unlink(pending)


def version_key(value):
    if not re.fullmatch(r'(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)', value):
        raise RuntimeError('invalid procedure version')
    return tuple(int(part) for part in value.split('.'))


def registry():
    path = ROOT + '/components.json'
    safe(path)
    if not os.path.exists(path):
        return {'schema': 1, 'components': {}}
    s = os.stat(path)
    if s.st_uid != 0 or stat.S_IMODE(s.st_mode) != 0o600:
        raise RuntimeError('unsafe component registry')
    with open(path) as src:
        r = json.load(src)
    if set(r) != {'schema', 'components'} or r['schema'] != 1 or not isinstance(r['components'], dict):
        raise RuntimeError('invalid registry schema')
    for component, item in r['components'].items():
        if component not in COMPONENTS or set(item) - {'origin', 'phase', 'versions', 'accounts', 'installation_id'} or not {'origin', 'phase', 'versions'}.issubset(item):
            raise RuntimeError('invalid component record')
        if item['origin'] not in ('lazgate', 'external', 'unknown') or item['phase'] not in ('installing', 'installed', 'cleaning'):
            raise RuntimeError('invalid component state')
        if 'installation_id' in item:
            if component not in PROFILES or str(uuid.UUID(item['installation_id'])) != item['installation_id']:
                raise RuntimeError('invalid installation provenance')
        for version, digest in item['versions'].items():
            version_key(version)
            if not re.fullmatch('[a-f0-9]{64}', digest):
                raise RuntimeError('invalid procedure checksum')
    return r


def save(r):
    atomic(ROOT + '/components.json', (json.dumps(r, sort_keys=True) + '\n').encode())


@contextlib.contextmanager
def locked():
    safe(LOCK)
    # /run/lock is system infrastructure; do not remove or chmod it.
    inherited = False
    try:
        inherited = os.path.samestat(os.fstat(7), os.stat(LOCK))
    except (OSError, ValueError):
        pass
    if inherited:
        fd = 7
    else:
        opened = os.open(LOCK, os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)
        os.dup2(opened, 7)
        if opened != 7:
            os.close(opened)
        fd = 7
    try:
        s = os.fstat(fd)
        if s.st_uid != 0 or not stat.S_ISREG(s.st_mode) or s.st_mode & 0o077:
            raise RuntimeError('unsafe host lock')
        fcntl.flock(fd, fcntl.LOCK_EX)
        yield
    finally:
        if not inherited:
            os.close(fd)



def run(*args, allowed=(0,), result=False):
    import shlex
    print('LAZGATE_ACTION_BEGIN ' + shlex.join(args), flush=True)
    process = subprocess.Popen(args, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, pass_fds=(7,))
    chunks = []
    size = 0
    for line in process.stdout:
        size += len(line)
        if size > 4 * 1024 * 1024:
            process.terminate()
            process.wait()
            raise RuntimeError('command output exceeded capture limit')
        chunks.append(line)
        print(line, end='', flush=True)
    code = process.wait()
    print('LAZGATE_ACTION_EXIT %d %d' % (code, code in allowed), flush=True)
    if code not in allowed:
        raise RuntimeError('command failed (%d): %s' % (code, args[0]))
    text = ''.join(chunks)
    return (text, code) if result else text


def present(path):
    return os.path.lexists(path)


def remove(path, links=False):
    print('root - filesystem: remove ' + path, flush=True)
    if not present(path):
        print('Already absent: ' + path, flush=True)
        return
    if links and os.path.islink(path):
        safe(os.path.dirname(path), False)
        os.unlink(path)
        return
    safe(path, False)
    if os.path.isdir(path):
        # shutil.rmtree uses fd-relative operations and does not follow links.
        if not shutil.rmtree.avoids_symlink_attacks:
            raise RuntimeError('safe recursive removal is unavailable')
        shutil.rmtree(path)
    else:
        os.unlink(path)
    if present(path):
        raise RuntimeError('resource remains: ' + path)
    print('Removed: ' + path, flush=True)


def stop(unit):
    state = run('systemctl', 'show', '-p', 'LoadState', '--value', unit).strip()
    if state == 'not-found':
        print('Already absent: ' + unit, flush=True)
        return
    if state not in ('loaded', 'masked', 'error', 'bad-setting'):
        raise RuntimeError('unknown unit state: ' + unit)
    run('systemctl', 'stop', unit)
    active = run('systemctl', 'show', '-p', 'ActiveState', '--value', unit).strip()
    if active not in ('inactive', 'failed'):
        raise RuntimeError('service still active: ' + unit)
    run('systemctl', 'disable', unit)


def package_present(name):
    output, code = run('dpkg-query', '-W', '-f=${db:Status-Status}', name, allowed=(0, 1), result=True)
    if code == 1:
        return False
    return output not in ('not-installed', 'config-files', '')


def exists_before(component):
    if component in PROFILES:
        service, agent, config, binaries, data, user = PROFILES[component]
        return any(present(p) for p in [config, '/etc/' + agent, '/var/lib/' + agent,
            '/etc/systemd/system/' + service + '.service', '/usr/local/bin/' + agent] + binaries)
    if component == 'amnezia-module':
        if package_present('amneziawg-dkms') or present('/sys/module/amneziawg'):
            return True
        return bool(glob.glob('/usr/src/amneziawg-*') or glob.glob('/var/lib/dkms/amneziawg/*'))
    if component == 'amnezia-tools':
        return package_present('amneziawg-tools') or shutil.which('awg') is not None or shutil.which('awg-quick') is not None
    if component == 'cascade':
        return present('/usr/local/bin/lazgate-cascade-utils') or present('/etc/lazgate-cascade')
    return any(present(p) for p in ('/opt/lazgate/bin/caddy', '/opt/lazgate/Caddyfile', '/etc/caddy', '/usr/bin/caddy', '/usr/local/bin/caddy'))


def procedure_path(component, version):
    if component not in COMPONENTS:
        raise RuntimeError('unknown component')
    version_key(version)
    return ROOT + '/uninstallers/' + component + '/' + version + '.sh'


def prepare(component, script, installation=None):
    """Called under the host lock, before any installation resource changes."""
    r = registry()
    item = r['components'].get(component)
    if item is None:
        item = {'origin': 'external' if exists_before(component) else 'lazgate',
                'phase': 'installing', 'versions': {}}
    if installation:
        if component not in PROFILES or str(uuid.UUID(installation)) != installation:
            raise RuntimeError('invalid bootstrap installation identity')
        previous = item.get('installation_id')
        if previous is not None and previous != installation:
            raise RuntimeError('component belongs to another installation')
        if previous is None and component in r['components']:
            # Never backfill an unproven owner from a request. Legacy intent
            # requires the existing marker; only new intent can precede it.
            ownership(component, installation)
        item['installation_id'] = installation
    if item['phase'] == 'cleaning':
        raise RuntimeError('component cleanup is incomplete; finish it before installing')
    if 'accounts' not in item:
        import pwd
        names = []
        if component in PROFILES:
            names = [name for name in (PROFILES[component][1], PROFILES[component][5]) if name]
        if component == 'caddy':
            names = ['lazgate-caddy']
        item['accounts'] = {}
        for name in names:
            try:
                pwd.getpwnam(name)
                item['accounts'][name] = 'external'
            except KeyError:
                item['accounts'][name] = 'lazgate'
    digest = hashlib.sha256(script).hexdigest()
    if VERSION in item['versions'] and item['versions'][VERSION] != digest:
        raise RuntimeError('procedure changed without a version bump')
    private_directory(ROOT)
    private_directory(ROOT + '/uninstallers')
    private_directory(ROOT + '/uninstallers/' + component)
    path = procedure_path(component, VERSION)
    atomic(path, script, 0o700)
    item['versions'][VERSION] = digest
    r['components'][component] = item
    save(r)
    if installation:
        bootstrap_owner(component, item, installation)


def inventory_files(patterns):
    """Read-only inventory follows system aliases (e.g. /lib -> /usr/lib).

    Mutation paths still pass safe(); inspecting an alias grants no ownership.
    """
    found = []
    for pattern in patterns:
        # scandir failures must not be interpreted as an empty inventory.
        root = pattern.split('*')[0].rstrip('/')
        if not os.path.isdir(root):
            root = os.path.dirname(root)
        if present(root):
            with os.scandir(root) as entries:
                list(entries)
        found.extend(glob.glob(pattern))
    return found


def systemd_definitions(exclude=()):
    """Read unit/drop-in targets, including externally linked definitions.

    This is inspection only: following a link never grants removal ownership.
    Directory aliases are visited once, and any inspection error is propagated.
    """
    visited = set()

    def inspect(directory):
        try:
            info = os.stat(directory)
            if not stat.S_ISDIR(info.st_mode):
                raise RuntimeError('not a directory')
            identity = (info.st_dev, info.st_ino)
            if identity in visited:
                return
            visited.add(identity)
            with os.scandir(directory) as entries:
                items = sorted(entries, key=lambda entry: entry.name)
        except (OSError, RuntimeError) as error:
            raise RuntimeError('cannot inspect systemd directory: ' + directory + ': ' + str(error)) from error
        for entry in items:
            path = entry.path
            try:
                info = entry.stat(follow_symlinks=True)
                if stat.S_ISDIR(info.st_mode):
                    yield from inspect(path)
                elif entry.name.endswith(('.service', '.conf')) and entry.name not in exclude:
                    # A systemd mask is intentionally empty, not an unreadable definition.
                    if os.path.islink(path) and os.path.realpath(path) == '/dev/null':
                        continue
                    # O_NONBLOCK prevents a malformed FIFO/device from hanging the probe.
                    fd = os.open(path, os.O_RDONLY | os.O_NONBLOCK)
                    try:
                        if not stat.S_ISREG(os.fstat(fd).st_mode):
                            raise RuntimeError('definition is not a regular file')
                        with os.fdopen(fd, 'r', errors='strict') as source:
                            fd = None
                            text = source.read()
                    finally:
                        if fd is not None:
                            os.close(fd)
                    yield path, text
            except (OSError, UnicodeError, RuntimeError) as error:
                raise RuntimeError('cannot read systemd definition: ' + path + ': ' + str(error)) from error

    for base in SYSTEMD_DIRS:
        try:
            os.lstat(base)
        except FileNotFoundError:
            continue
        except OSError as error:
            raise RuntimeError('cannot inspect systemd directory: ' + base + ': ' + str(error)) from error
        yield from inspect(base)


def amnezia_consumers():
    paths = inventory_files(['/etc/amnezia/amneziawg/*.conf'])
    if paths:
        return 'remaining tunnel configuration'
    links = json.loads(run('ip', '-j', '-d', 'link', 'show'))
    if any(link.get('linkinfo', {}).get('info_kind') == 'amneziawg' for link in links):
        return 'remaining tunnel interface'
    interfaces = run('awg', 'show', 'interfaces').strip() if shutil.which('awg') else ''
    if interfaces:
        return 'remaining Amnezia interface'
    for base in SYSTEMD_DIRS:
        units = inventory_files([base + '/awg-quick@*.service', base + '/*/awg-quick@*.service'])
        # The package template implements the tools; only instances consume them.
        if any(os.path.basename(unit) != 'awg-quick@.service' for unit in units):
            return 'remaining enabled or disabled tunnel unit'
    for agent in ('amnezia', 'masque'):
        if present('/etc/lazgate-' + agent + '-agent/cascade-routing.json'):
            return 'remaining cascade participant'
    if present('/etc/lazgate-cascade/conf.json'):
        return 'remaining cascade routing configuration'
    for path, text in systemd_definitions(exclude=('awg-quick@.service',)):
        if re.search(r'\b(awg|awg-quick|amneziawg)\b', text):
            return 'remaining service or drop-in references Amnezia'
    for base in NETWORK_INTEGRATION_DIRS:
        if not os.path.isdir(base):
            continue
        for filename in os.listdir(base):
            path = os.path.join(base, filename)
            safe(path)
            if os.path.isfile(path) and re.search(r'\b(awg|awg-quick|amneziawg)\b', pathlib.Path(path).read_text()):
                return 'remaining network or module integration'
    return ''


def consumers(component):
    if component in ('amnezia-module', 'amnezia-tools'):
        return amnezia_consumers()
    if component == 'cascade':
        if any(present(p) for p in ('/etc/lazgate-cascade/awg0.conf', '/etc/lazgate-cascade/masque0.conf',
                '/etc/lazgate-amnezia-agent/cascade-routing.json', '/etc/lazgate-masque-agent/cascade-routing.json',
                '/etc/amnezia/amneziawg/lz-awg-out.conf')):
            return 'remaining cascade participant or tunnel'
        config = '/etc/lazgate-cascade/conf.json'
        if present(config):
            safe(config)
            if json.loads(pathlib.Path(config).read_text()).get('sources'):
                return 'remaining cascade routing sources'
        return ''
    if component == 'caddy':
        if inventory_files(['/opt/lazgate/caddy-sites/*.caddy']):
            return 'remaining Caddy site'
        expected = '{\n  servers {\n    protocols h1 h2\n  }\n}\nimport /opt/lazgate/caddy-sites/*.caddy\n'
        path = '/opt/lazgate/Caddyfile'
        if present(path):
            safe(path)
            if pathlib.Path(path).read_text() != expected:
                return 'unknown or nonempty Caddy root configuration'
        if present('/etc/systemd/system/lazgate-caddy.service.d'):
            return 'Caddy service overrides require review'
        sites = '/opt/lazgate/caddy-sites'
        if present(sites):
            safe(sites)
            if set(os.listdir(sites)) - {'.web-lock'}:
                return 'remaining or unrecognized Caddy integration'
        if present('/opt/lazgate/bin/laz'):
            return 'LazGate panel remains installed'
        return ''
    raise RuntimeError('no consumer probe for component')


def purge_package(name):
    if package_present(name):
        # No autoremove and no removal of framework/compiler/header packages.
        run('dpkg', '--purge', name)
        if package_present(name):
            raise RuntimeError('package remains installed: ' + name)


def clean_cascade_network():
    import shlex
    commands = []
    def change(*args):
        commands.append(args)
    tables = {
        'mangle': ('LZC_IN', 'LZC_OUT', 'LZC_TUNNEL', 'LZC_S0', 'LZC_S1'),
        'filter': ('LZC_GUARD_IN', 'LZC_GUARD_OUT'),
    }
    hooks = {'mangle': ('-A PREROUTING -j LZC_IN', '-A OUTPUT -j LZC_OUT'),
             'filter': ('-A FORWARD -j LZC_GUARD_IN', '-A OUTPUT -j LZC_GUARD_OUT')}
    for tool in ('iptables', 'ip6tables'):
        if not shutil.which(tool):
            if present('/etc/lazgate-cascade/conf.json'):
                raise RuntimeError('cannot inspect cascade firewall: ' + tool)
            continue
        for table, managed in tables.items():
            rules = run(tool, '-w', '10', '-t', table, '-S').splitlines()
            existing = [chain for chain in managed if '-N ' + chain in rules]
            for rule in rules:
                fields = shlex.split(rule)
                if '-j' not in fields:
                    continue
                target = fields[fields.index('-j') + 1]
                if target in managed and fields[1] not in managed and rule not in hooks[table]:
                    raise RuntimeError('foreign reference to cascade chain: ' + target)
            for hook in hooks[table]:
                for _ in range(rules.count(hook)):
                    change(tool, '-w', '10', '-t', table, '-D', *shlex.split(hook)[1:])
            for chain in existing:
                change(tool, '-w', '10', '-t', table, '-F', chain)
            for chain in existing:
                change(tool, '-w', '10', '-t', table, '-X', chain)
        nat = run(tool, '-w', '10', '-t', 'nat', '-S').splitlines()
        rule = '-A POSTROUTING -o lz-awg-out -m mark --mark 0x20000000/0x20000000 -j MASQUERADE'
        for _ in range(nat.count(rule)):
            change(tool, '-w', '10', '-t', 'nat', '-D', *shlex.split(rule)[1:])
    if shutil.which('ipset'):
        for name in run('ipset', 'list', '-name').splitlines():
            if re.fullmatch(r'lzc_[46]_[01]_[0-9]+(?:_new)?', name):
                change('ipset', 'destroy', name)
    if not shutil.which('ip'):
        if present('/etc/lazgate-cascade/conf.json'):
            raise RuntimeError('cannot inspect cascade routes')
        for args in commands:
            run(*args)
        return
    for family in ('-4', '-6'):
        rules = json.loads(run('ip', family, '-j', 'rule', 'show'))
        for rule in rules:
            if str(rule.get('table')) != '51823':
                continue
            mark = rule.get('fwmark')
            mask = rule.get('fwmask')
            if rule.get('priority') != 10123 or str(mark) not in ('0x20000000', '536870912') or str(mask) not in ('0x20000000', '536870912'):
                raise RuntimeError('foreign policy rule references cascade table')
            change('ip', family, 'rule', 'del', 'priority', '10123', 'fwmark', '0x20000000/0x20000000', 'lookup', '51823')
        # Query all tables: this succeeds even when the managed table is absent.
        routes = json.loads(run('ip', family, '-j', 'route', 'show', 'table', 'all'))
        for route in routes:
            if str(route.get('table')) != '51823':
                continue
            if route.get('dst') == 'default' and route.get('type') == 'unreachable' and route.get('metric') == 32760:
                change('ip', family, 'route', 'del', 'unreachable', 'default', 'metric', '32760', 'table', '51823')
            elif route.get('dst') == 'default' and route.get('dev') == 'lz-awg-out' and route.get('metric') == 10:
                change('ip', family, 'route', 'del', 'default', 'dev', 'lz-awg-out', 'metric', '10', 'table', '51823')
            else:
                raise RuntimeError('foreign route in cascade table; preserved')

    for args in commands:
        run(*args)


def cleanup_shared(component):
    if component == 'amnezia-module':
        status = run('dkms', 'status', '-m', 'amneziawg') if shutil.which('dkms') else ''
        versions = set(re.findall(r'^amneziawg[/,]\s*([^,:\s]+)', status, re.M))
        if versions - {'1.0.0'}:
            raise RuntimeError('unknown DKMS version; module preserved')
        if present('/sys/module/amneziawg'):
            run('modprobe', '-r', 'amneziawg')
        purge_package('amneziawg-dkms')
        if shutil.which('dkms'):
            status = run('dkms', 'status', '-m', 'amneziawg')
            for version in set(re.findall(r'^amneziawg[/,]\s*([^,:\s]+)', status, re.M)):
                if not re.fullmatch('[0-9A-Za-z.+~-]+', version):
                    raise RuntimeError('unknown DKMS version')
                run('dkms', 'remove', '-m', 'amneziawg', '-v', version, '--all')
        remove('/usr/src/amneziawg-1.0.0')
    elif component == 'amnezia-tools':
        purge_package('amneziawg-tools')
    elif component == 'caddy':
        stop('lazgate-caddy.service')
        for p in ('/etc/systemd/system/lazgate-caddy.service', '/opt/lazgate/bin/caddy', '/opt/lazgate/Caddyfile'):
            remove(p)
        if registry()['components'][component].get('accounts', {}).get('lazgate-caddy') == 'lazgate':
            clean_account('lazgate-caddy', '/opt/lazgate/caddy')
        sites = '/opt/lazgate/caddy-sites'
        if present(sites) and not (set(os.listdir(sites)) - {'.web-lock'}):
            remove(sites)
        binaries = '/opt/lazgate/bin'
        if present(binaries) and not os.listdir(binaries):
            os.rmdir(binaries)
        root = '/opt/lazgate'
        marker = root + '/.lazgate-installation'
        if present(root) and set(os.listdir(root)) == {'.lazgate-installation'}:
            safe(marker)
            if pathlib.Path(marker).read_text().strip() == 'native-v1':
                remove(marker)
                os.rmdir(root)
    elif component == 'cascade':
        clean_cascade_network()
        for unit in ('lazgate-cascade-utils.timer', 'lazgate-cascade-utils.service', 'lazgate-cascade-routing.service'):
            stop(unit)
            remove('/etc/systemd/system/' + unit)
        for p in ('/usr/local/bin/lazgate-cascade-utils', '/etc/lazgate-cascade', '/var/lib/lazgate-cascade'):
            remove(p)
    run('systemctl', 'daemon-reload')


def clean_shared(r, errors):
    if any(c in PROFILES and v['phase'] == 'installing' for c, v in r['components'].items()):
        print('Preserved shared dependencies: an installation is unfinished', flush=True)
        return
    for component in ('cascade', 'caddy', 'amnezia-module', 'amnezia-tools'):
        item = r['components'].get(component)
        if item is None:
            try:
                if exists_before(component):
                    errors.append('unknown provenance: ' + component)
                    print('Incomplete %s: provenance not recorded' % component, flush=True)
            except Exception as error:
                errors.append(str(error))
            continue
        try:
            reason = consumers(component)
            if reason:
                print('Preserved %s: %s' % (component, reason), flush=True)
                continue
            if item['origin'] == 'external':
                print('Preserved %s: external component' % component, flush=True)
                continue
            if item['origin'] != 'lazgate':
                raise RuntimeError('unknown provenance: ' + component)
            item['phase'] = 'cleaning'
            save(r)
            invoke_saved(component, 'shared-resources')
            del r['components'][component]
            save(r)
            remove(ROOT + '/uninstallers/' + component)
        except Exception as err:
            errors.append(str(err))
            print('Incomplete %s: %s' % (component, err), flush=True)


def detach_local(component):
    if component == 'hysteria':
        # The source configuration is removed with the selected installation;
        # no API request is made to the exit node.
        remove('/etc/hysteria/lazgate-cascade-client.yaml')
        remove('/etc/systemd/system/hysteria-server.service.d/60-lazgate-cascade.conf')
        return
    interface = 'awg0' if component == 'amnezia' else 'masque0'
    service, agent = PROFILES[component][:2]
    target = '/etc/' + agent + '/cascade-routing.json'
    link = '/etc/lazgate-cascade/' + interface + '.conf'
    if present(link):
        if not os.path.islink(link) or os.readlink(link) != target:
            raise RuntimeError('unrecognized cascade participant link')
        remove(link, links=True)
    remove(target)
    remove('/etc/systemd/system/' + service + '.service.d/60-lazgate-cascade.conf')
    others = [p for p in ('/etc/lazgate-cascade/awg0.conf', '/etc/lazgate-cascade/masque0.conf', '/etc/lazgate-amnezia-agent/cascade-routing.json', '/etc/lazgate-masque-agent/cascade-routing.json') if present(p)]
    routing = present('/etc/lazgate-cascade/conf.json')
    tunnel = present('/etc/amnezia/amneziawg/lz-awg-out.conf')
    if routing or others:
        run('/usr/local/bin/lazgate-cascade-utils', 'update')
    if not others and (routing or tunnel):
        clean_cascade_network()
        stop('awg-quick@lz-awg-out.service')
        links = json.loads(run('ip', '-j', 'link', 'show'))
        if any(link.get('ifname') == 'lz-awg-out' for link in links):
            run('awg-quick', 'down', '/etc/amnezia/amneziawg/lz-awg-out.conf')
            links = json.loads(run('ip', '-j', 'link', 'show'))
            if any(link.get('ifname') == 'lz-awg-out' for link in links):
                raise RuntimeError('outgoing tunnel remains active')
        remove('/etc/amnezia/amneziawg/lz-awg-out.conf')
        remove('/etc/lazgate-cascade/conf.json')
    run('systemctl', 'daemon-reload')


def clean_masque_network():
    if not shutil.which('iptables') and not present('/usr/local/libexec/lazgate-masque-network'):
        print('Already absent: MASQUE network implementation', flush=True)
        return
    for tool in ('iptables', 'ip6tables'):
        if tool == 'ip6tables' and not present('/proc/net/if_inet6'):
            continue
        for table, parent, chain in (('filter', 'INPUT', 'LZ_MASQUE_IN'),
                ('filter', 'FORWARD', 'LZ_MASQUE_FWD'), ('nat', 'POSTROUTING', 'LZ_MASQUE_NAT')):
            rules = run(tool, '-w', '10', '-t', table, '-S')
            if '-N ' + chain not in rules.splitlines():
                continue
            jump = '-A ' + parent + ' -j ' + chain
            for rule in rules.splitlines():
                if ('-j ' + chain) in rule and rule != jump:
                    raise RuntimeError('foreign reference to ' + chain)
            for _ in range(rules.splitlines().count(jump)):
                run(tool, '-w', '10', '-t', table, '-D', parent, '-j', chain)
            run(tool, '-w', '10', '-t', table, '-F', chain)
            run(tool, '-w', '10', '-t', table, '-X', chain)


def clean_certificate(component):
    if component not in ('hysteria', 'masque'):
        return
    prefix = 'lazgate-' + component
    paths = inventory_files(['/etc/letsencrypt/renewal/' + prefix + '-*.conf',
                             '/etc/letsencrypt/' + prefix + '-inactive/*.conf'])
    names = {os.path.basename(path)[:-5] for path in paths}
    for base in ('live', 'archive'):
        names.update(os.path.basename(path) for path in inventory_files(['/etc/letsencrypt/' + base + '/' + prefix + '-*']))
    for name in names:
        if not re.fullmatch(re.escape(prefix) + '-[a-f0-9]{64}', name):
            raise RuntimeError('unexpected certificate lineage')
        for base in ('live', 'archive'):
            remove('/etc/letsencrypt/' + base + '/' + name)
        remove('/etc/letsencrypt/renewal/' + name + '.conf')
        remove('/etc/letsencrypt/' + prefix + '-inactive/' + name + '.conf')
    for path in ('/etc/letsencrypt/renewal-hooks/deploy/' + prefix,
                 '/etc/letsencrypt/' + prefix + '-inactive',
                 '/etc/letsencrypt/' + prefix + '-hooks'):
        remove(path)


def clean_web(component):
    path = CADDY_SITES + '/' + component + '.caddy'
    backup = CADDY_SITES + '/.' + component + '-uninstall-backup'
    if not present(path) and not present(backup):
        return
    safe(path)
    safe(backup)
    source = path if present(path) else backup
    expected = '# LazGate route owner: ' + component
    text = pathlib.Path(source).read_text()
    if expected not in text.splitlines():
        raise RuntimeError('unrecognized Caddy fragment: ' + source)
    if present(path):
        if present(backup):
            raise RuntimeError('overlapping Caddy transaction; preserve both fragments')
        os.rename(path, backup)
    try:
        run('/opt/lazgate/bin/caddy', 'validate', '--config', '/opt/lazgate/Caddyfile', '--adapter', 'caddyfile')
        state = run('systemctl', 'show', '-p', 'ActiveState', '--value', 'lazgate-caddy.service').strip()
        if state == 'active':
            run('systemctl', 'reload', 'lazgate-caddy.service')
        elif state in ('inactive', 'failed'):
            print('Caddy is stopped; site removed without reload or start', flush=True)
        else:
            raise RuntimeError('Caddy state is not stable: ' + state)
    except Exception:
        os.rename(backup, path)
        raise
    remove(backup)


def account_unused(user):
    for path, text in systemd_definitions():
        if re.search(r'^\s*(User|Group)\s*=\s*' + re.escape(user) + r'\s*$', text, re.M):
            raise RuntimeError('account used by remaining systemd unit: ' + user + ': ' + path)


def clean_account(user, home, management=False):
    import pwd
    import grp
    try:
        account = pwd.getpwnam(user)
    except KeyError:
        account = None
    if account is not None:
        if account.pw_dir != home:
            raise RuntimeError('account has an unexpected home: ' + user)
        account_unused(user)
        # Force is restricted to the management login whose authenticated SSH
        # channel carries this result; never kill that channel with pkill.
        if management:
            processes = run('ps', '-u', str(account.pw_uid), '-o', 'comm=', allowed=(0, 1))
            if any(p.strip() not in ('sshd', 'sshd-session', 'sh', 'bash', 'sudo') for p in processes.splitlines()):
                raise RuntimeError('management account still runs another process: ' + user)
            run('userdel', '--force', user)
        else:
            run('userdel', user)
    remove(home)
    try:
        grp.getgrnam(user)
    except KeyError:
        return
    run('groupdel', user)


def protocol_resources(component):
    service, agent, config, binaries, data, user = PROFILES[component]
    errors = []
    # Stop first. On a stop failure, do not delete live service resources.
    stop(service + '.service')
    stop(agent + '.service')
    detach_local(component)
    actions = [lambda: clean_web(component), lambda: clean_certificate(component)]
    if component == 'masque':
        actions.append(clean_masque_network)
    if component == 'amnezia':
        interfaces = run('ip', '-j', 'link', 'show')
        if any(link['ifname'] == 'awg0' for link in json.loads(interfaces)):
            run('awg-quick', 'down', '/etc/amnezia/amneziawg/awg0.conf')
        actions.append(lambda: remove('/etc/sysctl.d/98-lazgate-awg-forwarding.conf'))
        actions.append(lambda: remove('/etc/sysctl.d/98-lazgate-awg-ipv6-ra.conf'))
    for action in actions:
        try:
            action()
        except Exception as error:
            errors.append(str(error))
    # Preserve configuration required to retry a failed dependent cleanup.
    if errors:
        raise RuntimeError('; '.join(errors))
    paths = [config, '/etc/' + agent, '/var/lib/' + agent, '/var/cache/' + agent,
             '/var/log/' + agent, '/usr/local/bin/' + agent,
             '/etc/systemd/system/' + agent + '.service'] + binaries + data
    if component == 'amnezia':
        # Snapshot installation owns this restore hook, not the whole drop-in directory.
        paths.append('/etc/systemd/system/awg-quick@awg0.service.d/lazgate.conf')
    else:
        paths.append('/etc/systemd/system/' + service + '.service')
    for path in paths:
        try:
            remove(path)
        except Exception as error:
            errors.append(str(error))
    run('systemctl', 'daemon-reload')
    if not errors and user and registry()['components'][component].get('accounts', {}).get(user) == 'lazgate':
        try:
            clean_account(user, '/var/lib/' + user)
        except Exception as error:
            errors.append(str(error))
    if errors:
        raise RuntimeError('; '.join(errors))


def invoke_saved(component, action):
    r = registry()
    item = r['components'].get(component)
    if not item or not item['versions']:
        raise RuntimeError('no saved procedure for ' + component)
    for version in sorted(item['versions'], key=version_key, reverse=True):
        path = procedure_path(component, version)
        safe(path, False)
        s = os.stat(path)
        if s.st_uid != 0 or stat.S_IMODE(s.st_mode) != 0o700:
            raise RuntimeError('unsafe saved procedure')
        if hashlib.sha256(pathlib.Path(path).read_bytes()).hexdigest() != item['versions'][version]:
            raise RuntimeError('saved procedure checksum mismatch')
        run('/bin/sh', path, action)


def installation_marker(component):
    marker = OWNERS + '/lazgate-' + component + '-agent'
    if component == 'amnezia' and not present(marker):
        marker = '/var/lib/lazgate-amnezia-agent/provision/owner'
    return marker


def ownership(component, installation):
    import uuid
    if str(uuid.UUID(installation)) != installation:
        raise RuntimeError('invalid installation identity')
    marker = installation_marker(component)
    safe(marker, False)
    s = os.stat(marker)
    if s.st_uid != 0 or s.st_mode & 0o022 or pathlib.Path(marker).read_text().strip() != installation:
        raise RuntimeError('installation ownership does not match')
    return marker


def bootstrap_owner(component, item, installation):
    marker = installation_marker(component)
    if present(marker):
        ownership(component, installation)
        return
    # The registry is root-owned provenance, not a claim inferred from a name.
    # Never overwrite a present marker or backfill legacy unbound intent.
    if item['origin'] != 'lazgate' or item['phase'] != 'installing' or item.get('installation_id') != installation:
        raise RuntimeError('missing owner marker without matching bootstrap intent')
    atomic(OWNERS + '/lazgate-' + component + '-agent', (installation + '\n').encode())


def cleanup(component, installation):
    if component not in PROFILES:
        raise RuntimeError('select a VPN installation for host cleanup')
    private_directory(ROOT)
    r = registry()
    item = r['components'].get(component)
    if item is None:
        import pwd
        try:
            pwd.getpwnam(PROFILES[component][1])
            account_present = True
        except KeyError:
            account_present = False
        if not exists_before(component) and not account_present:
            # A crash after registry commit can leave an owner and procedure.
            # Validate any surviving owner before doing further cleanup.
            marker = installation_marker(component)
            if present(marker):
                ownership(component, installation)
            print('Already absent: selected installation', flush=True)
            errors = []
            clean_shared(r, errors)
            if errors:
                raise RuntimeError('; '.join(errors))
            remove(marker)
            remove(ROOT + '/uninstallers/' + component)
            return r
        raise RuntimeError('installation has not been explicitly adopted')
    if item.get('installation_id', installation) != installation:
        raise RuntimeError('installation provenance does not match')
    bootstrap_owner(component, item, installation)
    marker = ownership(component, installation)
    canonical = OWNERS + '/lazgate-' + component + '-agent'
    if marker != canonical:
        atomic(canonical, (installation + '\n').encode())
        marker = canonical
    if item['origin'] != 'lazgate':
        raise RuntimeError('installation has not been explicitly adopted')
    item['phase'] = 'cleaning'
    save(r)
    invoke_saved(component, 'resources')
    errors = []
    if any(c != component and c in PROFILES and v['phase'] == 'installing' for c, v in r['components'].items()):
        print('Preserved shared dependencies: another installation is incomplete', flush=True)
    else:
        clean_shared(r, errors)
    if errors:
        raise RuntimeError('; '.join(errors))
    agent = PROFILES[component][1]
    # The current root process is independent of the stopped agent. SSH channel
    # remains authenticated, and its exit status is required by the caller.
    if item.get('accounts', {}).get(agent) != 'lazgate':
        raise RuntimeError('management account provenance is unknown; access retained')
    clean_account(agent, '/home/' + agent, management=True)
    remove('/etc/sudoers.d/' + agent)
    # Commit absence durably before discarding the proof needed by retries.
    del r['components'][component]
    save(r)
    remove(marker)
    remove(ROOT + '/uninstallers/' + component)
    return r


def final_cleanup(r):
    # External provenance alone does not retain LazGate's private catalogue.
    for item in r['components'].values():
        if item['origin'] != 'external':
            print('Preserved catalogue: remaining managed component', flush=True)
            return
    for component in PROFILES:
        if exists_before(component):
            print('Preserved catalogue: remaining installation', flush=True)
            return
    # With no remaining installation, stopped stage/certificate jobs are no
    # longer needed. Active jobs and unfinished OS upgrades remain consumers.
    active = run('systemctl', 'list-units', '--all', '--no-legend', '--plain', 'lazgate-stage-*', 'lazgate-certificate-*', 'lazgate-upgrade-*')
    if any(re.search(r'\b(activating|active|deactivating)\b', line) for line in active.splitlines()):
        print('Preserved catalogue: a provisioning operation is still active', flush=True)
        return
    host = '/var/lib/lazgate-host'
    if present(host):
        safe(host)
        if set(os.listdir(host)) - {'identity.lock', 'host-id'}:
            print('Preserved catalogue: unrecognized host metadata', flush=True)
            return
        remove(host)
    work = '/var/lib/lazgate-provisioning'
    units = []
    if present(work):
        safe(work)
        owners = work + '/owners'
        if present(owners) and set(os.listdir(owners)) - {'lock'}:
            raise RuntimeError('unclaimed installation owner remains; catalogue retained')
        known = {'owners', 'execution.lock', 'package-recovery', 'amnezia-install-active'}
        for name in os.listdir(work):
            if name in known:
                continue
            if not re.fullmatch('[a-f0-9-]{36}', name):
                raise RuntimeError('unrecognized provisioning state; catalogue retained')
            directory = work + '/' + name
            safe(directory)
            if not os.path.isdir(directory):
                raise RuntimeError('invalid operation directory')
            if present(directory + '/done') or present(directory + '/cancelled'):
                units.append('lazgate-upgrade-' + name + '.service')
                continue
            for child in os.listdir(directory):
                if child in ('stages', 'work', 'cancel-request'):
                    continue
                if re.fullmatch('certificate-[a-f0-9]{64}', child):
                    units.append('lazgate-' + child.split('-')[0] + '-' + name + '-' + child.split('-')[1] + '.service')
                    continue
                raise RuntimeError('unfinished or unrecognized legacy operation; catalogue retained')
        for path in glob.glob(work + '/*/stages/*'):
            if not os.path.isdir(path):
                continue
            operation, stage = path.split('/')[-3], os.path.basename(path)
            if stage.endswith('.next'):
                stage = stage[:-5]
            if not re.fullmatch('[a-z][a-z0-9_-]{0,47}', stage):
                raise RuntimeError('invalid stage identity')
            units.append('lazgate-stage-' + operation + '-' + stage + '.service')
        for unit in units:
            stop(unit)
            remove('/etc/systemd/system/' + unit)
        remove(work)
        run('systemctl', 'daemon-reload')
    remove(ROOT)

def adopt(component, installation):
    r = registry()
    if component == 'caddy':
        marker = '/opt/lazgate/.lazgate-installation'
        unit = '/etc/systemd/system/lazgate-caddy.service'
        for path in (marker, unit, '/opt/lazgate/bin/caddy'):
            safe(path, False)
            if os.stat(path).st_uid != 0 or os.stat(path).st_mode & 0o022:
                raise RuntimeError('untrusted legacy Caddy resource')
        if pathlib.Path(marker).read_text().strip() != 'native-v1':
            raise RuntimeError('unknown legacy installer marker')
        text = pathlib.Path(unit).read_text().splitlines()
        for expected in ('User=lazgate-caddy',
                'ExecStart=/opt/lazgate/bin/caddy run --config /opt/lazgate/Caddyfile --adapter caddyfile',
                'ExecReload=/opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile'):
            if expected not in text:
                raise RuntimeError('legacy Caddy unit is not recognized')
    elif component in PROFILES:
        ownership(component, installation)
        agent = PROFILES[component][1]
        config = '/etc/' + agent + '/config.yaml'
        safe(config, False)
        if os.stat(config).st_mode & 0o077:
            raise RuntimeError('untrusted legacy agent configuration')
        text = pathlib.Path(config).read_text()
        if not re.search(r'^installation_id: ["\']?' + re.escape(installation) + r'["\']?\s*$', text, re.M):
            raise RuntimeError('legacy agent identity does not match installation')
        unit = '/etc/systemd/system/' + agent + '.service'
        safe(unit, False)
        if 'ExecStart=/usr/local/bin/' + agent + ' --config /etc/' + agent + '/config.yaml' not in pathlib.Path(unit).read_text().splitlines():
            raise RuntimeError('legacy agent unit is not recognized')
        r['components'][component]['accounts'][agent] = 'lazgate'
    else:
        raise RuntimeError('no sufficient legacy ownership evidence for shared component')
    r['components'][component]['origin'] = 'lazgate'
    r['components'][component]['phase'] = 'installed'
    save(r)
    print('Explicitly adopted: ' + component, flush=True)


def main():
    if os.geteuid() != 0:
        raise RuntimeError('root privileges are required')
    component, action = sys.argv[1:3]
    if component not in COMPONENTS:
        raise RuntimeError('unknown component')
    if action == 'finish-install':
        with locked():
            r = registry()
            r['components'][component]['phase'] = 'installed'
            save(r)
    elif action == 'prepare':
        path = sys.argv[3]
        safe(path, False)
        with locked():
            prepare(component, pathlib.Path(path).read_bytes(), sys.argv[4] if len(sys.argv) > 4 else None)
    elif action == 'adopt':
        with locked():
            adopt(component, sys.argv[3])
    elif action == 'detach':
        if component != 'cascade' or sys.argv[3] not in ('amnezia', 'masque'):
            raise RuntimeError('invalid cascade participant')
        with locked():
            detach_local(sys.argv[3])
    elif action == 'collect-shared':
        with locked():
            r = registry()
            errors = []
            clean_shared(r, errors)
            if errors:
                raise RuntimeError('; '.join(errors))
            final_cleanup(r)
    elif action == 'resources':
        with locked():
            protocol_resources(component)
    elif action == 'shared-resources':
        with locked():
            cleanup_shared(component)
    elif action == 'cleanup':
        import select
        import uuid
        identity = str(uuid.UUID(sys.argv[3]))
        receipt_root = '/var/lib/lazgate-cleanup'
        receipt = receipt_root + '/' + identity
        with locked():
            private_directory(receipt_root)
            private_directory(receipt)
            source = os.environ.get('LAZGATE_PROCEDURE_PATH', '')
            safe(source, False)
            body = pathlib.Path(source).read_bytes()
            digest = hashlib.sha256(body).hexdigest()
            atomic(receipt + '/procedure.sh', body, 0o700)
            atomic(receipt + '/result.json', json.dumps({'state': 'running', 'component': component, 'sha256': digest}).encode())
            try:
                result = cleanup(component, identity)
                final_cleanup(result)
            except Exception as error:
                atomic(receipt + '/result.json', json.dumps({'state': 'failed', 'component': component, 'reason': str(error), 'sha256': digest}).encode())
                raise
            atomic(receipt + '/result.json', json.dumps({'state': 'success', 'component': component, 'sha256': digest}).encode())
            print('LAZGATE_CLEANUP_RESULT_V1 success', flush=True)
            if not select.select([3], [], [], 60)[0] or os.read(3, 4) != b'ACK\n':
                raise RuntimeError('control-plane acknowledgement missing; root receipt retained')
            remove(receipt)
            if not os.listdir(receipt_root):
                os.rmdir(receipt_root)
    else:
        raise RuntimeError('unsupported lifecycle action')


if __name__ == '__main__':
    try:
        main()
    except Exception as error:
        print('Incomplete: ' + str(error), file=sys.stderr, flush=True)
        sys.exit(1)

LAZGATE_UNINSTALL_PYTHON
