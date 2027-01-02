"""Loopback MASQUE targets and a long-lived TCP session through AmneziaWG."""
import os
from pathlib import Path
import socket
import sys
import threading
import time

assert Path('/run/shoes-disposable-fixture').is_file()


def echo(sock):
    while True:
        if sock.type == socket.SOCK_DGRAM:
            data, src = sock.recvfrom(65535)
            sock.sendto(data, src)
        else:
            conn, _ = sock.accept()
            with conn:
                conn.settimeout(8)
                while data := conn.recv(65535):
                    conn.sendall(data)


def serve():
    for ip in ('127.0.0.1', '10.77.0.1'):
        for proto in (socket.SOCK_STREAM, socket.SOCK_DGRAM):
            sock = socket.socket(socket.AF_INET, proto)
            sock.bind((ip, 51829))
            if proto == socket.SOCK_STREAM:
                sock.listen()
            threading.Thread(target=echo, args=(sock,), daemon=True).start()
    threading.Event().wait()


def peer():
    with socket.create_connection(('10.77.0.1', 51829), timeout=6) as tcp, socket.socket(
        socket.AF_INET, socket.SOCK_DGRAM
    ) as udp:
        assert tcp.getsockname()[0] == '10.77.0.2'
        udp.settimeout(6)
        udp.connect(('10.77.0.1', 51829))
        count = 0
        while True:
            payload = os.urandom(256)
            tcp.sendall(payload)
            assert tcp.recv(len(payload), socket.MSG_WAITALL) == payload
            udp.send(payload)
            assert udp.recv(512) == payload
            count += 1
            Path('/run/awg-count.tmp').write_text(str(count))
            Path('/run/awg-count.tmp').replace('/run/awg-count')
            time.sleep(.2)


if sys.argv[1] == 'serve':
    serve()
elif sys.argv[1] == 'peer':
    peer()
else:
    raise ValueError('unknown fixture mode')
