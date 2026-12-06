# A release can prune older watchdog procedures after confirmation. A pending
# watchdog must finish before replacing the registered procedure version.
python3 - <<'PY'
import json
import os
import pathlib
import re
import stat

directory = pathlib.Path('/var/lib/lazgate/ufw')
for path in (*reversed(directory.parents), directory):
    if path.is_symlink():
        raise SystemExit('UFW provenance directory has a symlink ancestor')
if not directory.exists():
    raise SystemExit(0)

info = directory.stat()
if not stat.S_ISDIR(info.st_mode) or info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o700:
    raise SystemExit('UFW provenance directory is unsafe')

for path in sorted(directory.iterdir()):
    if not re.fullmatch(r'[0-9a-f-]{36}-[46](?:-[1-9][0-9]{0,4}(?:-tcp|-(?:route|bind)-[0-9a-f]{64})?)?\.json', path.name):
        raise SystemExit('Unrecognized UFW provenance entry: ' + path.name)
    with os.fdopen(os.open(path, os.O_RDONLY | os.O_NOFOLLOW)) as source:
        info = os.fstat(source.fileno())
        if not stat.S_ISREG(info.st_mode) or info.st_uid != 0 or stat.S_IMODE(info.st_mode) != 0o600:
            raise SystemExit('Unsafe UFW provenance entry: ' + path.name)
        record = json.load(source)
    if record.get('phase') != 'confirmed':
        raise SystemExit('Unfinished UFW change must be reconciled before updating AmneziaWG: ' + path.name)
PY
