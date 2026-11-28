"""Run a V2Box-format Xray subscription against real HY2 and TCP/UDP targets.
This tests the pinned core, not the closed-source V2Box GUI/importer.
Invoked by TestV2BoxNetwork. Requires LAZ_TEST_XRAY_LINUX (26.7.28) and LAZ_TEST_HYSTERIA_LINUX
(laz-hysteria 2.0.0+hy.2.14.0), both matching the Docker host architecture.
"""
import json
import os
import pathlib
import subprocess
import sys
import uuid

root = pathlib.Path(sys.argv[1]).resolve()
source = pathlib.Path(__file__).resolve().parent
binary = pathlib.Path(os.environ['LAZ_TEST_XRAY_LINUX']).resolve()
prefix = 'lazgate-v2box-' + uuid.uuid4().hex[:10]
containers = []
server_binary = pathlib.Path(os.environ['LAZ_TEST_HYSTERIA_LINUX']).resolve()
python_image = 'python:3.13-alpine'

def run(*args):
    result = subprocess.run(args, capture_output=True, text=True)
    if result.returncode:
        raise RuntimeError(result.stderr or result.stdout)
    return result.stdout.strip()

def container(name, ip, image, *args, extra=()):
    name = prefix + '-' + name
    run('docker','run','-d','--name',name,'--network',prefix,'--ip',ip,
        '-v',str(root)+':/work','-v',str(source)+':/scripts:ro',*extra,image,*args)
    containers.append(name)
    return name

def prepare(filename, bad_tls=False):
    # The subscription is an array; V2Box runs each entry as a Custom config.
    c = json.loads((root/filename).read_text())[0]
    vpn = c['outbounds'][0]
    vpn['settings']['address'] = 'hy2.test'
    vpn['settings']['port'] = 443
    tls = vpn['streamSettings']['tlsSettings']
    tls['serverName'] = 'wrong.test' if bad_tls else 'hy2.test'
    tls['certificates'] = [{'usage':'verify','certificateFile':'/work/cert.pem'}]
    for dns in c['dns']['servers']:
        dns['address'] = '198.19.0.3'
    c['log']['loglevel']='debug'
    (root/'runtime.json').write_text(json.dumps(c))
    return c

def start_client(label):
    # This image includes system CA roots for real DoH and Python for local probes.
    client = container(label,'198.19.0.4',python_image,'run','-c','/work/runtime.json',
        extra=('-v',str(binary)+':/tool/xray:ro','--entrypoint','/tool/xray'))
    run('docker','exec',client,'python','-c',"""
import socket,time
deadline=time.monotonic()+20
while True:
    try:
        s=socket.create_connection(('127.0.0.1',10808),1);s.close();break
    except OSError:
        if time.monotonic()>deadline:raise
        time.sleep(0.1)
""")
    return client

probe = r'''
import socket,struct,sys
kind,destination,expected=sys.argv[1:]
def read(s,n):
    data=b''
    while len(data)<n:
        part=s.recv(n-len(data))
        if not part:raise OSError('closed')
        data+=part
    return data
control=socket.create_connection(('127.0.0.1',10808),3);control.settimeout(3)
control.sendall(b'\x05\x01\x00');assert read(control,2)==b'\x05\x00'
def address(host,port):
    try:raw=b'\x01'+socket.inet_aton(host)
    except OSError:raw=b'\x03'+bytes([len(host)])+host.encode()
    return raw+struct.pack('!H',port)
try:
    control.sendall(b'\x05'+(b'\x03' if kind in ['udp','dns'] else b'\x01')+b'\x00'+address('0.0.0.0' if kind in ['udp','dns'] else destination,0 if kind in ['udp','dns'] else 8080))
    head=read(control,4)
    if head[1]:raise OSError('SOCKS rejected')
    length={1:4,4:16}.get(head[3]);assert length is not None
    bound=read(control,length);port=struct.unpack('!H',read(control,2))[0]
    if kind in ['udp','dns']:
        sock=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);sock.settimeout(15 if kind=='dns' else 3)
        payload=b'probe'
        if kind=='dns':
            payload=struct.pack('!HHHHHH',123,256,1,0,0,0)+b''.join(bytes([len(p)])+p.encode() for p in destination.split('.'))+b'\x00'+struct.pack('!HH',1,1)
        sock.sendto(b'\x00\x00\x00'+address('1.1.1.1' if kind=='dns' else destination,53 if kind=='dns' else 9090)+payload,('127.0.0.1',port))
        data=sock.recv(8192)
        offset=10 if data[3]==1 else 22 if data[3]==4 else 7+data[4]
        if kind=='dns':value='resolved' if struct.unpack('!H',data[offset+6:offset+8])[0]>0 else 'empty'
        else:value=data[offset:].decode().split(':')[0]
    else:
        control.sendall(('GET / HTTP/1.1\r\nHost: '+destination+'\r\nConnection: close\r\n\r\n').encode())
        data=b''
        while True:
            part=control.recv(4096)
            if not part:break
            data+=part
        value=data.split(b'\r\n\r\n',1)[1].decode()
except (OSError,IndexError):value='blocked'
assert value==expected,(kind,destination,value,expected)
print(kind,destination,value)
'''

