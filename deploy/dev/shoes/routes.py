"""Loopback-only checks against a managed server and an unmodified Go client."""
from contextlib import ExitStack
from pathlib import Path
import ipaddress
import json
import socket
import sys
import subprocess as sp
import tempfile
import time

assert Path('/run/shoes-disposable-fixture').is_file()
proxy = ('127.0.0.1', 28667)
port = 28668


def read(sock, n):
    body = bytearray()
    while len(body) < n:
        part = sock.recv(n - len(body))
        if not part:
            raise EOFError
        body.extend(part)
    return bytes(body)


def connect(target):
    try:
        ip = ipaddress.ip_address(target)
        destination = bytes([1 if ip.version == 4 else 4]) + ip.packed
    except ValueError:
        destination = bytes([3, len(target)]) + target.encode()
    with socket.create_connection(proxy, timeout=3) as client:
        client.sendall(b'\x05\x01\0')
        assert read(client, 2) == b'\x05\0'
        client.sendall(b'\x05\x01\0' + destination + port.to_bytes(2, 'big'))
        header = read(client, 4)
        if header[1]:
            return None
        read(client, 6 if header[-1] == 1 else 18)
        client.sendall(b'?')
        return read(client, 1)


def serve(listener, label):
    while True:
        peer, _ = listener.accept()
        with peer:
            peer.settimeout(3)
            if peer.recv(1) == b'?':
                peer.sendall(label)


if __name__ == '__main__':
    import threading
    with ExitStack() as cleanup:
        for host, label in [('192.0.2.41', b'A'), ('192.0.2.42', b'B'),
                            ('127.0.0.1', b'X'), ('::1', b'X'), ('2001:db8:1::1', b'V')]:
            family = socket.AF_INET6 if ':' in host else socket.AF_INET
            listener = socket.create_server((host, port), family=family)
            threading.Thread(target=serve, args=(listener, label), daemon=True).start()
        if Path('/run/test-geo').exists():
            for host in ('192.0.2.43','192.0.2.44'):
                listener = socket.create_server((host, port))
                threading.Thread(target=serve, args=(listener,b'X'), daemon=True).start()
        directory = Path(cleanup.enter_context(tempfile.TemporaryDirectory()))
        config = json.loads(Path('/var/tmp/go.yaml').read_bytes())
        config.update(lazy=False, socks5={'listen': '127.0.0.1:28667'})
        path = directory / 'routing.yaml'
        path.write_text(json.dumps(config))
        proc = sp.Popen(['/var/tmp/go-client', 'client', '-c', path, '--disable-update-check'],
                        stdout=sp.DEVNULL, stderr=sp.DEVNULL)
        cleanup.callback(proc.wait, timeout=5)
        cleanup.callback(proc.terminate)
        for _ in range(50):
            try:
                assert connect('192.0.2.41') == b'A'
                break
            except ConnectionRefusedError:
                time.sleep(.1)
        else:
            raise TimeoutError('Go client not ready')
        assert connect('192.0.2.42') == b'B'
        assert connect('multiple.example.org') in (b'A', b'B')
        if Path('/run/test-geo').exists():
            for host in ('192.0.2.43','192.0.2.44','geo.example.org','geo2.example.org'):
                try:
                    assert connect(host) is None, host
                except (EOFError, ConnectionResetError):
                    pass
                assert connect('192.0.2.41') == b'A'
            print('GeoIP country rules blocked both IPs and names before ACL allow')
            sys.exit(0)
        # Resolve through the VPN, then change only the disposable host's
        # native answer. Reconnect for each probe to exclude stream reuse.
        hosts = Path('/etc/hosts')
        initial = hosts.read_text()
        name = 'cached.example.org'
        assert name not in initial
        try:
            hosts.write_text(initial + f'\n192.0.2.41 {name}\n')
            assert connect(name) == b'A'
            start = time.monotonic()
            hosts.write_text(initial + f'\n192.0.2.42 {name}\n')
            assert socket.gethostbyname(name) == '192.0.2.42'
            for age, expected in [(1,b'A'), (55,b'A'), (62,b'B')]:
                time.sleep(max(0, start+age-time.monotonic()))
                assert connect(name) == expected, age
            print('Native resolver cache kept A at 1 and 55s, changed to B at 62s')
        finally:
            hosts.write_text(initial)
        for host in ['127.0.0.1', '::1', 'private.example.org', '2001:db8:1::1', 'missing.invalid']:
            try:
                assert connect(host) is None, host
            except (EOFError, ConnectionResetError):
                pass
            assert connect('192.0.2.41') == b'A'
        print('Direct IPv4, multi-answer DNS, internal IPv4/IPv6, IPv6-off and missing name OK')
