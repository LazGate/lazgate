"""One-shot host release executor. Launch and observe are separate commands.

The lifecycle module is the existing uninstaller source, bundled unchanged by Go.
No automatic restart, recovery, rollback or consumer registry is implemented here.
"""
import contextlib
import hashlib
import json
import os
import pathlib
import platform
import re
import signal
import stat
import tempfile
import shlex
import subprocess
import sys
import time
import uuid
import lifecycle as life

PANEL_VERSION = '/opt/lazgate/version'
UPDATER_BINARY = '/opt/lazgate/bin/lazgate-updater'
ROOT = '/var/lib/lazgate'
WORK = ROOT + '/updates'
LAYOUT = {
    'lazgate': ('/opt/lazgate/bin/laz', 'lazgate.service', None),
    'hysteria-agent': ('/usr/local/bin/lazgate-hysteria-agent', 'lazgate-hysteria-agent.service', 'hysteria'),
    'amnezia-agent': ('/usr/local/bin/lazgate-amnezia-agent', 'lazgate-amnezia-agent.service', 'amnezia'),
    'shoes-agent': ('/usr/local/bin/lazgate-shoes-agent','lazgate-shoes-agent.service','shoes'),
    'masque-agent': ('/usr/local/bin/lazgate-masque-agent', 'lazgate-masque-agent.service', 'masque'),
    'hysteria-cascade': ('/usr/local/bin/lazgate-hysteria-agent', 'hysteria-server.service', 'hysteria'),
    'cascade': ('/usr/local/bin/lazgate-cascade-utils', 'lazgate-cascade-routing.service', 'cascade'),
}
HYSTERIA_CONFIG = '/etc/hysteria/config.yaml'
HYSTERIA_CLIENT = '/etc/hysteria/lazgate-cascade-client.yaml'
HYSTERIA_DROPIN = '/etc/systemd/system/hysteria-server.service.d/60-lazgate-cascade.conf'
HYSTERIA_EXEC = 'ExecStart=/usr/local/bin/hysteria server -c /etc/hysteria/config.yaml --client-config /etc/hysteria/lazgate-cascade-client.yaml'


def release_version(value):
    return value[1:] if value.startswith('v') else value


def hysteria_cascade_present():
    present = [os.path.exists(path) for path in (HYSTERIA_CLIENT,HYSTERIA_DROPIN)]
    if any(present) and not all(present):
        raise RuntimeError('incomplete Hysteria cascade configuration')
    return all(present)


def check_hysteria_dropin():
    life.safe(HYSTERIA_DROPIN,False)
    info=os.stat(HYSTERIA_DROPIN)
    if info.st_uid != 0 or info.st_mode & 0o022:
        raise RuntimeError('untrusted Hysteria cascade drop-in')
    if pathlib.Path(HYSTERIA_DROPIN).read_text().strip() != '[Service]\nExecStart=\n' + HYSTERIA_EXEC:
        raise RuntimeError('unrecognized Hysteria cascade drop-in')
    overrides=probe(['systemctl','show','-p','DropInPaths','--value','hysteria-server.service']).split()
    if overrides != [HYSTERIA_DROPIN]:
        raise RuntimeError('unrecognized Hysteria cascade overrides')
    life.safe(HYSTERIA_CONFIG,False)
    life.safe(HYSTERIA_CLIENT,False)


def check_restart_dropin(unit, paths):
    directory = '/etc/systemd/system/' + unit + '.d/'
    expected = {}
    if unit == life.ROUTING_UNIT:
        expected[life.CASCADE_RESTART_DROPIN_NAME] = life.CASCADE_ROUTING_RESTART
    elif unit in ('awg-quick@awg0.service', life.MASQUE_UNIT):
        expected[life.CASCADE_RESTART_DROPIN_NAME] = life.CASCADE_SOURCE_RESTART
        expected['60-lazgate-cascade.conf'] = life.MASQUE_TRANSPORT_UNIT if unit == life.MASQUE_UNIT else life.CASCADE_SOURCE_DEPENDENCY
    for path in paths.split():
        name = os.path.basename(path)
        if path != directory + name or name not in expected:
            raise RuntimeError('unrecognized systemd overrides: ' + unit)
        life.safe(path, False)
        info = os.stat(path)
        if (not os.path.isfile(path) or info.st_uid != 0 or info.st_mode & 0o022
                or pathlib.Path(path).read_bytes() != expected[name].encode()):
            raise RuntimeError('untrusted cascade restart dependency: ' + path)



def verify_hysteria_cascade(directory):
    check_hysteria_dropin()
    effective=probe(['systemctl','show','-p','ExecStart','--value','hysteria-server.service'])
    if '--client-config ' + HYSTERIA_CLIENT not in effective or '-c ' + HYSTERIA_CONFIG not in effective:
        raise RuntimeError('Hysteria cascade configuration is not loaded by systemd')
    run(directory,['systemctl','is-active','--quiet','hysteria-server.service'],'Hysteria cascade readiness')

ROUTING_CHECK = """set -euo pipefail
for family in 4 6; do
 ip -"$family" rule show | grep -E '^10123:[[:space:]]+from all fwmark 0x20000000/0x20000000 lookup 51823$' >/dev/null
done
for family in 4 "$@"; do
 ip -"$family" route show table 51823 default | awk '
   $1 == "default" && $2 == "dev" && $3 == "lz-awg-out" && !/(^|[[:space:]])(linkdown|dead)([[:space:]]|$)/ { found = 1 }
   END { exit !found }' || { echo "Missing active IPv$family default route via lz-awg-out in table 51823" >&2; exit 1; }
done
for bin in iptables ip6tables; do
 "$bin" -w 10 -t mangle -C PREROUTING -j LZC_IN
 "$bin" -w 10 -t mangle -C OUTPUT -j LZC_OUT
done"""
# Covers the credential labels/arguments/path forms recognized by Go diagnostics.
# Full streams additionally suppress from a label onward (including split reads).
def sensitive_markers():
    import itertools
    labels = {'password', 'passwd', 'secret', 'token', 'authorization', 'cookie', 'psk', 'pre-shared key', 'bearer '}
    for words in (('pass','hash'),('password','hash'),('private','key'),('preshared','key'),('header','protection','key'),('secret','key'),('encryption','key'),('ssh','key'),('api','key'),('invite','code')):
        for separators in itertools.product(('', '_', '-', ' '), repeat=len(words)-1):
            labels.add(''.join(word + (separators[i] if i < len(separators) else '') for i,word in enumerate(words)))
    labels.update('/' + prefix + '/' for prefix in ('client','sub','c','hp','s','export','export-group'))
    return tuple(sorted(labels, key=len, reverse=True))

SENSITIVE_MARKERS = sensitive_markers()
EXECUTION_SECRETS = []
LABEL = re.compile(r'[0-9]{8}T[0-9]{6}Z-(pre|post)-[a-z][a-z0-9]*(?:-[a-z0-9]+)*\.sh')


def encoded(value):
    return (json.dumps(value, sort_keys=True, separators=(',', ':')) + '\n').encode()


def read(path):
    life.safe(path, False)
    return json.loads(pathlib.Path(path).read_text())


def save(path, value):
    life.atomic(path, encoded(value))


def hash_file(path):
    life.safe(path, False)
    h = hashlib.sha256()
    with open(path, 'rb') as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b''):
            h.update(chunk)
    return h.hexdigest()


def mark_path(label):
    component, name = label.split('/')
    if component not in LAYOUT or not LABEL.fullmatch(name):
        raise RuntimeError('invalid migration label')
    return ROOT + '/migrations/' + component + '/' + name + '.json'


def marks(component):
    directory = ROOT + '/migrations/' + component
    life.safe(directory)
    if not os.path.exists(directory):
        return None
    life.private_directory(directory)
    result = {}
    for name in sorted(os.listdir(directory)):
        if name.startswith('.pending-'):
            life.safe(directory + '/' + name, False)
            continue
        if not name.endswith('.sh.json'):
            raise RuntimeError('unrecognized migration mark')
        label = component + '/' + name[:-5]
        path = mark_path(label)
        life.safe(path, False)
        info = os.lstat(path)
        if info.st_uid != 0 or info.st_gid != 0 or stat.S_IMODE(info.st_mode) != 0o600 or not stat.S_ISREG(info.st_mode):
            raise RuntimeError('unsafe migration mark permissions')
        mark = read(path)
        if mark['label'] != label or not re.fullmatch('[a-f0-9]{64}', mark['sha256']):
            raise RuntimeError('invalid migration mark')
        result[label] = mark['sha256']
    return result


def mark(step, source):
    path = mark_path(step['label'])
    if os.path.exists(path):
        if read(path)['sha256'] != step['sha256']:
            raise RuntimeError('migration checksum changed: ' + step['label'])
        return
    # Persist migration side effects before publishing their completion evidence.
    os.sync()
    life.private_directory(ROOT + '/migrations')
    life.private_directory(os.path.dirname(path))
    save(path, dict(label=step['label'], sha256=step['sha256'], source=source))


PROBE_DIRECTORY = None


