"""Verify direct proxy OUTPUT paths in the running service's network and cgroup."""
import concurrent.futures
import json
import os
from pathlib import Path
import socket
import ssl
import subprocess
import sys


def exchange(check):
    kind, family = check.split('/')
    address = '1.1.1.1' if family == '4' else '2606:4700:4700::1111'
    af = socket.AF_INET if family == '4' else socket.AF_INET6
    transport = socket.SOCK_STREAM if kind == 'tcp' else socket.SOCK_DGRAM
    with socket.socket(af, transport) as sock:
        sock.settimeout(4)
        sock.connect((address, 443 if kind == 'tcp' else 53))
        if kind == 'tcp':
            with ssl.create_default_context().wrap_socket(sock, server_hostname=address) as tls:
                tls.sendall(b'HEAD / HTTP/1.0\r\nHost: one.one.one.one\r\n\r\n')
                if not tls.makefile('rb').readline(128).startswith(b'HTTP/'):
                    raise ValueError('missing HTTPS response')
        else:
            nonce = os.urandom(2)
            query = nonce + bytes.fromhex('01000001000000000000076578616d706c6503636f6d0000010001')
            sock.sendall(query)
            reply = sock.recv(4096)
            if len(reply) < 12 or reply[:2] != nonce or not reply[2] & 128:
                raise ValueError('missing DNS response')


def verify(pid, checks):
    proc = Path('/proc') / str(pid)
    if os.stat('/proc/self/ns/net').st_ino != os.stat(proc/'ns/net').st_ino:
        raise RuntimeError('wrong service network namespace')
    cgroup = (proc/'cgroup').read_text()
    if cgroup != Path('/proc/self/cgroup').read_text():
        unified = next(line[3:] for line in cgroup.splitlines() if line.startswith('0::/'))
        (Path('/sys/fs/cgroup') / unified.lstrip('/') / 'cgroup.procs').write_text(str(os.getpid()))
        if cgroup != Path('/proc/self/cgroup').read_text():
            raise RuntimeError('wrong service cgroup')
    status = dict(line.split(':', 1) for line in (proc/'status').read_text().splitlines() if ':' in line)
    os.setgroups([int(g) for g in status['Groups'].split()])
    os.setgid(int(status['Gid'].split()[1]))
    os.setuid(int(status['Uid'].split()[1]))
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        jobs = {k: pool.submit(exchange, k) for k in checks}
        failed = [k for k, task in jobs.items() if task.exception() is not None]
    if failed:
        raise SystemExit('Proxy egress exchange failed: ' + ', '.join(failed))


verify(int(sys.argv[1]), json.loads(sys.argv[2]))