def check(client,kind,destination,expected):
    print(run('docker','exec',client,'python','-c',probe,kind,destination,expected),flush=True)

try:
    run('docker','network','create','--subnet','198.19.0.0/24',prefix)
    run('openssl','req','-x509','-newkey','rsa:2048','-nodes','-days','1','-keyout',str(root/'key.pem'),'-out',str(root/'cert.pem'),'-subj','/CN=hy2.test','-addext','subjectAltName=IP:198.19.0.2,DNS:hy2.test')
    c=prepare('vpn.json')
    stream=c['outbounds'][0]['streamSettings']
    server={'listen':':443','auth':{'type':'password','password':stream['hysteriaSettings']['auth']},
        'tls':{'cert':'/work/cert.pem','key':'/work/key.pem'},
        'resolver':{'type':'udp','udp':{'addr':'198.19.0.3:53','timeout':'3s'}}}
    if 'finalmask' in stream:
        server['obfs']={'type':'salamander','salamander':{'password':stream['finalmask']['udp'][0]['settings']['password']}}
    (root/'server.json').write_text(json.dumps(server))
    container('server','198.19.0.2','debian:bookworm-slim','server','-c','/work/server.json',
        extra=('-v',str(server_binary)+':/tool/hysteria:ro','--entrypoint','/tool/hysteria'))
    for suffix in [3,5,6]:container('target'+str(suffix),'198.19.0.'+str(suffix),python_image,'python','/scripts/target.py')
    client=start_client('client')
    for kind,dest,expected in [
        ('tcp','vpn.test','198.19.0.2'),('tcp','direct.test','198.19.0.4'),
        ('tcp','child.direct.test','198.19.0.4'),('tcp','blocked.test','blocked'),
        ('tcp','exact.test','198.19.0.2'),('tcp','child.exact.test','blocked'),('tcp','ip-first.test','blocked'),
        ('udp','198.19.0.5','198.19.0.2'),('udp','198.19.0.3','198.19.0.4'),('udp','198.19.0.6','blocked'),
    ]:check(client,kind,dest,expected)
    logs = run('docker','logs',client)
    assert 'taking detour [block] for [tcp:ip-first.test:8080]' in logs, 'IP rule must win after successful DNS lookup'
    for fallback,expected in [('direct','198.19.0.4'),('block','blocked')]:
        run('docker','rm','-f',client);prepare(fallback+'.json');client=start_client(fallback)
        check(client,'tcp','fallback.test',expected)
    run('docker','rm','-f',client);prepare('vpn.json',bad_tls=True);client=start_client('bad-tls')
    check(client,'tcp','vpn.test','blocked')
    if os.environ.get('LAZ_TEST_HY2_PUBLIC_DNS')=='1':
        run('docker','rm','-f',client)
        c=prepare('vpn.json')
        c['dns']=json.loads((root/'vpn.json').read_text())[0]['dns']
        c['dns']['hosts']['hy2.test']='198.19.0.2'
        c['dns']['servers'].insert(0,{'address':'https://dns.google/dns-query','domains':['full:example.org'],'tag':'dns-direct','skipFallback':True,'finalQuery':True})
        (root/'runtime.json').write_text(json.dumps(c));client=start_client('public-dns')
        check(client,'dns','example.com','resolved');check(client,'dns','example.org','resolved')
    print('PASS: Xray 26.7.28 HY2, TCP/UDP, TLS validation, exact/suffix/order, DIRECT/VPN/BLOCK and fallbacks',flush=True)
except Exception:
    for name in containers:
        result=subprocess.run(['docker','logs','--tail','25',name],capture_output=True,text=True)
        print(result.stdout,result.stderr,file=sys.stderr)
    raise
finally:
    for name in reversed(containers):subprocess.run(['docker','rm','-f',name],capture_output=True)
    subprocess.run(['docker','network','rm',prefix],capture_output=True)