def probe(args, label=None):
    if PROBE_DIRECTORY is not None:
        return run(PROBE_DIRECTORY, args, label or 'Check ' + args[0], capture=True, timeout=30).strip()
    try:
        return subprocess.check_output(args, text=True, stderr=subprocess.PIPE, timeout=30).strip()
    except (subprocess.CalledProcessError, subprocess.TimeoutExpired) as error:
        output = str(error) + '\n' + str(error.stdout or '') + '\n' + str(error.stderr or '')
        raise RuntimeError(redact(output)) from error


def active_block(ignore=None):
    # The installer releases the shared host lock while the external SSH
    # client tests the new firewall. Its recovery timer still owns that change.
    if ufw_txn.pending_installation(life):
        return 'VPN installation UFW verification or recovery in progress'
    receipt = '/var/lib/lazgate-installer/ufw.json'
    if os.path.lexists(receipt):
        phase = read(receipt)['phase']
        if phase not in ('confirmed', 'rolled_back', 'already_active', 'failed'):
            return 'Installer UFW verification or recovery in progress'
    life.recover_update_preparations()
    life.safe(WORK)
    if not os.path.isdir(WORK):
        return ''
    for name in os.listdir(WORK):
        if name == ignore:
            continue
        if str(uuid.UUID(name)) != name:
            raise RuntimeError('unrecognized update directory')
        state = read(WORK + '/' + name + '/state.json')
        if state['state'] != 'success' or not state.get('acknowledged'):
            return 'Unfinished or unacknowledged update ' + name + '; automatic continuation is disabled'
    return ''


def fresh_release(component, evidence, architecture):
    name = component['component']
    binary_owner = 'hysteria-agent' if name == 'hysteria-cascade' else name
    manifest = ROOT + '/release-baselines/' + binary_owner + '.json'
    life.safe(manifest)
    if not os.path.exists(manifest):
        return None
    info = os.stat(manifest)
    if info.st_uid != 0 or info.st_mode & 0o022:
        raise RuntimeError('untrusted installation manifest: ' + name)
    release = read(manifest)
    targets = release['components']
    binary = targets[binary_owner]['binaries'][architecture]
    if (binary['sha256'] != evidence[name]['binary'] or
            (name == 'lazgate' and targets[name]['updater_binaries'][architecture]['sha256'] != evidence[name]['updater']) or
            release_version(targets.get(name, targets[binary_owner])['version']) != release_version(component['version'])):
        raise RuntimeError('installed component differs from its installation manifest: ' + name)
    return release['version']


def successful_updates(ignore=None):
    if not os.path.isdir(WORK):
        return
    for name in os.listdir(WORK):
        if name == ignore:
            continue
        directory = WORK + '/' + name
        state = read(directory + '/state.json')
        if state['state'] == 'success':
            yield directory, state


def confirmed_release(components, evidence, architecture, self_update, ignore):
    """Check only the last successful plan for this target against its installation."""
    actual = {c['component']: c for c in components if (c['component'] == 'lazgate') == self_update}
    if not actual:
        return None
    latest = None
    latest_order = None
    tied = False
    for directory, state in successful_updates(ignore):
        path = directory + '/plan.json'
        plan = read(path)
        reviewed = {c['installed']['component']: c for c in plan['components']}
        if ('lazgate' in reviewed) != self_update:
            continue
        # The launch plan is immutable, unlike state.json which acknowledgements rewrite.
        # Its creation order is used only for receipts predating release_generation.
        generation = state.get('release_generation', 0)
        order = (generation, 0 if generation else os.stat(path).st_mtime_ns)
        if latest_order is None or order > latest_order:
            latest_order, latest, tied = order, plan, False
        elif order == latest_order:
            tied = True
    if tied:
        raise RuntimeError('cannot establish the order of successful release records')
    reviewed = {c['installed']['component']: c for c in latest['components']} if latest else {}
    releases = set()
    for name, observed in actual.items():
        saved = reviewed.get(name)
        if saved is None and name == 'hysteria-cascade':
            # A newly configured cascade shares its agent's installation and executable.
            owner = actual.get('hysteria-agent')
            if owner and observed['installation_id'] and owner['installation_id'] == observed['installation_id']:
                saved = reviewed.get('hysteria-agent')
        release = None
        if saved and saved['installed']['installation_id'] == observed['installation_id']:
            target = saved['target']
            if (release_version(target['version']) == release_version(observed['version'])
                    and (target.get('configuration_only') or target['binaries'].get(architecture, {}).get('sha256') == evidence[name]['binary'])
                    and (name != 'lazgate' or target['updater_binaries'][architecture]['sha256'] == evidence[name]['updater'])):
                release = latest['release']['version']
            else:
                release = fresh_release(observed, evidence, architecture) if self_update else None
                if not release:
                    raise RuntimeError('installed artifacts differ from the last successful release: ' + name)
        else:
            release = fresh_release(observed, evidence, architecture)
        if release:
            observed['release'] = release
        releases.add(release)
    return next(iter(releases)) if len(releases) == 1 else None


def inventory(ignore=None, previous_ufw=None, activation_id=None):
    machine = pathlib.Path('/etc/machine-id').read_text().strip()
    host_file = '/var/lib/lazgate-host/host-id'
    life.safe(host_file)
    host = pathlib.Path(host_file).read_text().strip() if os.path.exists(host_file) else str(uuid.UUID(machine))
    host = str(uuid.UUID(host))
    architecture = {'x86_64': 'amd64', 'aarch64': 'arm64'}.get(platform.machine(), '')
    if not architecture:
        raise RuntimeError('unsupported host architecture')
    registry = life.registry()
    components, evidence = [], {'machine': machine, 'registry': registry}
    blocked = active_block(ignore)
    if any(v['phase'] == 'cleaning' for v in registry['components'].values()):
        blocked = 'Unfinished component cleanup'
    for component, (binary, unit, provenance) in LAYOUT.items():
        if component == 'hysteria-cascade' and not hysteria_cascade_present():
            continue
        life.safe(binary)
        unit_path = '/etc/systemd/system/' + unit
        exists = os.path.exists(binary)
        config_path = {'lazgate':'/opt/lazgate/.env','cascade':'/etc/lazgate-cascade/conf.json','hysteria-cascade':HYSTERIA_CLIENT}.get(component, '/etc/lazgate-' + component + '/config.yaml')
        life.safe(config_path)
        if not exists:
            if os.path.exists(unit_path) or os.path.exists(config_path) or provenance in registry['components']:
                raise RuntimeError('incomplete installed component: ' + component)
            continue
        life.safe(unit_path, False)
        for path in (binary, unit_path):
            info = os.stat(path)
            if info.st_uid != 0 or info.st_mode & 0o022:
                raise RuntimeError('untrusted installed resource: ' + path)
        contents = pathlib.Path(unit_path).read_text()
        if not any(line == 'ExecStart=' + binary or line.startswith('ExecStart=' + binary + ' ') for line in contents.splitlines()) and component not in ('cascade','hysteria-cascade'):
            raise RuntimeError('unrecognized systemd executable: ' + component)
        # Foreign drop-ins can change effective executable/identity. Never infer ownership.
        overrides = probe(['systemctl', 'show', '-p', 'DropInPaths', '--value', unit])
        if component == 'hysteria-cascade':
            check_hysteria_dropin()
        elif overrides:
            check_restart_dropin(unit, overrides)
        record = registry['components'].get(provenance, {})
        if provenance and (record.get('origin') != 'lazgate' or record.get('phase') != 'installed'):
            raise RuntimeError('component provenance is unknown or installation/cleanup incomplete: ' + component)
        if component == 'lazgate':
            life.safe('/opt/lazgate/.lazgate-installation', False)
            if pathlib.Path('/opt/lazgate/.lazgate-installation').read_text().strip() != 'native-v1':
                raise RuntimeError('unrecognized panel installation')
        version = probe([binary, '--version'])
        if not re.fullmatch(r'v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?', version):
            raise RuntimeError('unknown binary version: ' + component)
        owner = record.get('installation_id')
        if provenance in life.PROFILES:
            if not owner:
                raise RuntimeError('installation identity is unknown: ' + component)
            life.ownership(provenance, owner)
        components.append(dict(component=component, version=version, installation_id=owner, marks=marks(component)))
        evidence[component] = dict(binary=hash_file(binary), unit=hash_file(unit_path))
        config = {'lazgate':'/opt/lazgate/.env','cascade':'/etc/lazgate-cascade/conf.json','hysteria-cascade':HYSTERIA_CLIENT}.get(component, '/etc/lazgate-' + component + '/config.yaml')
        life.safe(config, False)
        if component == 'lazgate':
            evidence[component]['updater'] = hash_file(UPDATER_BINARY)
            evidence[component]['updater_unit'] = hash_file('/etc/systemd/system/lazgate-updater.service')
        evidence[component]['configuration'] = hash_file(config)
        extra_paths = {
            'hysteria-agent': [HYSTERIA_CONFIG,HYSTERIA_CLIENT,HYSTERIA_DROPIN],
            'hysteria-cascade': [HYSTERIA_CONFIG,HYSTERIA_CLIENT,HYSTERIA_DROPIN],
            'amnezia-agent': ['/etc/amnezia/amneziawg/awg0.conf','/etc/lazgate-amnezia-agent/cascade-routing.json'],
            'shoes-agent': ['/etc/shoes/config.yaml'],
            'masque-agent': ['/etc/masque/masque.toml','/etc/lazgate-masque-agent/cascade-routing.json'],
        }.get(component,[])
        evidence[component]['vpn_configuration'] = {}
        for path in extra_paths:
            life.safe(path)
            evidence[component]['vpn_configuration'][path] = hash_file(path) if os.path.exists(path) else None
    if os.path.isdir('/var/lib/lazgate-cleanup') and os.listdir('/var/lib/lazgate-cleanup'):
        blocked = 'Unacknowledged or unfinished VPS cleanup'
    ufw_report = probe(['/bin/sh', '-c', INSPECT_UFW], 'Inspect UFW status')
    if ufw_report not in ('UFW: absent', 'UFW: inactive', 'UFW: active'):
        raise RuntimeError('Invalid UFW status report')
    result = dict(host_id=host, architecture=architecture, components=components, blocked=blocked,
                  ufw_mode=ufw_report.split()[1], service_impacts=inspect_service_impacts(components))
    for key, self_update in [('panel_release', True), ('host_release', False)]:
        release = confirmed_release(components, evidence, architecture, self_update, ignore)
        if release:
            result[key] = release
    def fingerprint(result):
        if 'lazgate' in evidence and len(components) > 1:
            agents = [c for c in components if c['component'] != 'lazgate']
            resources = {name: data for name, data in evidence.items() if name != 'lazgate'}
            impacts = {unit: states for unit, states in result['service_impacts'].items()
                       if unit not in ('lazgate.service', 'lazgate-updater.service')}
            result['vps_fingerprint'] = hashlib.sha256(encoded([host, architecture, agents, resources, impacts, result['ufw_mode'], result.get('host_release')])).hexdigest()
        result['fingerprint'] = hashlib.sha256(encoded([result, evidence])).hexdigest()
        return result
    actual = fingerprint(dict(result))
    if previous_ufw is not None:
        # Only the boot-hook migration from this confirmed operation can
        # account for an AWG configuration change. Keep the actual fingerprint.
        receipt_path = '/var/lib/lazgate-provisioning/'+str(uuid.UUID(activation_id))+'/firewall/ufw.json'
        if os.path.exists(receipt_path):
            receipt = read(receipt_path)
            if receipt.get('operation') == activation_id and receipt.get('phase') == 'confirmed':
                path = '/etc/amnezia/amneziawg/awg0.conf'
                files = evidence.get('amnezia-agent', {}).get('vpn_configuration', {})
                for item in receipt.get('vpn_boot', []):
                    if item.get('marker') == '/etc/lazgate-amnezia-ufw' and item.get('edits') and files.get(path) == item['after_sha256']:
                        files[path] = item['before_sha256']
        return dict(actual=actual, reviewed=fingerprint(dict(result, ufw_mode=previous_ufw)))
    return actual


