#!/usr/bin/env python3
"""Publish an owned installation skeleton without exposing a partial root."""
import ctypes
import json
import os
from pathlib import Path
import stat
import sys
import uuid

from runner import atomic, private_file


def rename_noreplace(source, target):
    libc = ctypes.CDLL(None, use_errno=True)
    if sys.platform == 'linux':
        result = libc.renameat2(-100, os.fsencode(source), -100, os.fsencode(target), 1)
    elif sys.platform == 'darwin':
        # The isolated filesystem tests also run on developer Macs.
        result = libc.renamex_np(os.fsencode(source), os.fsencode(target), 4)
    else:
        raise OSError('Atomic no-replace rename is unsupported')
    if result != 0:
        error = ctypes.get_errno()
        raise OSError(error, os.strerror(error), str(target))


def owned_directory(path):
    s = path.lstat()
    if not stat.S_ISDIR(s.st_mode) or s.st_uid != os.geteuid() or s.st_mode & 0o022:
        raise ValueError('Unsafe reservation directory: ' + str(path))
    return s


def sync_dir(path):
    fd = os.open(path, os.O_RDONLY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def reserve(state, root):
    private_file(state / 'state.json')
    operation = str(uuid.UUID(json.loads((state / 'state.json').read_text())['id']))
    stage = root.parent / ('.lazgate-reserve-' + operation)
    record = state / 'reservation.json'
    if root.exists() or root.is_symlink():
        if not record.exists():
            raise ValueError('Installation root belongs to another operation')
        private_file(record)
        previous = json.loads(record.read_text())
        s = owned_directory(root)
        if previous != dict(operation=operation, device=s.st_dev, inode=s.st_ino):
            raise ValueError('Installation root belongs to another operation')
        if (root / '.lazgate-installation').read_text() != 'native-v1\n':
            raise ValueError('Invalid installation marker')
        return
    stage.mkdir(mode=0o700, exist_ok=True)
    s = owned_directory(stage)
    # A crash before publication may leave an empty or partially prepared skeleton.
    if set(p.name for p in stage.iterdir()) - {'caddy-sites', '.lazgate-installation'}:
        raise ValueError('Unexpected files in reservation directory')
    sites = stage / 'caddy-sites'
    sites.mkdir(mode=0o755, exist_ok=True)
    owned_directory(sites)
    if any(sites.iterdir()):
        raise ValueError('Unexpected files in reserved sites directory')
    marker = stage / '.lazgate-installation'
    if marker.exists() or marker.is_symlink():
        private_file(marker)
        if not 'native-v1\n'.startswith(marker.read_text()):
            raise ValueError('Invalid reservation marker')
    # A partial marker can be reconstructed only in this unpublished, owned skeleton.
    fd = os.open(marker, os.O_WRONLY | os.O_CREAT | os.O_TRUNC | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd, 'w') as f:
        f.write('native-v1\n')
        f.flush()
        os.fsync(f.fileno())
    sites.chmod(0o755)
    atomic(record, dict(operation=operation, device=s.st_dev, inode=s.st_ino))
    stage.chmod(0o755)
    sync_dir(sites)
    sync_dir(stage)
    rename_noreplace(stage, root)
    sync_dir(root.parent)


if __name__ == '__main__':
    os.umask(0o077)
    try:
        reserve(Path(sys.argv[1]), Path(sys.argv[2]))
    except (ValueError, OSError, KeyError) as error:
        print(str(error), file=sys.stderr)
        sys.exit(1)
