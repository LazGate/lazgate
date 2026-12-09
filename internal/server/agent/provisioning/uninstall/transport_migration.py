"""Host update steps for the jointly managed cascade and MASQUE transport."""
import contextlib
CASCADE_UTILS = '/usr/local/bin/lazgate-cascade-utils'
CASCADE_SNAPSHOT = '/etc/lazgate-cascade/conf.json'
MASQUE_BINARIES = ('/usr/local/bin/laz-masque-server', '/usr/local/bin/laz-masque-probe')
MASQUE_CONF = '/etc/masque/masque.toml'
MASQUE_UNIT = 'laz-masque.service'
ROUTING_UNIT = 'lazgate-cascade-routing.service'
MASQUE_LINK = '/etc/lazgate-cascade/masque0.conf'
MASQUE_TARGET = '/etc/lazgate-masque-agent/cascade-routing.json'


def transport_atomic(path, data, mode):
    safe(path)
    fd, pending = tempfile.mkstemp(prefix='.transport-', dir=os.path.dirname(path))
    try:
        os.fchmod(fd, mode)
        with os.fdopen(fd, 'wb') as stream:
            stream.write(data)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(pending, path)
        fd = os.open(os.path.dirname(path), os.O_DIRECTORY)
        try:
            os.fsync(fd)
        finally:
            os.close(fd)
    finally:
        if os.path.exists(pending):
            os.unlink(pending)


def transport_file(path):
    safe(path, False)
    info = os.stat(path)
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or info.st_mode & 0o022:
        raise RuntimeError('untrusted transport configuration or executable: ' + path)
    return pathlib.Path(path).read_bytes()


def transport_service_active(unit):
    _, code = run('systemctl', 'is-active', '--quiet', unit, allowed=(0, 3, 4), result=True, purpose=f'Check the service state - {unit}')
    return code == 0


@contextlib.contextmanager
def transport_release_host_lock():
    # The routing unit acquires the same lock when systemd starts it.
    fcntl.flock(7, fcntl.LOCK_UN)
    try:
        yield
    finally:
        fcntl.flock(7, fcntl.LOCK_EX)


def transport_masque_ready():
    run('systemctl', 'is-active', '--quiet', MASQUE_UNIT, purpose='Verify MASQUE startup')
    run('curl', '-fsS', '--max-time', '2', '--retry', '15', '--retry-delay', '1',
        '--retry-connrefused', '--retry-max-time', '25', '--output', '/dev/null',
        'http://127.0.0.1:9090/readyz', purpose='Check MASQUE readiness after update')


def transport_start_services(services):
    with transport_release_host_lock():
        for unit in services:
            run('systemctl', 'start', unit, purpose=f'Start the service - {unit}')
        if MASQUE_UNIT in services:
            transport_masque_ready()


def transport_stage_masque(directory):
    server = MASQUE_BINARIES[0]
    for binary in MASQUE_BINARIES:
        transport_file(binary)
    version = run(server, '--version', purpose='Read the MASQUE server version').strip()
    release = MASQUE_RELEASE.removeprefix('v')
    probe = run(MASQUE_BINARIES[1], '--version', purpose='Read the MASQUE probe version').strip()
    if version == 'laz-masque-server ' + release and probe == 'laz-masque-probe ' + release:
        path = server
        binaries = ()
    elif version in ('laz-masque-server 0.1.0+masque.0.15.0', 'laz-masque-server ' + release):
        staged = directory + '/download'
        private_directory(staged)
        run_script('download-masque.sh', 'set -eu\ntmp=$1\nmasque_release=$2\n' + MASQUE_RELEASE_DOWNLOAD,
                   '/bin/sh', staged, MASQUE_RELEASE, purpose='Download MASQUE server files')
        name = pathlib.Path(staged + '/archive-name').read_text().strip()
        if not re.fullmatch(r'laz-masque-server-v[0-9.+a-z-]+-linux-(x86_64|aarch64)', name):
            raise RuntimeError('invalid MASQUE archive directory')
        binaries = tuple(staged + '/' + name + '/bin/' + os.path.basename(binary) for binary in MASQUE_BINARIES)
        path = binaries[0]
    else:
        raise RuntimeError('installed MASQUE server is outside the managed upgrade contract')
    run(path, '--config', MASQUE_CONF, 'check-config', purpose='Validate the MASQUE configuration')
    return binaries



def cascade_restart_dropin(unit, install):
    directory = '/etc/systemd/system/' + unit + '.d'
    path = directory + '/' + CASCADE_RESTART_DROPIN_NAME
    expected = (CASCADE_ROUTING_RESTART if unit == ROUTING_UNIT else CASCADE_SOURCE_RESTART).encode()
    if present(path):
        if transport_file(path) != expected:
            raise RuntimeError('unrecognized cascade restart dependency: ' + path)
        if install:
            return False
        remove(path)
        if not os.listdir(directory):
            os.rmdir(directory)
        return True
    if not install:
        return False
    safe(directory)
    os.makedirs(directory, mode=0o755, exist_ok=True)
    transport_atomic(path, expected, 0o600)
    return True


