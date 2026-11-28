"""Opt-in Linux TUN/HY2 test. Own containers/network are always removed.
Invoked by TestClashMiNetwork with generated config and temporary test credentials.
Requires Docker, openssl, the pinned Mihomo Linux binary and the images below.
"""
import json
import os
import pathlib
import subprocess
import sys
import time
import uuid

root = pathlib.Path(sys.argv[1]).resolve()
source = pathlib.Path(__file__).resolve().parent.parent/'hy2-client-check'
client_binary = pathlib.Path(os.environ['LAZ_TEST_MIHOMO_LINUX']).resolve()
prefix = 'lazgate-clashmi-' + uuid.uuid4().hex[:10]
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
    vpn = c['proxies'][0]
    awg = vpn['type'] == 'wireguard'
    if awg:
        native_image = run('docker','image','inspect',os.environ.get('LAZ_TEST_AWG_IMAGE','lazgate-representations-amnezia'),'--format','{{.Id}}')
        server = container('server','198.19.0.2',native_image,'-c','exec sleep infinity',extra=('--entrypoint','/bin/bash','--cap-add','NET_ADMIN','--device','/dev/net/tun'))
        version = run('docker','exec',server,'awg','--version')
        assert 'v3.1.' in version, version
        print(version,flush=True)
        run('docker','exec','-d',server,'bash','-c','exec amneziawg-go -f awg0 > /work/awg-runtime.log 2>&1')
        run('docker','exec',server,'bash','-ec',
            'for i in {1..100}; do [ -S /var/run/amneziawg/awg0.sock ] && break; sleep .1; done; '
            'awg setconf awg0 /work/server.conf; ip addr add 10.8.1.1/24 dev awg0; ip link set awg0 mtu 1376 up; '
            'sysctl -w net.ipv4.ip_forward=1; iptables -t nat -A POSTROUTING -s 10.8.1.0/24 -o eth0 -j MASQUERADE; '
            'iptables -A FORWARD -i awg0 -j ACCEPT; iptables -A FORWARD -o awg0 -j ACCEPT')
        # DNS deliberately lives inside AWG; no substitution of the exporter DNS.
        name=prefix+'-private-dns'
        run('docker','run','-d','--name',name,'--network','container:'+server,'-v',str(source)+':/scripts:ro',python_image,'python','/scripts/target.py')
        containers.append(name)
    else:
        vpn = c['proxies'][0]
        vpn['server'] = 'hy2.test'
        vpn['port'] = 443
        vpn['sni'] = 'hy2.test'
        c['tls'] = {'custom-certifactes': [(root/'cert.pem').read_text()]}
        # Only the resolver address and test CA are substituted, not policy/TLS verification.
        c['dns']['nameserver'] = ['udp://198.19.0.3:53#vpn']
        c['dns']['default-nameserver'] = ['198.19.0.3']
        c['dns']['proxy-server-nameserver'] = ['198.19.0.3']
        c['log-level'] = 'debug'
        (root/'client.json').write_text(json.dumps(c))
        inbound = {'type': 'hysteria2', 'listen': '0.0.0.0', 'listen_port': 443,
                   'users': [{'password': vpn['password']}],
                   'tls': {'enabled': True, 'certificate_path': '/work/cert.pem', 'key_path': '/work/key.pem'}}
        if 'obfs' in vpn:
            inbound['obfs'] = {'type':vpn['obfs'],'password':vpn['obfs-password']}
        (root/'server.json').write_text(json.dumps({'inbounds': [inbound], 'outbounds': [{'type': 'direct'}], 'dns': {'servers':[{'type':'udp','tag':'local','server':'198.19.0.3'}]}, 'route':{'default_domain_resolver':'local'}}))
        server = container('server', '198.19.0.2', image, 'run', '-c', '/work/server.json')
    for suffix in [3, 5, 6]:
        container('target'+str(suffix), '198.19.0.'+str(suffix), python_image, 'python', '/scripts/target.py')
    c['log-level']='debug'
    (root/'client.json').write_text(json.dumps(c))
    # Run the unchanged TUN inbound in a separate network namespace.
    client = container('client', '198.19.0.4', python_image, '/mihomo', '-d', '/work/core', '-f', '/work/client.json',
                       extra=('-e', 'SSL_CERT_FILE=/work/cert.pem', '--cap-add', 'NET_ADMIN', '--device', '/dev/net/tun', '-v', str(client_binary)+':/mihomo:ro'))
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
    dns_probe = r"""
import socket,struct,time
name='vpn.test'
query=struct.pack('!HHHHHH',123,256,1,0,0,0)+b''.join(bytes([len(p)])+p.encode() for p in name.split('.'))+b'\x00'+struct.pack('!HH',1,1)
for attempt in range(3):
    sock=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);sock.settimeout(10)
    try:
        sock.sendto(query,('8.8.8.8',53));answer=sock.recv(4096)
        if struct.unpack('!H',answer[6:8])[0]>0: break
    except OSError: pass
    finally: sock.close()
    time.sleep(1)
else: raise AssertionError('VPN DNS did not become ready')
print('DNS through selected VPN resolver: OK')
"""
    print(run('docker','run','--rm','--network','container:'+client,python_image,'python','-c',dns_probe),flush=True)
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
    if awg:
        handshakes=run('docker','exec',server,'awg','show','awg0','latest-handshakes')
        assert any(int(line.split()[1])>0 for line in handshakes.splitlines()), 'no AWG handshake'
        print('PASS: native AWG 3.1 handshake, TCP/UDP and private DNS with HPK/padding/timers/CPS configured',flush=True)
        # Restrict the saved peer routes without changing application rules.
        # The VPN-selected public target must fail, never fall back to DIRECT.
        run('docker','rm','-f',client)
        c['proxies'][0]['peers'][0]['allowed-ips']=['10.8.1.0/24']
        (root/'client.json').write_text(json.dumps(c))
        client=container('restricted','198.19.0.4',python_image,'/mihomo','-d','/work/core','-f','/work/client.json',extra=('--cap-add','NET_ADMIN','--device','/dev/net/tun','-v',str(client_binary)+':/mihomo:ro'))
        time.sleep(1)
        for route in [('del','198.19.0.0/24','dev','eth0'),('add','198.19.0.1/32','dev','eth0'),('add','198.19.0.2/32','dev','eth0')]:
            run('docker','exec',client,'ip','route',*route)
        for destination,expected in [('vpn.test','blocked'),('direct.test','198.19.0.4')]:
            print(run('docker','run','--rm','--network','container:'+client,python_image,'python','-c',probe,'tcp',destination,expected),flush=True)
        print('PASS: restricted AllowedIPs fail closed without changing DIRECT rules',flush=True)
    else:
        # A wrong server name must fail despite trusting the test certificate.
        run('docker','rm','-f',client)
        c['proxies'][0]['sni']='wrong.test'
        (root/'client.json').write_text(json.dumps(c))
        client=container('bad-tls','198.19.0.4',python_image,'/mihomo','-d','/work/core','-f','/work/client.json',extra=('-e','SSL_CERT_FILE=/work/cert.pem','--cap-add','NET_ADMIN','--device','/dev/net/tun','-v',str(client_binary)+':/mihomo:ro'))
        time.sleep(1)
        for args in [('del','198.19.0.0/24','dev','eth0'),('add','198.19.0.1/32','dev','eth0'),('add','198.19.0.2/32','dev','eth0')]:
            run('docker','exec',client,'ip','route',*args)
        print(run('docker','run','--rm','--network','container:'+client,python_image,'python','-c',probe,'tcp','vpn.test','blocked'),flush=True)
    print('PASS: real TUN, TCP/UDP, ordered exact/suffix rules and DIRECT/VPN/BLOCK',flush=True)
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