def same_inventory(actual, expected):
    actual, expected = dict(actual), dict(expected)
    actual.setdefault('blocked', '')
    expected.setdefault('blocked', '')
    return actual == expected


def checked_artifact(directory, artifact):
    name = artifact['name']
    if not re.fullmatch('[A-Za-z0-9][A-Za-z0-9._-]*', name):
        raise RuntimeError('unsafe artifact name')
    path = directory + '/assets/' + name
    if hash_file(path) != artifact['sha256']:
        raise RuntimeError('artifact checksum mismatch: ' + name)
    return path


MASQUE_TRANSPORT_STEP = 'masque-agent/20261206T231052Z-post-upgrade-transport-server.sh'


def prepare_masque_transport(directory):
    cache = directory + '/assets/masque-release'
    life.private_directory(cache)
    standalone = not life.present(life.MASQUE_LINK) and not life.present(life.MASQUE_TARGET) and life.present(life.MASQUE_CONF)
    paths = {}
    if standalone and life.transport_stage_masque(cache):
        # Released procedures fetch this pinned pair. Replay the verified inputs
        # through their original checksum and extraction path after services stop.
        staged = pathlib.Path(cache, 'download')
        name = (staged / 'archive-name').read_text().strip()
        base = 'https://github.com/ro-gri/laz-masque-server/releases/download/' + life.MASQUE_RELEASE + '/' + name + '.tar.gz'
        paths = {base: str(staged / (name + '.tar.gz')), base + '.sha256': str(staged / 'checksum')}
        for path in paths.values():
            with open(path, 'rb') as source:
                os.fsync(source.fileno())
    helper = """#!/usr/bin/python3
import os, shutil, sys
files = %r
args = sys.argv[1:]
if len(args) >= 3 and args[-3] in files and args[-2] == '-o':
    shutil.copyfile(files[args[-3]], args[-1])
elif args and args[-1] == 'http://127.0.0.1:9090/readyz':
    os.execv('/usr/bin/curl', ['curl', *args])
else:
    sys.exit('unexpected MASQUE migration download')
""" % paths
    life.atomic(cache + '/curl', helper.encode(), 0o700)


def migrate(directory, component, step):
    path = mark_path(step['label'])
    if os.path.exists(path):
        if read(path)['sha256'] != step['sha256']:
            raise RuntimeError('migration checksum changed')
        return
    script = checked_artifact(directory, component['target']['migrations'])
    function = step['function']
    if not re.fullmatch('lazgate_migration_[0-9]+', function):
        raise RuntimeError('invalid migration function')
    env = ['env']
    if step['label'] == MASQUE_TRANSPORT_STEP:
        life.safe(directory + '/assets/masque-release/curl', False)
        env.append('PATH=' + directory + '/assets/masque-release:' + os.environ['PATH'])
    run(directory, [*env, 'LAZGATE_UPDATE_ASSETS=' + directory + '/assets', 'bash', '-c', 'source "$1"; ' + function, 'lazgate-migration', script], step['label'])
    mark(step, 'executed')


def redact(text):
    for value in EXECUTION_SECRETS:
        text = text.replace(value, '<redacted>')
    if any(marker in text.lower() for marker in SENSITIVE_MARKERS) or re.search(r'://[^\s/]+@', text):
        return '[sensitive command output omitted]'
    return text


OUTPUT_LIMIT = 6000
OUTPUT_OMITTED = "\n...<middle omitted>...\n"


def redact_partial(text):
    text = redact(text)
    # A read (or the retention limit) can split a known secret. Never publish
    # its unfinished prefix while waiting for the rest of the pipe data.
    for value in EXECUTION_SECRETS:
        for size in range(min(len(value) - 1, len(text)), 0, -1):
            if text.endswith(value[:size]):
                text = text[:-size] + '<redacted>'
                break
    # Credentials may precede an @ that has not arrived yet. Mask URL tokens
    # while streaming, rather than persisting the potential username/password.
    return re.sub(r'[a-zA-Z][a-zA-Z0-9+.-]*://[^\s]*', '<redacted-url>', text)


class OutputCapture:
    def __init__(self):
        self.head = bytearray()
        self.tail = bytearray()
        self.total = 0
        self.suppressed = False
        self.context = max([256] + [len(value.encode()) for value in EXECUTION_SECRETS])

    def append(self, data):
        window = bytes(self.tail) + data
        # Remember sensitive context even when its label leaves the tail. A URL
        # can contain arbitrarily long credentials, so suppress it conservatively.
        text = window.decode(errors='ignore')
        self.suppressed |= redact(text) == '[sensitive command output omitted]' or '://' in text
        self.head.extend(data[:max(0, OUTPUT_LIMIT - len(self.head))])
        self.tail = bytearray(window[-(OUTPUT_LIMIT + self.context):])
        self.total += len(data)

    def snapshot(self):
        truncated = self.total > 2 * OUTPUT_LIMIT
        if self.suppressed:
            return dict(output='[sensitive command output omitted]', truncated=truncated)
        if not truncated:
            rest = max(0, self.total - len(self.head))
            raw = bytes(self.head) + (bytes(self.tail[-rest:]) if rest else b'')
            output = redact_partial(raw.decode(errors='ignore')).encode()
            if len(output) <= 2 * OUTPUT_LIMIT:
                return dict(output=output.decode(), truncated=False)
            head, tail = output, output
        else:
            head = redact_partial(self.head.decode(errors='ignore')).encode()
            tail_text = redact_partial(self.tail.decode(errors='ignore'))
            # The rolling window may begin inside a known secret.
            for value in EXECUTION_SECRETS:
                for offset in range(1, len(value)):
                    if tail_text.startswith(value[offset:]):
                        tail_text = '<redacted>' + tail_text[len(value)-offset:]
                        break
            tail = tail_text.encode()
        output = head[:OUTPUT_LIMIT].decode(errors='ignore') + OUTPUT_OMITTED + tail[-OUTPUT_LIMIT:].decode(errors='ignore')
        return dict(output=output, truncated=True)


