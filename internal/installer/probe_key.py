"""Run as the SSH login user. Grant one expiring key a fixed read-only command."""
import base64
import datetime
import fcntl
import json
import os
from pathlib import Path
import pwd
import re
import stat
import signal
import sys
import uuid


def update(action, record):
    account = pwd.getpwuid(os.geteuid())
    key = record['public']
    if not re.fullmatch(r'ssh-ed25519 [A-Za-z0-9+/]{68}', key):
        raise ValueError('invalid launcher key')
    blob = base64.b64decode(key.split()[1], validate=True)
    if len(blob) != 51 or blob[:19] != b'\x00\x00\x00\x0bssh-ed25519\x00\x00\x00\x20':
        raise ValueError('invalid launcher public key')
    attempt = str(uuid.UUID(record['id']))
    proof = record['challenge']
    if not re.fullmatch('[a-f0-9]{64}', proof):
        raise ValueError('invalid SSH challenge')
    expiry = datetime.datetime.fromtimestamp(record['deadline'], datetime.timezone.utc).strftime('%Y%m%d%H%M%SZ')
    line = f'restrict,expiry-time="{expiry}",command="echo {proof}" {key} ufw-check-{attempt}\n'.encode()
    home = Path(account.pw_dir)
    directory = home / '.ssh'
    if action == 'add':
        directory.mkdir(mode=0o700, exist_ok=True)
    elif not directory.exists():
        return
    info = directory.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != account.pw_uid or info.st_mode & 0o022:
        raise ValueError('unsafe SSH directory')
    path = directory / 'authorized_keys'
    try:
        fd = os.open(path, os.O_RDWR | os.O_NOFOLLOW | ((os.O_CREAT | os.O_APPEND) if action == 'add' else 0), 0o600)
    except FileNotFoundError:
        if action == 'remove':
            return
        raise
    with os.fdopen(fd, 'r+b', buffering=0) as f:
        info = os.fstat(fd)
        if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or info.st_uid != account.pw_uid or info.st_mode & 0o022 or info.st_size > 4*1024*1024:
            raise ValueError('unsafe SSH keys file')
        fcntl.flock(fd, fcntl.LOCK_EX)
        data = f.read()
        if action == 'add' and line not in data.splitlines(keepends=True):
            if data and not data.endswith(b'\n'):
                raise ValueError('SSH keys file lacks a final newline')
            f.write(line)
        elif action == 'remove':
            offset = 0
            for entry in data.splitlines(keepends=True):
                if entry == line:
                    # Invalidate just our grant. Do not rewrite or truncate any
                    # neighbouring administrator entries during cleanup.
                    if offset+len(entry)==len(data):
                        # A Linux write lease also excludes uncooperative
                        # writers while truncating a trailing installer entry.
                        signal.signal(signal.SIGIO, signal.SIG_IGN)
                        try:
                            fcntl.fcntl(fd, fcntl.F_SETLEASE, fcntl.F_WRLCK)
                        except OSError:
                            pass
                        else:
                            if os.pread(fd,len(entry)+1,offset)==entry:
                                f.truncate(offset)
                                break
                    if os.pread(fd,len(entry),offset)==entry:
                        os.pwrite(fd, b'#', offset)
                offset += len(entry)
        os.fsync(fd)


if __name__ == '__main__':
    update(sys.argv[1], json.load(sys.stdin))
