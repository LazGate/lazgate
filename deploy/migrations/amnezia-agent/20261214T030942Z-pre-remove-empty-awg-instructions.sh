# awg showconf and awg-quick save can emit empty instructions rejected by setconf.
python3 -I - <<'PY'
import os
import pathlib
import re
import secrets
import stat


def repair(path):
    directory = os.open('/', os.O_DIRECTORY)
    try:
        for part in path.parent.parts[1:]:
            child = os.open(part, os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=directory)
            os.close(directory)
            directory = child
        fd = os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
        with os.fdopen(fd, 'rb') as src:
            info = os.fstat(src.fileno())
            if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
                raise RuntimeError('Unsafe AmneziaWG configuration: ' + str(path))
            lines = src.readlines()
        interface = False
        keep = []
        for line in lines:
            if line.lstrip().startswith(b'['):
                interface = line.strip() == b'[Interface]'
            if not (interface and re.fullmatch(rb'\s*I[1-5]\s*=\s*', line)):
                keep.append(line)
        if len(keep) == len(lines):
            return
        tmp = '.awg-repair-' + secrets.token_hex(12)
        fd = os.open(tmp, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600, dir_fd=directory)
        try:
            with os.fdopen(fd, 'wb') as out:
                out.writelines(keep)
                out.flush()
                os.fchown(fd, info.st_uid, info.st_gid)
                os.fchmod(fd, stat.S_IMODE(info.st_mode) & 0o600)
                os.fsync(fd)
            current = os.stat(path.name, dir_fd=directory, follow_symlinks=False)
            if not os.path.samestat(info, current) or current.st_ctime_ns != info.st_ctime_ns:
                raise RuntimeError('AmneziaWG configuration changed during repair')
            os.replace(tmp, path.name, src_dir_fd=directory, dst_dir_fd=directory)
            os.fsync(directory)
            print('Removed', len(lines) - len(keep), 'empty AWG instructions from', path)
        finally:
            try:
                os.unlink(tmp, dir_fd=directory)
            except FileNotFoundError:
                pass
    finally:
        os.close(directory)


for name in ('/etc/amnezia/amneziawg/awg0.conf', '/var/lib/lazgate-amnezia-agent/awg/awg0.conf'):
    repair(pathlib.Path(name))
PY
