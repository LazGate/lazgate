"""Operation markers. Caller holds the common LazGate host lock throughout use."""
import json
import hashlib
import os
import pathlib
import re
import stat
import tempfile
import time
import uuid

ROOT = '/var/lib/lazgate/operations'


def safe(path, directory=False):
    for parent in reversed(pathlib.Path(path).parents):
        if parent.is_symlink():
            raise RuntimeError('Unsafe operation marker ancestor')
    if os.path.islink(path):
        raise RuntimeError('Unsafe operation marker path')
    if os.path.exists(path):
        info = os.stat(path)
        if info.st_uid != os.geteuid() or info.st_mode & 0o077:
            raise RuntimeError('Unsafe operation marker permissions')
        if directory != stat.S_ISDIR(info.st_mode):
            raise RuntimeError('Invalid operation marker type')
        if not directory and not stat.S_ISREG(info.st_mode):
            raise RuntimeError('Invalid operation marker type')


def sync_directory(directory=None):
    fd = os.open(directory or ROOT, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def generation(kind):
    entries = []
    for path in sorted(pathlib.Path(ROOT).glob(kind + '*')):
        if path.name != kind and not path.name.startswith(kind + '_finished_'):
            continue
        safe(str(path))
        entries.append((path.name, path.read_text()))
    return hashlib.sha256(json.dumps(entries).encode()).hexdigest()


CLEANUP_ROOT = '/var/lib/lazgate-cleanup'

def completed_cleanup(kind, identity):
    if kind not in ('vpn.cleanup', 'hysteria2.uninstall'):
        return False
    safe(CLEANUP_ROOT, directory=True)
    if not os.path.isdir(CLEANUP_ROOT):
        return False
    for directory in pathlib.Path(CLEANUP_ROOT).iterdir():
        if not re.fullmatch(r'[a-f0-9-]{36}', directory.name):
            continue
        safe(str(directory), directory=True)
        result = directory / 'result.json'
        safe(str(result))
        if not result.exists():
            continue
        value = json.loads(result.read_text())
        if value.get('state') == 'success' and value.get('operation_id') == identity and value.get('operation_kind') == kind:
            return True
    return False


def marker(action, kind, identity, previous=None, expected=None):
    previous = previous or None
    if not re.fullmatch(r'[a-z][a-z0-9]*(?:\.[a-z][a-z0-9_]*)+', kind):
        raise RuntimeError('Invalid operation kind')
    identity = str(uuid.UUID(identity))
    if kind.startswith('release.'):
        blocker = str(pathlib.Path(ROOT).parent / 'update-block.json')
        if os.path.lexists(blocker):
            safe(blocker)
            if json.loads(pathlib.Path(blocker).read_text())['operation_id'] != identity:
                raise RuntimeError('Cannot continue: another release owns the VPS')
    safe(ROOT, directory=True)
    active = ROOT + '/' + kind
    safe(active)
    if action not in ('claim', 'check', 'finish', 'remove', 'retire', 'replace', 'inspect', 'probe'):
        raise RuntimeError('Invalid marker action')
    if action == 'inspect':
        print(generation(kind))
        return
    if action == 'probe':
        if not os.path.exists(active):
            if completed_cleanup(kind, identity):
                return
            print('LAZGATE_MARKER_ABSENT')
            return
        owner = str(uuid.UUID(pathlib.Path(active).read_text().strip()))
        if owner != identity:
            print('LAZGATE_MARKER_DIFFERENT')
            return
        action = 'check'
    if action == 'check' and not os.path.exists(active) and completed_cleanup(kind, identity):
        return  # Only replay the durable result, never authorize new cleanup.
    if not os.path.isdir(ROOT):
        if action == 'retire':
            return
        if action not in ('claim', 'replace'):
            raise RuntimeError('Cannot continue: VPS operation marker is missing')
        os.makedirs(ROOT, mode=0o700, exist_ok=True)
    value = pathlib.Path(active).read_text().strip() if os.path.exists(active) else None
    if action == 'retire' and value is None:
        return
    if action in ('claim', 'replace'):
        # Redelivery of an old start must never recreate a finished operation.
        for path in pathlib.Path(ROOT).glob(kind + '_finished_*'):
            safe(str(path))
            if path.read_text().strip() == identity:
                raise RuntimeError('Operation already finished on VPS')
        if value == identity:
            return
        if expected is not None and generation(kind) != expected:
            raise RuntimeError('Cannot continue: VPS operation changed since admission')
        if value is not None and (previous is None or value != str(uuid.UUID(previous))):
            raise RuntimeError('VPS belongs to another operation; explicit transfer required')
        # A transfer is compare-and-swap. Its caller must first reconcile the old executor.
        if previous is not None and value != str(uuid.UUID(previous)) and not (action == 'replace' and value is None):
            raise RuntimeError('VPS operation changed before transfer')
        fd, pending = tempfile.mkstemp(prefix='.pending-', dir=ROOT)
        try:
            with os.fdopen(fd, 'w') as stream:
                stream.write(identity + '\n')
                stream.flush()
                os.fsync(stream.fileno())
            os.replace(pending, active)
            sync_directory()
        finally:
            if os.path.exists(pending):
                os.unlink(pending)
        return
    if value != identity:
        if action == 'finish':
            for path in pathlib.Path(ROOT).glob(kind + '_finished_*'):
                safe(str(path))
                if path.read_text().strip() == identity:
                    return  # Lost finish acknowledgement.
        raise RuntimeError('Cannot continue: VPS operation marker is missing' if value is None
                           else 'Cannot continue: VPS operation ID differs')
    if action == 'finish':
        if kind.endswith('.reinstall'):
            intents = pathlib.Path(ROOT).parent / 'reinstall'
            for path in intents.glob('*.json'):
                safe(str(path))
                if json.loads(path.read_text()).get('operation_id') == identity:
                    path.unlink()
            if intents.is_dir():
                sync_directory(str(intents))
        destination = active + '_finished_' + str(time.time_ns())
        # Under the host lock; never overwrite another archived marker.
        while os.path.lexists(destination):
            destination = active + '_finished_' + str(time.time_ns())
        os.rename(active, destination)
        sync_directory()
    elif action in ('remove', 'retire', 'replace', 'inspect', 'probe'):
        os.unlink(active)
        sync_directory()


if __name__ == '__main__':
    import sys
    marker(*sys.argv[1:])