# The spool is execution evidence for the existing operation journal. Each event
# is immutable until the controller acknowledges its committed sequence number.
JOURNAL_PAGE_BYTES = 512 * 1024


@contextlib.contextmanager
def journal_db(directory):
    import sqlite3
    path = directory + '/journal.sqlite'
    life.safe(path)
    life.private_directory(directory)
    try:
        fd = os.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        os.close(fd)
    except FileExistsError:
        pass
    db = sqlite3.connect(path, timeout=30)
    try:
        db.execute('PRAGMA synchronous=FULL')
        db.execute('PRAGMA auto_vacuum=FULL')
        db.execute('CREATE TABLE IF NOT EXISTS events(seq INTEGER PRIMARY KEY AUTOINCREMENT, action_id TEXT NOT NULL, payload TEXT NOT NULL)')
        db.execute('CREATE INDEX IF NOT EXISTS events_action ON events(action_id)')
        db.execute('CREATE TABLE IF NOT EXISTS actions(id TEXT PRIMARY KEY, payload TEXT NOT NULL)')
        db.execute('CREATE TABLE IF NOT EXISTS legacy(id TEXT PRIMARY KEY, digest TEXT NOT NULL)')
        db.execute('CREATE TABLE IF NOT EXISTS cursor(id INTEGER PRIMARY KEY, ack INTEGER NOT NULL, delivered INTEGER NOT NULL)')
        db.execute('INSERT OR IGNORE INTO cursor VALUES(1,0,0)')
        db.commit()
        with db:
            yield db
    finally:
        db.close()


def journal_emit(directory, action, output=''):
    action.setdefault('full_output', True)
    # Chunk limits bound individual transfers, never the total output or count.
    pieces = [output[i:i+8192] for i in range(0, len(output), 8192)] or ['']
    with journal_db(directory) as db:
        for piece in pieces:
            payload = json.dumps(dict(action=action, output=piece), ensure_ascii=False)
            if len(payload.encode()) > JOURNAL_PAGE_BYTES // 2:
                raise RuntimeError('journal event metadata exceeds transfer limit')
            db.execute('INSERT INTO events(action_id,payload) VALUES(?,?)', (action['id'], payload))
        db.execute('INSERT OR REPLACE INTO actions VALUES(?,?)', (action['id'], json.dumps(action)))


def journal_import_legacy(directory, state):
    # Older executors kept previews in state.json. Preserve those snapshots in
    # pages too, without claiming their already-truncated output is a full log.
    if not state.get('actions'):
        return
    with journal_db(directory) as db:
        for original in state['actions']:
            action = dict(original, full_output=False)
            payload = json.dumps(action, sort_keys=True)
            digest = hashlib.sha256(payload.encode()).hexdigest()
            previous = db.execute('SELECT digest FROM legacy WHERE id=?', (action['id'],)).fetchone()
            if previous and previous[0] == digest:
                continue
            db.execute('INSERT INTO events(action_id,payload) VALUES(?,?)', (action['id'], json.dumps(dict(action=action, output=''))))
            db.execute('INSERT OR REPLACE INTO actions VALUES(?,?)', (action['id'], payload))
            db.execute('INSERT OR REPLACE INTO legacy VALUES(?,?)', (action['id'], digest))


def journal_page(directory):
    with journal_db(directory) as db:
        ack, delivered = db.execute('SELECT ack,delivered FROM cursor WHERE id=1').fetchone()
        events, size, through = [], 0, ack
        for seq, payload in db.execute('SELECT seq,payload FROM events WHERE seq>? ORDER BY seq LIMIT 8', (ack,)):
            event = dict(sequence=seq, **json.loads(payload))
            length = len(json.dumps(event).encode())
            if events and size + length > JOURNAL_PAGE_BYTES:
                break
            events.append(event)
            size += length
            through = seq
        more = db.execute('SELECT 1 FROM events WHERE seq>? LIMIT 1', (through,)).fetchone() is not None
        db.execute('UPDATE cursor SET delivered=max(delivered,?) WHERE id=1', (through,))
        return dict(through=through, events=events, more=more)


def journal_ack(directory, through):
    with journal_db(directory) as db:
        ack, delivered = db.execute('SELECT ack,delivered FROM cursor WHERE id=1').fetchone()
        if through < 0 or through > delivered:
            raise RuntimeError('journal acknowledgement exceeds delivered sequence')
        if through <= ack:
            return
        db.execute('UPDATE cursor SET ack=max(ack,?) WHERE id=1', (through,))
        db.execute('DELETE FROM events WHERE seq<=?', (through,))
        # Active metadata remains available to record interruption even if every
        # preceding output chunk has already been safely imported.
        for identity, payload in db.execute('SELECT id,payload FROM actions WHERE NOT EXISTS (SELECT 1 FROM events WHERE action_id=actions.id)').fetchall():
            if json.loads(payload)['state'] != 'running':
                db.execute('DELETE FROM actions WHERE id=?', (identity,))


def journal_interrupted(directory):
    with journal_db(directory) as db:
        for identity, payload in db.execute('SELECT id,payload FROM actions'):
            action = json.loads(payload)
            if action['state'] == 'running':
                action.update(state='interrupted', finished_at_ms=int(time.time()*1000))
                db.execute('INSERT INTO events(action_id,payload) VALUES(?,?)', (identity, json.dumps(dict(action=action, output=''))))
                db.execute('UPDATE actions SET payload=? WHERE id=?', (json.dumps(action), identity))


class StreamRedactor:
    """Mask before persistence, retaining only an unfinished sensitive prefix.

    Labelled values suppress the remaining stream, including multiline dumps;
    PEM blocks are suppressed through END.
    A URL's content is suppressed through whitespace, including split reads.
    Ordinary text is emitted immediately, without waiting for a newline or EOF.
    """
    def __init__(self):
        import codecs
        self.decoder = codecs.getincrementaldecoder('utf-8')(errors='replace')
        self.pending = ''
        self.mode = ''
        self.block_line = ''
        import urllib.parse
        self.known = sorted({value for v in EXECUTION_SECRETS if v for value in (v,urllib.parse.quote(v,safe=''),urllib.parse.quote_plus(v,safe=''))}, key=len, reverse=True)
        self.markers = SENSITIVE_MARKERS + ('://', '-----begin')

    def feed(self, data, final=False):
        self.pending += self.decoder.decode(data, final=final)
        output = []
        at = 0
        while at < len(self.pending):
            char = self.pending[at]
            if self.mode:
                if self.mode == 'block':
                    self.block_line = (self.block_line + char)[-128:]
                    if char == '\n' and '-----end' in self.block_line.lower():
                        self.mode, self.block_line = '', ''
                        output.append('\n')
                elif self.mode == 'url' and char.isspace():
                    self.mode = ''
                    output.append(char)
                at += 1
                continue
            remaining = self.pending[at:]
            lower = remaining.lower()
            # Prefer the longest known value. A shorter complete value may be
            # the prefix of a longer secret split at this read boundary.
            if any(len(v) > len(remaining) and v.startswith(remaining) for v in self.known):
                if final:
                    output.append('<redacted>')
                    at = len(self.pending)
                break
            known = next((v for v in self.known if remaining.startswith(v)), None)
            marker = next((v for v in self.markers if lower.startswith(v)), None)
            if known:
                output.append('<redacted>')
                at += len(known)
            elif marker:
                self.mode = 'url' if marker == '://' else 'block' if marker == '-----begin' else 'sensitive'
                output.append('[sensitive output omitted]')
                at += len(marker)
            elif any(v.startswith(remaining) for v in self.known) or any(v.startswith(lower) for v in self.markers):
                if final:
                    output.append('<redacted>' if any(v.startswith(remaining) for v in self.known) else remaining)
                    at = len(self.pending)
                break
            else:
                output.append(char)
                at += 1
        self.pending = self.pending[at:]
        return ''.join(output)


def adopt_command_children():
    # On Linux a failed logging process must reap orphaned pipeline members too.
    if sys.platform == 'linux':
        import ctypes
        libc = ctypes.CDLL(None, use_errno=True)
        if libc.prctl(36, 1, 0, 0, 0) != 0:  # PR_SET_CHILD_SUBREAPER
            raise OSError(ctypes.get_errno(), 'cannot supervise command descendants')


def service_diagnostic(args, started_ms):
    if (len(args) < 3 or args[0] != 'systemctl' or
            args[1] not in ('start', 'restart', 'stop', 'reload', 'is-active') or
            not re.fullmatch(r'[A-Za-z0-9_.@:-]+\.(?:service|socket|timer)', args[-1])):
        return ''
    # Keep the query on the VPS clock and in this boot. A missing journal
    # must never replace systemctl's exit status or the original output.
    unit = args[-1]
    try:
        until = time.time()
        data = subprocess.check_output(
            ['journalctl', '--boot', '--unit', unit, '--since', '@%.3f' % (started_ms / 1000),
             '--until', '@%.6f' % until, '--no-pager', '--lines=40', '--output=cat'],
            stderr=subprocess.DEVNULL, timeout=5)
        if not data.strip() or data.strip() == b'-- No entries --':
            return ''
        # A tool may echo a rejected configuration value with no label.
        data = re.sub(rb'(?m)(Line unrecognized: [^`\n]*`[A-Za-z0-9_]+[ \t]*=)[^`\n]+', rb'\1<redacted>', data)
        data = re.sub(rb'(?<![A-Za-z0-9+/])[A-Za-z0-9+/]{43}=', b'<redacted>', data)
        body = StreamRedactor().feed(data, final=True)
        return '\n[journalctl ' + unit + ']\n' + body.rstrip() + '\n'
    except (OSError, subprocess.SubprocessError, ValueError):
        return ''


