"""Destructive fixture: run only in a dedicated, disposable systemd container."""
import importlib.util
import os
import pathlib
import pwd
import subprocess
import uuid
import sys

if os.environ.get('LAZGATE_UNINSTALL_FIXTURE') != '1' or not pathlib.Path('/.dockerenv').exists() or os.geteuid() != 0:
    raise SystemExit('requires explicitly selected disposable root container')
source = pathlib.Path(__file__).with_name('host.py')
spec = importlib.util.spec_from_file_location('host', source)
host = importlib.util.module_from_spec(spec)
spec.loader.exec_module(host)
if pathlib.Path(host.ROOT).exists():
    raise SystemExit('fixture is not empty; refusing takeover')
for component in ('hysteria', 'masque'):
    if host.exists_before(component): raise SystemExit('existing VPN installation')
    try:
        pwd.getpwnam(host.PROFILES[component][1])
        raise SystemExit('existing management account')
    except KeyError:
        pass


def command(*args):
    subprocess.run(args, check=True)


def script(component):
    return ("#!/bin/sh\nset -eu\nLAZGATE_PROCEDURE_PATH=$0\nexport LAZGATE_PROCEDURE_PATH\nexec python3 - '" + component + "' \"$@\" 3<&0 <<'LAZGATE_UNINSTALL_PYTHON'\n" + source.read_text() + "\nLAZGATE_UNINSTALL_PYTHON\n").encode()


def write(path, text, mode=0o600):
    p = pathlib.Path(path)
    p.parent.mkdir(parents=True, exist_ok=True)
    p.write_text(text)
    p.chmod(mode)


def install(component):
    service, agent, config, binaries, data, user = host.PROFILES[component]
    identity = str(uuid.uuid4())
    with host.locked(): host.prepare(component, script(component))
    for name, home in ((agent, '/home/' + agent), (user, '/var/lib/' + user)):
        command('useradd', '--system', '--create-home', '--home-dir', home, '--shell', '/bin/sh', name)
    pathlib.Path(config).mkdir(parents=True)
    write('/etc/' + agent + '/config.yaml', 'installation_id: "' + identity + '"\n')
    write('/usr/local/bin/' + agent, '#!/bin/sh\nexec sleep infinity\n', 0o755)
    for binary in binaries: write(binary, '#!/bin/sh\nexec sleep infinity\n', 0o755)
    for unit, name in ((service, user), (agent, agent)):
        write('/etc/systemd/system/' + unit + '.service', '[Unit]\nDescription=Disposable uninstall fixture\n[Service]\nUser=' + name + '\nExecStart=/bin/sleep infinity\n[Install]\nWantedBy=multi-user.target\n', 0o644)
    marker = '/var/lib/lazgate-provisioning/owners/' + agent
    pathlib.Path(marker).parent.mkdir(parents=True, exist_ok=True, mode=0o700)
    write(marker, identity + '\n')
    write('/etc/sudoers.d/' + agent, agent + ' ALL=(root) NOPASSWD:ALL\n', 0o440)
    command('systemctl', 'daemon-reload')
    command('systemctl', 'enable', '--now', service + '.service', agent + '.service')
    r = host.registry(); r['components'][component]['phase'] = 'installed';host.save(r)
    return identity

if len(sys.argv) > 1 and sys.argv[1] == '--prepare-ssh':
    identity = install('hysteria')
    print(identity, flush=True)
    sys.exit(0)

first = install('hysteria')
second = install('masque')
with host.locked(): host.prepare('caddy', script('caddy'))
write('/opt/lazgate/caddy-sites/foreign.caddy', 'example.test { respond "fixture" }\n', 0o644)
# No network helper was installed in this partial MASQUE installation.

def clean(component, identity):
    saved = host.procedure_path(component, host.VERSION)
    result = subprocess.run(['systemd-run', '--quiet', '--wait', '--pipe', '--collect', '--unit=lazgate-test-clean-' + component,
                              '/bin/sh', saved, 'cleanup', identity], input='ACK\n', text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    print(result.stdout)
    if result.returncode: raise SystemExit('cleanup failed: ' + component)
    assert 'LAZGATE_CLEANUP_RESULT_V1 success' in result.stdout
    assert not pathlib.Path('/var/lib/lazgate-cleanup/' + identity).exists()
    try:
        pwd.getpwnam(host.PROFILES[component][1]);raise AssertionError('management account retained')
    except KeyError: pass

clean('hysteria', first)
command('systemctl', 'is-active', '--quiet', 'laz-masque.service')
assert pathlib.Path(host.ROOT).exists()
assert pathlib.Path('/opt/lazgate/caddy-sites/foreign.caddy').exists()
pathlib.Path('/opt/lazgate/caddy-sites/foreign.caddy').unlink()
clean('masque', second)
assert not pathlib.Path(host.ROOT).exists()
assert pathlib.Path(host.LOCK).exists(), 'stable lock inode must outlive the catalogue'
print('PASS: real systemd stop, management user deletion, shared-site retention, neighbour survival, result ACK, final catalogue removal')
