"""Accelerate one renewal inside the isolated Pebble fixture only."""
import contextlib
import hashlib
import json
from pathlib import Path
import socket
import ssl
import subprocess as sp
import tempfile
import time

assert Path('/run/shoes-disposable-fixture').is_file()
state = Path('/var/lib/shoes/acme/fixture/test.example.org/state.json')
host = 'test.example.org'
authority = '/etc/shoes/root.pem'
binary = '/var/tmp/go-client'


def certificate():
    tls = ssl.create_default_context(cafile=authority)
    with socket.create_connection(('127.0.0.1', 443), timeout=3) as raw:
        with tls.wrap_socket(raw, server_hostname=host) as stream:
            return hashlib.sha256(stream.getpeercert(binary_form=True)).hexdigest()


def connections():
    raw = sp.check_output(['curl', '--max-time', '3', '--unix-socket',
                           '/run/shoes/management.sock', '-fsS', 'http://localhost/stats'])
    return sum(u['connections'] for u in json.loads(raw)['users'])


def pid():
    return sp.check_output(['systemctl', 'show', '-p', 'MainPID', '--value', 'shoes'])



def receive(sock, size):
    data = bytearray()
    while len(data) < size:
        chunk = sock.recv(size - len(data))
        if not chunk:
            raise EOFError('existing stream closed during renewal')
        data.extend(chunk)
    return bytes(data)


def open_stream(stack):
    # This address lives only inside the disposable network namespace.
    address = '192.0.2.45'
    sp.run(['ip','addr','add',address+'/32','dev','lo'], check=True)
    stack.callback(sp.run, ['ip','addr','del',address+'/32','dev','lo'], check=True)
    listener = stack.enter_context(socket.create_server((address,0)))
    listener.settimeout(4)
    tunnel = stack.enter_context(socket.create_connection(('127.0.0.1',28463),timeout=4))
    tunnel.sendall(bytes([5,1,0]))
    assert receive(tunnel,2) == bytes([5,0])
    tunnel.sendall(bytes([5,1,0,1])+socket.inet_aton(address)+listener.getsockname()[1].to_bytes(2,'big'))
    head = receive(tunnel,4)
    assert head[:3] == bytes([5,0,0]) and head[3] in (1,4)
    receive(tunnel,6 if head[3]==1 else 18)
    tunnel.sendall(b'!')
    peer = stack.enter_context(listener.accept()[0])
    peer.settimeout(4)
    assert receive(peer,1) == b'!'
    def exchange(seq):
        payload = seq.to_bytes(8,'big')
        tunnel.sendall(payload)
        assert receive(peer,8) == payload
        peer.sendall(payload)
        assert receive(tunnel,8) == payload
    return exchange


original = certificate()
sp.run(['systemctl', 'stop', 'shoes'], check=True)
data = json.loads(state.read_bytes())
assert data['directory_url'] == 'https://ca.example.org:14000/dir'
data['ari_renew_at'] = int(time.time()) + 12
data['ari_retry_at'] = data['ari_renew_at'] + 120
state.write_text(json.dumps(data))
sp.run(['systemctl', 'start', 'shoes'], check=True)
sp.run(['curl', '--retry', '6', '--retry-all-errors', '--retry-delay', '1',
        '--unix-socket', '/run/shoes/management.sock', '-fsS', 'http://localhost/health'], check=True)
running = pid()
assert running.strip() != b'0' and certificate() == original
with tempfile.TemporaryDirectory() as root, contextlib.ExitStack() as stack:
    config = json.loads(Path('/var/tmp/go.yaml').read_bytes())
    config.update(lazy=False, socks5={'listen': '127.0.0.1:28463'})
    config['tls'].update(ca=authority, pinSHA256=original)
    path = Path(root) / 'client.yaml'
    path.write_text(json.dumps(config))
    client = sp.Popen([binary, 'client', '-c', path, '--disable-update-check'],
                      stdout=sp.DEVNULL, stderr=sp.DEVNULL)
    try:
        until = time.monotonic() + 6
        while connections() != 1:
            assert client.poll() is None and time.monotonic() < until
            time.sleep(.2)
        exchange = open_stream(stack)
        exchange(0)
        until = time.monotonic() + 60
        probes = 0
        while True:
            new = certificate()
            probes += 1
            exchange(probes)
            assert client.poll() is None and connections() == 1
            if new != original:
                break
            assert time.monotonic() < until
            time.sleep(.25)
        assert running == pid()
        config['tls']['pinSHA256'] = new
        del config['socks5']
        path.write_text(json.dumps(config))
        sp.run([binary, 'speedtest', '-c', path, '--disable-update-check', '--data-size', '131072'],
               check=True, timeout=15)
        assert client.poll() is None and running == pid()
        exchange(probes + 1)
        print('Uninterrupted TCP exchanges across renewal', probes + 2)
        print('Renewal OK, stable PID, old Go connection retained, new pin accepted, TLS probes', probes)
    finally:
        client.terminate()
        client.wait(timeout=5)