def install_cascade_restart_dependencies(sources, units):
    changed = False
    for unit in (ROUTING_UNIT, *(units[src['name']] for src in sources)):
        changed = cascade_restart_dropin(unit, True) or changed
    if changed:
        run('systemctl', 'daemon-reload', purpose='Reload systemd unit definitions')


def cascade_transport_migrate(component, verify_first=False):
    assets = os.environ.get('LAZGATE_UPDATE_ASSETS', '')
    if not assets.startswith(ROOT + '/updates/') or not assets.endswith('/assets'):
        raise RuntimeError('transport migration requires the host update executor')
    safe(assets, False)
    state = json.loads(transport_file(os.path.dirname(assets) + '/state.json'))
    if component == 'cascade':
        if not present(CASCADE_SNAPSHOT):
            return
        snapshot = json.loads(transport_file(CASCADE_SNAPSHOT))
        sources = snapshot.get('sources')
        if not sources:
            return
        units = {'amnezia': 'awg-quick@awg0.service', 'masque': MASQUE_UNIT}
        previous = state.get('services_before', {})
        services = [unit for unit in (ROUTING_UNIT, *(units.get(src['name']) for src in sources))
                    if previous.get(unit) == 'active']
        if verify_first:
            install_cascade_restart_dependencies(sources, units)
            try:
                run(CASCADE_UTILS, 'verify-transport', purpose='Verify the cascade transport')
                return
            except RuntimeError as error:
                print('Reconciling cascade MTU and MSS: ' + str(error), flush=True)
        try:
            run(CASCADE_UTILS, 'apply', CASCADE_SNAPSHOT, purpose='Apply the saved cascade configuration')
            run(CASCADE_UTILS, 'verify-transport', purpose='Verify transport after applying the configuration')
        except Exception as error:
            try:
                transport_start_services(services)
            except Exception as restore:
                raise RuntimeError('cascade transport migration failed and service restoration failed: ' + str(restore)) from error
            raise
        # The release executor restarts the previous dependents.
        return

    if present(MASQUE_LINK) or present(MASQUE_TARGET) or not present(MASQUE_CONF):
        return
    upgrade_standalone_masque(assets, state.get('services_before', {}))


def upgrade_standalone_masque(assets, previous_services):
    directory = assets + '/transport-masque'
    private_directory(directory)
    backup_path = directory + '/before.json'
    old = None
    if present(backup_path):
        old = json.loads(transport_file(backup_path))
        if tuple(row['path'] for row in old['files']) != MASQUE_BINARIES:
            raise RuntimeError('MASQUE migration resources changed between attempts')
        services = old['services']
    else:
        previous = previous_services.get(MASQUE_UNIT)
        services = [MASQUE_UNIT] if previous == 'active' or (
            previous is None and transport_service_active(MASQUE_UNIT)) else []

    try:
        owner = registry()['components'].get('masque', {})
        if owner.get('origin') != 'lazgate' or owner.get('phase') != 'installed':
            raise RuntimeError('cannot confirm ownership of the installed MASQUE server')
        stage = transport_stage_masque(directory)
        if not stage:
            transport_start_services(services)
            return
        if old is None:
            backup = {'services': services, 'files': []}
            for index, path in enumerate(MASQUE_BINARIES):
                atomic(directory + '/previous-' + str(index), transport_file(path))
                backup['files'].append(dict(path=path, mode=stat.S_IMODE(os.stat(path).st_mode)))
            atomic(backup_path, json.dumps(backup).encode())
            old = backup
        if transport_service_active(MASQUE_UNIT):
            run('systemctl', 'stop', MASQUE_UNIT, purpose='Stop MASQUE before migration')
        for source, destination in zip(stage, MASQUE_BINARIES):
            transport_atomic(destination, transport_file(source), 0o755)
        transport_start_services(services)
    except Exception as error:
        print('MASQUE migration failed; restoring previous configuration', flush=True)
        try:
            if old is not None:
                if transport_service_active(MASQUE_UNIT):
                    run('systemctl', 'stop', MASQUE_UNIT, purpose='Stop MASQUE before recovery')
                for index, row in enumerate(old['files']):
                    transport_atomic(row['path'], transport_file(directory + '/previous-' + str(index)), row['mode'])
            transport_start_services(services)
        except Exception as restore:
            raise RuntimeError('MASQUE migration failed and restoration failed: ' + str(restore)) from error
        print('Previous MASQUE configuration restored', flush=True)
        raise
