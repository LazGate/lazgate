#!/bin/bash
set -euo pipefail
# Only replace the managed old authorization endpoint; preserve custom ports.
python3 - <<'PY'
import os, pathlib, stat, tempfile, re
for name in ('/etc/lazgate-masque-agent/config.yaml', '/etc/masque/masque.toml'):
    path = pathlib.Path(name)
    for parent in (path, *path.parents):
        if parent.is_symlink():
            raise RuntimeError('unsafe MASQUE configuration path')
    if not path.exists():
        continue
    info = path.stat()
    if not stat.S_ISREG(info.st_mode) or info.st_uid != 0:
        raise RuntimeError('untrusted MASQUE configuration')
    old = path.read_bytes()
    if path.suffix == '.yaml':
        new = re.sub(rb'(?m)^(\s*auth_listen:\s*[\"\']?)127\.0\.0\.1:28263([\"\']?\s*(?:#.*)?)$', rb'\g<1>127.0.0.1:28266\2', old)
    else:
        new = old.replace(b'http://127.0.0.1:28263/authorize', b'http://127.0.0.1:28266/authorize')
    if old == new:
        continue
    fd, pending = tempfile.mkstemp(prefix='.authorization-', dir=path.parent)
    try:
        with os.fdopen(fd, 'wb') as stream:
            os.fchmod(stream.fileno(), stat.S_IMODE(info.st_mode))
            os.fchown(stream.fileno(), info.st_uid, info.st_gid)
            stream.write(new)
            stream.flush()
            os.fsync(stream.fileno())
        os.replace(pending, path)
        fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
        try: os.fsync(fd)
        finally: os.close(fd)
    finally:
        if os.path.exists(pending): os.unlink(pending)
PY