def run(directory, args, label, capture=False, timeout=None):
    # This durable spool uses bounded events, without limiting total output.
    # It is not a second control-plane operation database.
    action = dict(id=str(uuid.uuid4()), kind='ssh.exec', name=label, step='release.observe', executor='root', command=redact(shlex.join(args))[:8000], state='running', started_at_ms=int(time.time()*1000))
    journal_emit(directory, action)
    process = None
    code = None
    captured = OutputCapture()
    sanitizer = StreamRedactor()
    result = bytearray()
    stream_sanitizers = {}
    try:
        adopt_command_children()
        process = subprocess.Popen(args, stdout=subprocess.PIPE, stderr=subprocess.PIPE if capture else subprocess.STDOUT, pass_fds=(7,), start_new_session=True)
        if capture:
            import selectors
            deadline = time.monotonic() + timeout
            stream_sanitizers = {process.stdout: StreamRedactor(), process.stderr: StreamRedactor()}
            with selectors.DefaultSelector() as selector:
                selector.register(process.stdout, selectors.EVENT_READ)
                selector.register(process.stderr, selectors.EVENT_READ)
                while selector.get_map():
                    remaining = deadline - time.monotonic()
                    if remaining <= 0:
                        raise TimeoutError('check exceeded ' + str(timeout) + ' seconds')
                    for key, _ in selector.select(remaining):
                        data = os.read(key.fileobj.fileno(), 4096)
                        output = stream_sanitizers[key.fileobj].feed(data, final=not data)
                        if not data:
                            selector.unregister(key.fileobj)
                        if output:
                            captured.append(output.encode())
                            action.update(captured.snapshot())
                            journal_emit(directory, action, output)
                        if key.fileobj is process.stdout:
                            result.extend(data)
                            if len(result) > 1024 * 1024:
                                raise RuntimeError('check response exceeds parsing limit')
        while not capture:
            # read() may wait for 4096 bytes or EOF. read1() returns available
            # bytes, including a short diagnostic from a still-running command.
            data = process.stdout.read1(4096)
            output = sanitizer.feed(data, final=not data)
            if output:
                captured.append(output.encode())
                action.update(captured.snapshot())
                journal_emit(directory, action, output)
            if not data:
                break
        code = process.wait(timeout=max(0.001, deadline-time.monotonic())) if capture else process.wait()
        process.stdout.close()
    except BaseException as error:
        # Flush only sanitized pending text, preserving all preceding chunks.
        # Executor failures have no synthetic shell exit code (such as errno).
        pending = ''.join(v.feed(b'', final=True) for v in stream_sanitizers.values()) if capture else sanitizer.feed(b'', final=True)
        diagnostic = StreamRedactor().feed(str(error).encode(), final=True)
        output = pending + '\n[executor] ' + type(error).__name__ + ': ' + diagnostic + '\n'
        captured.append(output.encode())
        action.update(captured.snapshot())
        action.update(state='failed', finished_at_ms=int(time.time()*1000))
        if process is not None and code is None:
            code = process.poll()
            with contextlib.suppress(ProcessLookupError):
                os.killpg(process.pid, signal.SIGKILL)
            with contextlib.suppress(OSError):
                process.wait()
            if sys.platform == 'linux':
                with contextlib.suppress(ChildProcessError):
                    while True:
                        os.waitpid(-process.pid, 0)
        if code is not None:
            action['exit_code'] = code
        journal_emit(directory, action, output)
        raise
    finally:
        if process is not None:
            # Cleanup must not replace the original diagnostic or prevent the
            # terminal event when closing a broken output pipe also fails.
            with contextlib.suppress(Exception):
                process.stdout.close()
                if capture:
                    process.stderr.close()
    if code:
        diagnostic = service_diagnostic(args, action['started_at_ms'])
        if diagnostic:
            captured.append(diagnostic.encode())
            action.update(captured.snapshot())
            journal_emit(directory, action, diagnostic)
    action.update(exit_code=code, state='done' if code == 0 else 'failed', finished_at_ms=int(time.time()*1000))
    action.setdefault('output', '')
    action.setdefault('truncated', False)
    journal_emit(directory, action)
    if code:
        raise RuntimeError(label + ': exit ' + str(code) + '\n' + action.get('output', ''))
    return result.decode('utf-8', errors='replace') if capture else None


@contextlib.contextmanager
def filesystem_action(directory, source, destination):
    identity = str(uuid.uuid4())
    action = dict(id=identity,kind='filesystem',name='Replace binary',step='release.observe',executor='root',command='atomic replace ' + source + ' -> ' + destination,state='running',started_at_ms=int(time.time()*1000))
    journal_emit(directory, action)
    try:
        yield
    except BaseException as error:
        action.update(state='failed',output=redact(str(error)))
        raise
    else:
        action['state'] = 'done'
    finally:
        action['finished_at_ms'] = int(time.time()*1000)
        journal_emit(directory, action, action.get('output', ''))


def load_secrets():
    for name in LAYOUT:
        paths = ['/opt/lazgate/.env'] if name == 'lazgate' else ['/etc/lazgate-' + name + '/config.yaml']
        for path in paths:
            life.safe(path)
            if os.path.isfile(path):
                content = pathlib.Path(path).read_text()
                for match in re.finditer(r"(?im)^\s*[a-z0-9_]*(?:password|secret|token|key)[a-z0-9_]*\s*[:=]\s*([^\r\n]+)", content):
                    value = match[1].strip().strip('"').strip("'")
                    if len(value) >= 4:
                        EXECUTION_SECRETS.append(value)


def check_stop_unit(unit, optional=False):
    unit_path = probe(['systemctl','show','-p','FragmentPath','--value',unit])
    if not unit_path and optional:
        return False
    life.safe(unit_path, False)
    info = os.stat(unit_path)
    known_cascade = unit == 'hysteria-server.service' and hysteria_cascade_present()
    if known_cascade:
        check_hysteria_dropin()
    else:
        paths = probe(['systemctl','show','-p','DropInPaths','--value',unit])
        if paths:
            check_restart_dropin(unit, paths)
    if info.st_uid != 0 or info.st_mode & 0o022:
        raise RuntimeError('unrecognized stop unit: ' + unit)
    return True


def stop_units(selected):
    units = []
    for name, component in selected.items():
        candidates = list(component['target'].get('stops') or [])
        required = [LAYOUT[name][1]] + (['lazgate-updater.service'] if name == 'lazgate' else [])
        if any(unit not in candidates for unit in required):
            raise RuntimeError('release omits a required stop unit: ' + name)
        if name == 'cascade':
            # Older installations may still have the timer. Current installs do
            # not create it; neither it nor the refresh service is routing itself.
            candidates.insert(0, 'lazgate-cascade-utils.timer')
        for unit in candidates:
            if unit not in units and check_stop_unit(unit, optional=name == 'cascade' and unit != LAYOUT[name][1]):
                units.append(unit)
    return units


def affected_services(units):
    # systemd propagates stop through these inverse dependencies, including
    # transitive dependents. Capture state before the first stop, durably below.
    states = {}
    pending = list(units)
    while pending:
        unit = pending.pop(0)
        if unit in states:
            continue
        state = probe(['systemctl', 'show', '-p', 'ActiveState', '--value', unit])
        if state not in ('active', 'inactive', 'failed'):
            raise RuntimeError('service is transitioning; prepare again: ' + unit)
        states[unit] = state
        for property in ('RequiredBy', 'BoundBy', 'ConsistsOf', 'PropagatesStopTo'):
            pending.extend(probe(['systemctl', 'show', '-p', property, '--value', unit]).split())
    return states


def inspect_service_impacts(components):
    impacts = {}
    for component in components:
        name = component['component']
        units = [LAYOUT[name][1]]
        if name == 'cascade':
            units += ['lazgate-cascade-utils.service','lazgate-cascade-utils.timer']
        if name == 'lazgate':
            units += ['lazgate-updater.service']
        for unit in units:
            if unit in impacts:
                continue
            if not check_stop_unit(unit, optional=name == 'cascade' and unit != LAYOUT[name][1]):
                continue
            impacts[unit] = affected_services([unit])
    return impacts


def matches_release_version(binary, expected):
    reported = probe([binary, '--version'], 'Compare with release version - ' + expected)
    return release_version(reported) == release_version(expected)


