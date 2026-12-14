# requires: amnezia-agent/20261214T030942Z-pre-remove-empty-awg-instructions.sh
# Bash patsub_replacement replaced each & with "[Interface]\n" during save.
python3 -I - <<'PY'
import ipaddress
import os
import pathlib
import re
import secrets
import stat
import subprocess

path = pathlib.Path('/etc/amnezia/amneziawg/awg0.conf')
prefix = b'PostUp = for d in /proc/sys/net/ipv6/conf/*; do case "$d" in */all|*/default|*/lo) continue;; esac; if [ "$(cat "$d/accept_ra")" = 1 ] '
tail = b' [ "$(cat "$d/forwarding")" = 0 ]; then printf 2 > "$d/accept_ra"; fi; done; sysctl -w net.ipv6.conf.all.forwarding=1 >/dev/null; sysctl -w net.ipv6.conf.awg0.accept_ra=0 >/dev/null'
broken = prefix + b'[Interface]\n'


def lost_hooks(data):
    # Repeated saves can drop both the rest of PostUp and all of PostDown.
    # Only recover the managed UFW layout with independently verified NAT.
    if b'PostDown' in data or not re.search(rb'^Status: active$', subprocess.check_output(
            ['ufw', 'status'], env=dict(os.environ, LC_ALL='C')), re.M):
        raise SystemExit('Cannot infer AmneziaWG hooks outside the managed UFW layout')
    addresses = re.findall(rb'^Address = ([0-9a-fA-F.:/]+)$', data, re.M)
    pools = [ipaddress.ip_interface(a.decode()).network for a in addresses]
    if sorted(p.version for p in pools) != [4, 6]:
        raise SystemExit('Cannot identify both AmneziaWG address pools')
    up, down = [], []
    for pool in sorted(pools, key=lambda n: n.version):
        cmd = ['iptables' if pool.version == 4 else 'ip6tables', '-w', '5', '-t', 'nat']
        rule = ['POSTROUTING', '-s', str(pool), '!', '-o', 'awg0', '-m', 'comment',
                '--comment', 'lazgate-awg', '-j', 'MASQUERADE']
        check = cmd + ['-C'] + rule
        subprocess.run(check, check=True, stdout=subprocess.DEVNULL)
        up.append(' '.join(check) + ' 2>/dev/null || ' + ' '.join(cmd + ['-I'] + rule))
        down.append(' '.join(cmd + ['-D'] + rule))
    geo = path.with_suffix('.conf.geoip.json')
    if geo.is_symlink():
        raise SystemExit('Unexpected AmneziaWG firewall snapshot link')
    if geo.is_file():
        up.append('/usr/local/bin/lazgate-amnezia-agent --restore-firewall ' + str(geo) + ' --firewall-interface awg0')
    return prefix + b'&&' + tail + b'; ' + '; '.join(up).encode() + b'\nPostDown = ' + '; '.join(down).encode() + b'\n'


def repair(data):
    if broken not in data:
        return data
    start, rest = data.split(broken, 1)
    if start.count(b'[Interface]') != 1 or b'PostUp =' in start or b'PostUp =' in rest:
        raise SystemExit('Ambiguous AmneziaWG PostUp')
    if rest.startswith(b'[Interface]\n' + tail) and b'\nPostDown = ' in rest:
        result = start + prefix + b'&&' + rest[len(b'[Interface]\n'):]
    elif rest.startswith((b'ListenPort = ', b'PrivateKey = ')):
        result = start + lost_hooks(data) + rest
    else:
        raise SystemExit('Unrecognized damaged AmneziaWG hooks')
    if result.count(b'[Interface]') != 1:
        raise SystemExit('Unexpected extra interface section')
    for key in (b'PostUp', b'PostDown'):
        hooks = re.findall(rb'^' + key + rb' = (.+)$', result, re.M)
        if len(hooks) != 1 or subprocess.run(['/bin/bash', '-n'], input=hooks[0], stderr=subprocess.DEVNULL).returncode:
            raise SystemExit('Invalid repaired AmneziaWG hook: ' + key.decode())
    return result


directory = os.open('/', os.O_DIRECTORY)
for part in path.parent.parts[1:]:
    child = os.open(part, os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=directory)
    os.close(directory)
    directory = child
with os.fdopen(os.open(path.name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory), 'rb') as src:
    info = os.fstat(src.fileno())
    if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1:
        raise SystemExit('Unsafe AmneziaWG boot configuration')
    data = src.read()
fixed = repair(data)
if fixed != data:
    tmp = '.awg-hooks-' + secrets.token_hex(12)
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600, dir_fd=directory)
    try:
        with os.fdopen(fd, 'wb') as out:
            out.write(fixed)
            out.flush()
            os.fchown(fd, info.st_uid, info.st_gid)
            os.fchmod(fd, stat.S_IMODE(info.st_mode) & 0o600)
            os.fsync(fd)
        current = os.stat(path.name, dir_fd=directory, follow_symlinks=False)
        if not os.path.samestat(info, current) or current.st_ctime_ns != info.st_ctime_ns:
            raise SystemExit('AmneziaWG boot configuration changed during repair')
        os.replace(tmp, path.name, src_dir_fd=directory, dst_dir_fd=directory)
        os.fsync(directory)
        print('Repaired AmneziaWG boot hooks')
    finally:
        try:
            os.unlink(tmp, dir_fd=directory)
        except FileNotFoundError:
            pass
PY
