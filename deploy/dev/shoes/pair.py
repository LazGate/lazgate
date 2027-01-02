"""Verify direct and tunnel destinations using distinct echoes on each host."""
from pathlib import Path
import contextlib
import json
import socket
import subprocess as sp
import sys
import tempfile
import threading
import time

assert Path('/run/shoes-disposable-fixture').exists()
PORT = 28452
PROXY = ('127.0.0.1', 28453)
DIRECT = '192.0.2.41'
TUNNEL = '192.0.2.42'


def read(s, n):
    result = bytearray()
    while len(result) < n:
        part = s.recv(n - len(result))
        if not part:
            raise EOFError
        result.extend(part)
    return bytes(result)


def observe_destination(sock, label):
    expected = b'entr' if sock.getsockname()[0] == DIRECT else b'exit'
    if label != expected:
        # A misrouted datagram still counts if the reply is lost.
        Path('/run/wrong-destination').touch()


def serve(sock, label):
    while True:
        if sock.type == socket.SOCK_STREAM:
            conn, _ = sock.accept()
            with conn:
                conn.settimeout(4)
                if conn.recv(1) == b'?':
                    observe_destination(sock, label)
                    with contextlib.suppress(OSError):
                        conn.sendall(label)
        else:
            body, remote = sock.recvfrom(1024)
            if body == b'?':
                observe_destination(sock, label)
                sock.sendto(label, remote)


def serve_all(label):
    for host in [DIRECT, TUNNEL]:
        for protocol in [socket.SOCK_STREAM, socket.SOCK_DGRAM]:
            s = socket.socket(type=protocol)
            s.bind((host, PORT))
            if protocol == socket.SOCK_STREAM:
                s.listen()
            threading.Thread(target=serve, args=(s, label), daemon=True).start()
    threading.Event().wait()


def probe(host, udp=False):
    with socket.create_connection(PROXY, timeout=4) as conn:
        conn.sendall(b'\x05\x01\0')
        assert read(conn, 2) == b'\x05\0'
        target = b'\x01' + socket.inet_aton(host) + PORT.to_bytes(2, 'big')
        conn.sendall(b'\x05\x03\0\x01' + bytes(6) if udp else b'\x05\x01\0' + target)
        head = read(conn, 4)
        if head[1]:
            return None
        read(conn, 4 if head[-1] == 1 else 16)
        port = int.from_bytes(read(conn, 2), 'big')
        if not udp:
            conn.sendall(b'?')
            return read(conn, 4)
        with socket.socket(type=socket.SOCK_DGRAM) as datagram:
            datagram.settimeout(3)
            header = bytes(3) + target
            datagram.sendto(header + b'?', (PROXY[0], port))
            reply = datagram.recv(1024)
            assert reply.startswith(header)
            return reply[len(header):]


def monitor():
    # Keep one stock client alive across both dependent restarts.
    root = Path('/run/pair-check')
    deadline = time.monotonic() + 240
    attempts = 0
    while time.monotonic() < deadline:
        stage = (root / 'stage').read_text().strip()
        if stage == 'finish':
            return
        complete = True
        for udp in (False, True):
            for target, label in ((DIRECT, b'entr'), (TUNNEL, b'exit')):
                attempts += 1
                try:
                    data = probe(target, udp)
                except (OSError, EOFError):
                    data = None
                if data is None:
                    complete = False
                else:
                    assert data == label
        if stage and complete:
            (root / stage).touch()
        (root / 'attempts').write_text(str(attempts))
        time.sleep(.15)
    raise TimeoutError('dependent change did not finish')


def check(online):
    with tempfile.TemporaryDirectory() as work, contextlib.ExitStack() as stack:
        cfg = json.loads(Path('/var/tmp/go.yaml').read_bytes())
        cfg.update(lazy=False, socks5={'listen': '%s:%d' % PROXY})
        path = Path(work) / 'client.yaml'
        path.write_text(json.dumps(cfg))
        child = sp.Popen(['/var/tmp/go-client','client','-c',path,'--disable-update-check'],
                         stdout=sp.DEVNULL,stderr=sp.DEVNULL)
        stack.callback(child.wait, timeout=5)
        stack.callback(child.terminate)
        for _ in range(60):
            try:
                with socket.create_connection(PROXY, timeout=1):
                    break
            except ConnectionRefusedError:
                time.sleep(.1)
        if sys.argv[1] == 'monitor':
            monitor()
            return
        for udp in [False, True]:
            assert probe(DIRECT, udp) == b'entr'
            if online:
                assert probe(TUNNEL, udp) == b'exit'
            else:
                try:
                    response = probe(TUNNEL, udp)
                except (TimeoutError, EOFError, ConnectionResetError):
                    response = None
                assert response is None, response
            assert probe(DIRECT, udp) == b'entr'


if sys.argv[1] == 'serve':
    serve_all(sys.argv[2].encode()[:4])
else:
    check(sys.argv[1] == 'online')