def validate_binary(directory, artifact, arch, version):
    binary = checked_artifact(directory, artifact)
    with open(binary, 'rb') as stream:
        header = stream.read(20)
    if arch != 'amd64':
        raise RuntimeError('unsupported host architecture')
    machine = 62  # ELF EM_X86_64
    if len(header) < 20 or header[:5] != b'\x7fELF\x02' or header[5] != 1 or int.from_bytes(header[18:20], 'little') != machine:
        raise RuntimeError('wrong ELF architecture: ' + artifact['name'])
    os.chmod(binary, 0o700)
    if not matches_release_version(binary, version):
        raise RuntimeError('binary version mismatch: ' + artifact['name'])


def replace_binary(directory, source, destination):
    life.safe(destination, False)
    pending = destination + '.lazgate-update-' + os.path.basename(directory)
    life.safe(pending)
    if os.path.lexists(pending):
        os.unlink(pending)
    if os.path.isfile(destination) and hash_file(destination) == hash_file(source):
        return
    with filesystem_action(directory, source, destination):
        fd = os.open(pending, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        try:
            with os.fdopen(fd, 'wb') as out, open(source, 'rb') as src:
                import shutil
                shutil.copyfileobj(src, out)
                os.fchmod(out.fileno(), 0o755)
                out.flush()
                os.fsync(out.fileno())
            os.replace(pending, destination)
            d = os.open(os.path.dirname(destination), os.O_DIRECTORY)
            try:
                os.fsync(d)
            finally:
                os.close(d)
        finally:
            if os.path.exists(pending):
                os.unlink(pending)


def execute(directory):
    global PROBE_DIRECTORY
    previous = PROBE_DIRECTORY
    PROBE_DIRECTORY = directory
    try:
        return execute_plan(directory)
    finally:
        PROBE_DIRECTORY = previous


def checkpoint_action(directory, key, action, repeat=False):
    state = read(directory + '/state.json')
    if not repeat and key in state.get('completed', []):
        return
    state['current_action'] = key
    save(directory + '/state.json', state)
    action()
    state = read(directory + '/state.json')
    if key not in state.setdefault('completed', []):
        state['completed'].append(key)
    save(directory + '/state.json', state)


def execute_plan(directory):
    plan = read(directory + '/plan.json')
    state = read(directory + '/state.json')
    resume_awg = (state['state'] == 'resuming' and
                  state.get('current_action') == 'restore/awg-quick@awg0.service')
    if state['state'] not in ('prepared', 'resuming'):
        raise RuntimeError('update was already launched; replay is disabled')
    state['state'] = 'running'
    save(directory + '/state.json', state)
    try:
        load_secrets()
        selected = {c['installed']['component']: c for c in plan['components']}
        arch = plan['inventory']['architecture']
        def prepare():
            current = inventory(plan['id'])
            if not same_inventory(current, plan['inventory']):
                raise RuntimeError('host inventory changed before execution')
            units = stop_units(selected)
            services_before = affected_services(units)
            if 'service_impacts' in current:
                inspected = {}
                for unit in units:
                    inspected.update(current['service_impacts'][unit])
                if services_before != inspected:
                    raise RuntimeError('service dependencies or activation changed')
            state = read(directory + '/state.json')
            state['services_before'] = services_before
            state['stop_units'] = units
            save(directory + '/state.json', state)
            for name, component in selected.items():
                target = component['target']
                for artifact in target.get('artifacts', []):
                    checked_artifact(directory, artifact)
                if not target.get('configuration_only'):
                    validate_binary(directory,target['binaries'][arch],arch,target['version'])
                if name == 'lazgate':
                    validate_binary(directory,target['updater_binaries'][arch],arch,target['version'])
                script = checked_artifact(directory, target['migrations'])
                run(directory, ['bash', '-n', script], 'Check migration syntax')
                catalogue = json.loads(probe(['bash', '-c', 'source "$1"; lazgate_migration_catalogue', 'catalogue', script]))
                if catalogue != (target.get('steps') or []):
                    raise RuntimeError('migration catalogue differs from release')
                procedure = target.get('uninstaller')
                if procedure:
                    checked_artifact(directory, procedure['artifact'])
        checkpoint_action(directory, 'prepare', prepare)
        if any(step.get('label') == MASQUE_TRANSPORT_STEP for step in plan['order']):
            checkpoint_action(directory, 'prepare-masque-transport', lambda: run(directory, [
                sys.executable, '-I', '-c',
                'import sys; sys.path.insert(0,sys.argv[1]); from executor import prepare_masque_transport; prepare_masque_transport(sys.argv[1])',
                directory], 'Prepare MASQUE transport before stopping services'))
        state = read(directory + '/state.json')
        units, services_before = state['stop_units'], state['services_before']
        required_units = {LAYOUT[name][1] for name in selected}
        if 'lazgate' in selected:
            required_units.add('lazgate-updater.service')
        if not required_units.issubset(units):
            raise RuntimeError('saved plan omits required stop units')
        def register():
            registry = life.registry()
            for name, component in selected.items():
                procedure = component['target'].get('uninstaller')
                if procedure:
                    owner = LAYOUT[name][2]
                    record = registry['components'][owner]
                    version = procedure['version']
                    life.version_key(version)
                    source = checked_artifact(directory, procedure['artifact'])
                    destination = ROOT + '/uninstallers/' + owner + '/' + version + '.sh'
                    existing = record['versions'].get(version)
                    if existing and existing != procedure['artifact']['sha256']:
                        raise RuntimeError('uninstaller changed without version bump')
                    if existing:
                        if hash_file(destination) != existing:
                            raise RuntimeError('saved uninstaller checksum mismatch')
                    else:
                        life.atomic(destination, pathlib.Path(source).read_bytes(), 0o700)
                        record['versions'][version] = procedure['artifact']['sha256']
                        life.save(registry)
                for step in component['baseline'] or []:
                    mark(step, 'recognized-source:' + component['installed']['version'])
        checkpoint_action(directory, 'register-procedures', register)
        # A reboot may have restarted services while disk migrations stayed complete.
        completed = state.get('completed', [])
        if any('plan/' + str(i) not in completed for i in range(len(plan['order']))):
            for unit in units:
                checkpoint_action(directory, 'stop/' + unit,
                                  lambda unit=unit: run(directory, ['systemctl', 'stop', unit], 'stop'), repeat=True)
        for index, step in enumerate(plan['order']):
            def apply(step=step):
                name = step['component']
                component = selected[name]
                if step['action'] == 'migrate':
                    migration = next(m for m in component['target']['steps'] if m['label'] == step['label'])
                    migrate(directory, component, migration)
                elif step['action'] == 'replace':
                    source = checked_artifact(directory, component['target']['binaries'][arch])
                    destination = LAYOUT[name][0]
                    replace_binary(directory, source, destination)
                    state = read(directory + '/state.json')
                    state['components'][name]['actual_version'] = probe([destination, '--version'])
                    save(directory + '/state.json', state)
                elif step['action'] == 'verify' and name == 'hysteria-cascade':
                    check_hysteria_dropin()
                    state=read(directory + '/state.json')
                    state['components'][name]['actual_version']=probe([LAYOUT[name][0],'--version'])
                    save(directory + '/state.json',state)
                elif step['action'] == 'replace-updater' and name == 'lazgate':
                    source = checked_artifact(directory,component['target']['updater_binaries'][arch])
                    replace_binary(directory,source,UPDATER_BINARY)
                else:
                    raise RuntimeError('unknown update action')
            checkpoint_action(directory, 'plan/' + str(index), apply)
        # Older immutable plans cannot acquire a new migration. Repair only a
        # failed AWG restore under the host lock, without marking a release step.
        if (resume_awg and 'amnezia-agent' in selected and
                services_before.get('awg-quick@awg0.service') == 'active' and
                not any(step['label'] == 'amnezia-agent/20261214T084524Z-pre-repair-awg-hooks.sh'
                        for step in selected['amnezia-agent']['target']['steps'])):
            run(directory, ['bash', '-eu', '-c', AWG_REPAIR], 'Repair AmneziaWG configuration before retrying startup')
        checkpoint_action(directory, 'reload', lambda: run(directory, ['systemctl', 'daemon-reload'], 'reload units'))
        import fcntl
        fcntl.flock(7, fcntl.LOCK_UN)
        try:
            for unit in reversed(units):
                if unit in required_units or services_before[unit] == 'active':
                    key = 'start/' + unit
                    command = 'restart' if unit == 'lazgate-updater.service' and key not in completed else 'start'
                    checkpoint_action(directory, key, lambda: run(directory, ['systemctl', command, unit], 'start'), repeat=True)
            for unit, previous in services_before.items():
                if unit not in units and previous == 'active':
                    def restore(unit=unit):
                        run(directory, ['systemctl', 'start', unit], 'restore dependent service')
                        run(directory, ['systemctl', 'is-active', '--quiet', unit], 'dependent service readiness')
                    checkpoint_action(directory, 'restore/' + unit, restore, repeat=True)
            def readiness():
                if 'lazgate' in selected:
                    run(directory,['systemctl','is-active','--quiet','lazgate-updater.service'],'updater readiness')
                    expected = selected['lazgate']['target']
                    if hash_file(UPDATER_BINARY) != expected['updater_binaries'][arch]['sha256'] or not matches_release_version(UPDATER_BINARY, expected['version']):
                        raise RuntimeError('updater version or checksum mismatch')
                for name, component in selected.items():
                    if not matches_release_version(LAYOUT[name][0], component['target']['version']):
                        raise RuntimeError('installed version mismatch: ' + name)
                    if name == 'hysteria-cascade':
                        verify_hysteria_cascade(directory)
                    elif name != 'cascade':
                        run(directory, ['systemctl', 'is-active', '--quiet', LAYOUT[name][1]], 'local readiness')
                    else:
                        run(directory, ['systemctl', 'is-active', '--quiet', LAYOUT[name][1]], 'cascade service readiness')
                        snapshot = read('/etc/lazgate-cascade/conf.json')
                        if snapshot.get('sources'):
                            additional_families = ['6'] if snapshot.get('outgoing_ipv6') else []
                            run(directory, ['bash', '-c', ROUTING_CHECK, 'cascade-readiness', *additional_families], 'cascade applied routing')
            checkpoint_action(directory, 'readiness', readiness, repeat=True)
        finally:
            fcntl.flock(7, fcntl.LOCK_EX)
        state = read(directory + '/state.json')
        state['state'] = 'awaiting_confirmation'
        save(directory + '/state.json', state)
    except BaseException as error:
        state = read(directory + '/state.json')
        state.update(state='failed', error=redact(str(error)))
        state['services'] = {}
        for name, layout in LAYOUT.items():
            try:
                state['services'][name] = probe(['systemctl','show','-p','ActiveState','--value',layout[1]])
            except Exception as observation_error:
                state['services'][name] = redact(str(observation_error))
        save(directory + '/state.json', state)
        raise


def publish_panel_version(version):
    # The installer uses a root-owned 0600 file in a 0755 directory.
    # life.atomic requires a private parent, unlike /opt/lazgate.
    path = PANEL_VERSION
    life.safe(path)
    parent = os.path.dirname(path)
    info = os.stat(parent)
    if info.st_uid != os.geteuid() or info.st_mode & 0o022:
        raise RuntimeError('unsafe panel directory')
    if os.path.exists(path):
        info = os.lstat(path)
        if not stat.S_ISREG(info.st_mode) or info.st_uid != os.geteuid():
            raise RuntimeError('unsafe panel version file')
    fd, pending = tempfile.mkstemp(prefix='.version-', dir=parent)
    try:
        with os.fdopen(fd, 'wb') as out:
            out.write((version + '\n').encode('ascii'))
            os.fchmod(out.fileno(), 0o600)
            out.flush()
            os.fsync(out.fileno())
        os.replace(pending, path)
        directory_fd = os.open(parent, os.O_RDONLY | os.O_DIRECTORY)
        try:
            os.fsync(directory_fd)
        finally:
            os.close(directory_fd)
    finally:
        if os.path.exists(pending):
            os.unlink(pending)


def confirm(directory):
    state = read(directory + '/state.json')
    if state['state'] == 'success':
        return
    if state['state'] != 'awaiting_confirmation':
        raise RuntimeError('host update is not ready for confirmation')
    plan = read(directory + '/plan.json')
    registry = life.registry()
    if 'prune' not in state:
        state['prune'] = {}
        for c in plan['components']:
            name = c['installed']['component']
            procedure = c['target'].get('uninstaller')
            if procedure:
                owner = LAYOUT[name][2]
                state['prune'][owner] = {v:h for v,h in registry['components'][owner]['versions'].items() if v != procedure['version']}
        save(directory + '/state.json', state)
    for c in plan['components']:
        name = c['installed']['component']
        procedure = c['target'].get('uninstaller')
        if procedure:
            owner = LAYOUT[name][2]
            record = registry['components'][owner]
            retained = procedure['version']
            retained_path = ROOT + '/uninstallers/' + owner + '/' + retained + '.sh'
            if record['versions'].get(retained) != procedure['artifact']['sha256'] or hash_file(retained_path) != procedure['artifact']['sha256']:
                raise RuntimeError('retained uninstaller checksum mismatch')
            for version, expected in state['prune'].get(owner, {}).items():
                if version == retained or record['versions'].get(version, expected) != expected:
                    raise RuntimeError('old uninstaller registry checksum mismatch')
                path = ROOT + '/uninstallers/' + owner + '/' + version + '.sh'
                life.safe(path)
                if os.path.exists(path):
                    if hash_file(path) != expected:
                        raise RuntimeError('old uninstaller checksum mismatch')
                    life.remove(path)
                # Persist the unlink before forgetting its cleanup procedure.
                fd = os.open(os.path.dirname(path), os.O_RDONLY | os.O_DIRECTORY)
                try:
                    os.fsync(fd)
                finally:
                    os.close(fd)
                record['versions'].pop(version, None)
                life.save(registry)
        state['components'][name]['successful_release'] = plan['release']['version']
        life.remove(ROOT + '/release-baselines/' + name + '.json')
    # Confirm runs under the host lock. Publish generation and success in one atomic save.
    generation = max((receipt.get('release_generation', 0) for _, receipt in successful_updates()), default=0) + 1
    # The newly installed updater handles confirmation even when the previous
    # release launched the update. A failed write must remain retryable.
    if any(c['installed']['component'] == 'lazgate' for c in plan['components']):
        publish_panel_version(plan['release']['version'])
    state.update(state='success', release=plan['release']['version'], release_generation=generation)
    save(directory + '/state.json', state)


def download_assets(directory, plan, base):
    import urllib.request
    import urllib.parse
    artifacts = {}
    for c in plan['components']:
        target = c['target']
        selected = [target['migrations']] + target.get('artifacts', [])
        if not target.get('configuration_only'):
            selected.append(target['binaries'][plan['inventory']['architecture']])
        if target.get('updater_binaries'):
            selected.append(target['updater_binaries'][plan['inventory']['architecture']])
        if target.get('uninstaller'):
            selected.append(target['uninstaller']['artifact'])
        for artifact in selected:
            if artifact['name'] in artifacts and artifacts[artifact['name']] != artifact:
                raise RuntimeError('conflicting artifact descriptors')
            artifacts[artifact['name']] = artifact
    for artifact in artifacts.values():
        name = artifact['name']
        if not re.fullmatch('[A-Za-z0-9][A-Za-z0-9._-]*', name):
            raise RuntimeError('invalid artifact name')
        if os.path.isfile(directory + '/assets/' + name) and hash_file(directory + '/assets/' + name) == artifact['sha256']:
            continue
        with urllib.request.urlopen(base.rstrip('/') + '/' + name, timeout=60) as response:
            if urllib.parse.urlparse(response.url).scheme != 'https':
                raise RuntimeError('insecure download redirect')
            pending = directory + '/.download'
            digest = hashlib.sha256()
            size = 0
            try:
                fd = os.open(pending, os.O_CREAT | os.O_TRUNC | os.O_WRONLY | os.O_NOFOLLOW, 0o600)
                with os.fdopen(fd, 'wb') as out:
                    while chunk := response.read(64 * 1024):
                        size += len(chunk)
                        if size > 256 * 1024 * 1024:
                            raise RuntimeError('artifact exceeds download limit')
                        digest.update(chunk)
                        out.write(chunk)
                    out.flush()
                    os.fsync(out.fileno())
                if digest.hexdigest() != artifact['sha256']:
                    raise RuntimeError('artifact checksum mismatch: ' + name)
                os.replace(pending, directory + '/assets/' + name)
                fd = os.open(directory + '/assets', os.O_DIRECTORY)
                try:
                    os.fsync(fd)
                finally:
                    os.close(fd)
            finally:
                with contextlib.suppress(FileNotFoundError):
                    os.unlink(pending)

def launch(plan, base, executor_source, lifecycle_source):
    import urllib.request
    import urllib.parse
    identity = str(uuid.UUID(plan['id']))
    directory = WORK + '/' + identity
    life.recover_update_preparations()
    # Idempotent delivery means observation only, never restart an old service.
    if os.path.exists(directory):
        if read(directory + '/plan.json') != plan:
            raise RuntimeError('operation identity already belongs to another plan')
        print(json.dumps({k:v for k,v in read(directory + '/state.json').items() if k != 'actions'}))
        return
    current = inventory()
    if current['blocked'] or not same_inventory(current, plan['inventory']):
        raise RuntimeError('host inventory changed or host is blocked; prepare another plan')
    parsed = urllib.parse.urlparse(base)
    if parsed.scheme != 'https' or parsed.username or parsed.password or parsed.query or parsed.fragment or '/latest/' in base:
        raise RuntimeError('release source must be a pinned trusted HTTPS URL')
    life.private_directory(ROOT)
    life.private_directory(WORK)
    staging = WORK + '/.preparing-' + identity
    life.private_directory(staging)
    save(staging + '/plan.json', plan)
    save(staging + '/state.json', dict(state='prepared', checkpoint_version=2, base=base, completed=[], acknowledged=False, actions=[], components={c['installed']['component']:dict(source_version=c['installed']['version'], target_version=c['target']['version'], successful_release=c['installed'].get('release') or plan['inventory'].get('panel_release' if c['installed']['component'] == 'lazgate' else 'host_release'), actual_version=c['installed']['version']) for c in plan['components']}))
    # Publish both files as one durable intent. No downloads or executor exist
    # in staging, so an interrupted unpublished preparation is safe to discard.
    os.rename(staging, directory)
    fd = os.open(WORK, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)
    try:
        save(ROOT + '/update-block.json', dict(operation_id=identity))
        life.atomic(directory + '/executor.py', executor_source.encode())
        life.atomic(directory + '/lifecycle.py', lifecycle_source.encode())
        life.private_directory(directory + '/assets')
        download_assets(directory, plan, base)
        unit = 'lazgate-release-' + identity + '.service'
        subprocess.run(['systemd-run', '--quiet', '--no-block', '--unit=' + unit,
                        '--property=Type=oneshot', '--property=Restart=no',
                        '--property=TimeoutStartSec=2h', '/usr/bin/python3', directory + '/executor.py',
                        'execute', identity], check=True)
    except BaseException as error:
        state = read(directory + '/state.json')
        state.update(state='failed', error=redact(str(error)))
        save(directory + '/state.json', state)
        raise
    print(json.dumps({k:v for k,v in read(directory + '/state.json').items() if k != 'actions'}))


def resume(directory, identity, attempt):
    attempt = str(uuid.UUID(attempt))
    state = read(directory + '/state.json')
    if state.get('checkpoint_version') != 2:
        raise RuntimeError('Legacy release checkpoint lacks completed-action cursor; cleanup or manual recovery is required')
    if attempt == state.get('observer_attempt', state.get('attempt')):
        return
    previous = set(state.get('previous_attempts', []))
    previous.update(key for key in (state.get('attempt'), state.get('observer_attempt')) if key)
    if attempt in previous:
        raise RuntimeError('Stale release attempt; continuation rejected')
    state['previous_attempts'] = sorted(previous)
    if state['state'] in ('success', 'awaiting_confirmation'):
        state['observer_attempt'] = attempt
        save(directory + '/state.json', state)
        return
    result = subprocess.run(['systemctl','show','-p','LoadState','-p','ActiveState','-p','Job',
                             'lazgate-release-' + identity + '.service'],capture_output=True,text=True)
    status = dict(line.split('=',1) for line in result.stdout.splitlines() if '=' in line)
    if status.get('LoadState') != 'not-found':
        if result.returncode or 'ActiveState' not in status or 'Job' not in status:
            raise RuntimeError('Cannot establish executor ownership; continuation refused')
        if status['ActiveState'] not in ('inactive','failed') or (status['Job'].split(' ',1)[0] or '0') != '0':
            state['observer_attempt'] = attempt
            save(directory + '/state.json', state)
            return
    state.update(attempt=attempt, observer_attempt=attempt, state='resuming', observed=False, error='')
    save(directory + '/state.json', state)
    try:
        plan = read(directory + '/plan.json')
        block_path = ROOT + '/update-block.json'
        life.safe(block_path)
        if not os.path.exists(block_path):
            # launch publishes the immutable plan before it can create the block.
            # Only an untouched preparation matching the physical host can reclaim it.
            if (plan['id'] != identity or state.get('completed') or state.get('current_action') or
                    not same_inventory(inventory(identity), plan['inventory'])):
                raise RuntimeError('Cannot recover missing release reservation')
            save(block_path, dict(operation_id=identity))
        if read(block_path)['operation_id'] != identity:
            raise RuntimeError('Release operation was superseded')
        for name, source in (('executor.py', globals().get('EXECUTOR_SOURCE')),
                             ('lifecycle.py', globals().get('LIFECYCLE_SOURCE'))):
            path = directory + '/' + name
            life.safe(path)
            if source is not None:
                # The explicit resume has established that no worker is active.
                # Use this checkpoint-compatible executor for the remaining actions.
                life.atomic(path, source.encode())
            elif not os.path.isfile(path):
                raise RuntimeError('Missing executor source for preparation recovery: ' + name)
        life.private_directory(directory + '/assets')
        download_assets(directory, plan, state['base'])
        subprocess.run(['systemctl', 'reset-failed', 'lazgate-release-' + identity + '.service'], check=False)
        subprocess.run(['systemd-run','--quiet','--no-block','--unit=lazgate-release-' + identity + '.service',
                        '--property=Type=oneshot','--property=Restart=no','--property=TimeoutStartSec=2h',
                        '/usr/bin/python3', directory + '/executor.py','execute',identity],check=True)
    except BaseException as error:
        state.update(state='failed', error=redact(str(error)))
        save(directory + '/state.json', state)
        raise


def observe_executor(directory, identity):
    state = read(directory + '/state.json')
    if state['state'] in ('awaiting_confirmation', 'success'):
        return state
    try:
        # Preparation holds the same host lock until systemd accepts the job.
        # Never turn a live download into an interrupted update, or wait behind it.
        with life.locked(blocking=False):
            state = read(directory + '/state.json')
            if state['state'] not in ('prepared', 'resuming', 'running'):
                if state['state'] in ('failed', 'interrupted'):
                    journal_interrupted(directory)
                return state
            result = subprocess.run(['systemctl','show','-p','LoadState','-p','ActiveState','-p','Job','lazgate-release-' + identity + '.service'],capture_output=True,text=True)
            status = dict(line.split('=',1) for line in result.stdout.splitlines() if '=' in line)
            missing = status.get('LoadState') == 'not-found'
            if not missing and (result.returncode or 'ActiveState' not in status or 'Job' not in status):
                raise RuntimeError('cannot confirm executor systemd state')
            job = status.get('Job','0').split(' ',1)[0] or '0'
            if missing or (status.get('ActiveState') in ('inactive','failed') and job == '0'):
                state.update(state='interrupted', error='Executor stopped; automatic continuation is disabled')
                journal_interrupted(directory)
                save(directory + '/state.json', state)
            return state
    except BlockingIOError:
        return read(directory + '/state.json')


def acknowledge(directory, identity):
    if journal_page(directory)['events']:
        raise RuntimeError('journal receipt is not yet acknowledged')
    state = read(directory + '/state.json')
    if state['state'] != 'success':
        raise RuntimeError('cannot acknowledge incomplete update')
    life.remove(directory + '/assets')
    state['acknowledged'] = True
    save(directory + '/state.json', state)
    blocker = ROOT + '/update-block.json'
    if os.path.exists(blocker) and read(blocker)['operation_id'] == identity:
        life.remove(blocker)



def main():
    if os.geteuid() != 0:
        raise RuntimeError('root privileges are required')
    command = sys.argv[1]
    if command == 'inventory':
        with life.locked():
            print(json.dumps(inventory()))
        return
    identity = str(uuid.UUID(sys.argv[2]))
    directory = WORK + '/' + identity
    if command == 'journal-ack':
        journal_ack(directory, int(sys.argv[3]))
        print('{}')
        return
    if command == 'observe':
        if not os.path.exists(directory + '/state.json'):
            try:
                with life.locked(blocking=False):
                    life.recover_update_preparations()
                    if not os.path.exists(directory + '/state.json'):
                        print(json.dumps(dict(state='not_started', error='No executor state was published; preparation did not launch a service', actions=[])))
                        return
            except BlockingIOError:
                print(json.dumps(dict(state='starting', error='Host mutation is still running; launch outcome is not yet known')))
                return
            except Exception as error:
                print(json.dumps(dict(state='inspection_required', error=redact(str(error)))))
                return
        state = read(directory + '/state.json')
        journal_import_legacy(directory, state)
        state = observe_executor(directory, identity)
        state.pop('actions', None)
        state['journal'] = journal_page(directory)
        print(json.dumps(state))
        return
    with life.locked():
        if command in ('confirm', 'ack', 'receipt', 'fail-confirmation') and len(sys.argv) > 3:
            expected = str(uuid.UUID(sys.argv[3]))
            state = read(directory + '/state.json')
            if expected != state.get('observer_attempt', state.get('attempt', str(uuid.UUID(int=0)))):
                raise RuntimeError('Stale release attempt; control command rejected')
        if command == 'execute':
            execute(directory)
        elif command == 'resume':
            resume(directory, identity, sys.argv[3])
        elif command == 'confirm':
            confirm(directory)
        elif command == 'fail-confirmation':
            state = read(directory + '/state.json')
            if state['state'] == 'awaiting_confirmation':
                state.update(state='failed', error='Control-plane configuration confirmation failed')
                save(directory + '/state.json', state)
        elif command == 'receipt':
            if journal_page(directory)['events']:
                raise RuntimeError('journal receipt is not yet acknowledged')
            state = read(directory + '/state.json')
            state['observed'] = True
            save(directory + '/state.json', state)
        elif command == 'ack':
            acknowledge(directory, identity)
        else:
            raise RuntimeError('unknown executor command')

if __name__ == '__main__':
    main()
