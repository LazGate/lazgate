"""Opt-in Linux TUN/HY2 test. Own containers/network are always removed.
Invoked by TestSingBoxNetwork with generated config and temporary test credentials.
Requires Docker, openssl, and the two images pinned below.
"""
import json
import os
import pathlib
import subprocess
import sys
import time
import uuid

root = pathlib.Path(sys.argv[1]).resolve()
source = pathlib.Path(__file__).resolve().parent
prefix = 'lazgate-hy2-' + uuid.uuid4().hex[:10]
containers = []
image = 'ghcr.io/sagernet/sing-box:v1.12.0'
python_image = 'python:3.13-alpine'

def run(*args, **kwargs):
    result = subprocess.run(args, capture_output=True, text=True, **kwargs)
    if result.returncode:
        raise RuntimeError(result.stderr or result.stdout)
    return result.stdout.strip()

def container(name, address, image_name, *args, extra=()):
    name = prefix + '-' + name
    run('docker', 'run', '-d', '--name', name, '--network', prefix, '--ip', address,
        '-v', str(root) + ':/work', '-v', str(source) + ':/scripts:ro', *extra, image_name, *args)
    containers.append(name)
    return name

try:
    run('docker', 'network', 'create', '--subnet', '198.19.0.0/24', prefix)
    run('openssl', 'req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1',
        '-keyout', str(root/'key.pem'), '-out', str(root/'cert.pem'),
        '-subj', '/CN=hy2.test', '-addext', 'subjectAltName=IP:198.19.0.2,DNS:hy2.test')
    c = json.loads((root/'client.json').read_text())
    original_dns = json.loads(json.dumps(c['dns']))
    vpn = c['outbounds'][0]
    vpn['server'] = '198.19.0.2'
    vpn['server_port'] = 443
    vpn['tls']['server_name'] = 'hy2.test'
    vpn['tls']['certificate_path'] = '/work/cert.pem'
    # Substitute deterministic local DNS for external DoH only in this fixture.
    for dns in c['dns']['servers']:
        dns['type'] = 'udp'
        dns['server'] = '198.19.0.3'
        dns.pop('tls', None)
        dns.pop('path', None)
    c['log'] = {'level': 'debug'}
    (root/'client.json').write_text(json.dumps(c))
    inbound = {'type': 'hysteria2', 'listen': '0.0.0.0', 'listen_port': 443,
               'users': [{'password': vpn['password']}],
               'tls': {'enabled': True, 'certificate_path': '/work/cert.pem', 'key_path': '/work/key.pem'}}
    if 'obfs' in vpn:
        inbound['obfs'] = vpn['obfs']
    (root/'server.json').write_text(json.dumps({'inbounds': [inbound], 'outbounds': [{'type': 'direct'}]}))
    server = container('server', '198.19.0.2', image, 'run', '-c', '/work/server.json')
    for suffix in [3, 5, 6]:
        container('target'+str(suffix), '198.19.0.'+str(suffix), python_image, 'python', '/scripts/target.py')
    # Run the unchanged TUN inbound in a separate network namespace.
    client = container('client', '198.19.0.4', image, 'run', '-c', '/work/client.json',
                       extra=('--cap-add', 'NET_ADMIN', '--device', '/dev/net/tun'))
    time.sleep(2)
    # Docker's connected bridge route bypasses policy routing by design. Give
    # this isolated namespace a gateway-only underlay, like a real VPN host.
    run('docker','exec',client,'ip','route','del','198.19.0.0/24','dev','eth0')
    run('docker','exec',client,'ip','route','add','198.19.0.1/32','dev','eth0')
    run('docker','exec',client,'ip','route','add','198.19.0.2/32','dev','eth0')
    probe = r'''
import socket, sys
kind, destination, expected = sys.argv[1:]
try:
    if kind == 'udp':
        sock=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);sock.settimeout(3)
        sock.sendto(b'probe',(destination,9090));value=sock.recv(4096).decode().split(':')[0]
    else:
        sock=socket.create_connection(('198.19.0.5',8080),3);sock.settimeout(3)
        sock.sendall(('GET / HTTP/1.1\r\nHost: '+destination+'\r\nConnection: close\r\n\r\n').encode())
        data=b''
        while True:
            part=sock.recv(4096)
            if not part:break
            data+=part
        value=data.split(b'\r\n\r\n',1)[1].decode()
except (OSError,IndexError):
    value='blocked'
assert value==expected,(kind,destination,value,expected)
print(kind,destination,value)
'''
    # Sharing the client's namespace makes requests traverse its actual TUN.
    for kind, destination, expected in [
        ('tcp','vpn.test','198.19.0.2'), ('tcp','direct.test','198.19.0.4'),
        ('tcp','child.direct.test','198.19.0.4'), ('tcp','blocked.test','blocked'),
        ('tcp','exact.test','198.19.0.2'), ('tcp','child.exact.test','blocked'),
        ('udp','198.19.0.5','198.19.0.2'), ('udp','198.19.0.3','198.19.0.4'),
        ('udp','198.19.0.6','blocked'),
    ]:
        print(run('docker','run','--rm','--network','container:'+client,python_image,
                  'python','-c',probe,kind,destination,expected),flush=True)
    # A wrong server name must fail despite trusting the test certificate.
    run('docker','rm','-f',client)
    c['outbounds'][0]['tls']['server_name']='wrong.test'
    (root/'client.json').write_text(json.dumps(c))
    client=container('bad-tls','198.19.0.4',image,'run','-c','/work/client.json',extra=('--cap-add','NET_ADMIN','--device','/dev/net/tun'))
    time.sleep(1)
    for args in [('del','198.19.0.0/24','dev','eth0'),('add','198.19.0.1/32','dev','eth0'),('add','198.19.0.2/32','dev','eth0')]:
        run('docker','exec',client,'ip','route',*args)
    print(run('docker','run','--rm','--network','container:'+client,python_image,'python','-c',probe,'tcp','vpn.test','blocked'),flush=True)
    if os.environ.get('LAZ_TEST_HY2_PUBLIC_DNS')=='1':
        run('docker','rm','-f',client)
        c['outbounds'][0]['tls']['server_name']='hy2.test'
        c['dns']=original_dns
        c['dns']['rules']=[{'domain':['example.org'],'action':'route','server':'bootstrap'}]
        (root/'client.json').write_text(json.dumps(c))
        client=container('public-dns','198.19.0.4',image,'run','-c','/work/client.json',extra=('--cap-add','NET_ADMIN','--device','/dev/net/tun'))
        time.sleep(1)
        dns_probe = r"""
import socket,struct
for name in ['example.com','example.org']:
    query=struct.pack('!HHHHHH',123,256,1,0,0,0)+b''.join(bytes([len(p)])+p.encode() for p in name.split('.'))+b'\x00'+struct.pack('!HH',1,1)
    sock=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);sock.settimeout(15)
    sock.sendto(query,('172.19.0.2',53));answer=sock.recv(4096)
    assert struct.unpack('!H',answer[6:8])[0]>0,(name,answer)
    print('public DoH resolved',name)
"""
        print(run('docker','run','--rm','--network','container:'+client,python_image,'python','-c',dns_probe),flush=True)
    print('PASS: real TUN, HY2, verified TLS, TCP/UDP, ordered exact/suffix rules and DIRECT/VPN/BLOCK',flush=True)
except Exception:
    for name in containers:
        if name.endswith('-client') or name.endswith('-server'):
            logs = subprocess.run(['docker','logs','--tail','60',name],capture_output=True,text=True)
            print(logs.stdout, logs.stderr, file=sys.stderr)
    raise
finally:
    for name in reversed(containers):
        subprocess.run(['docker','rm','-f',name],capture_output=True)
    subprocess.run(['docker','network','rm',prefix],capture_output=True)
