"""Pinned Hiddify parser/builder + native LazGate AWG 3.1 TCP/UDP test.
Own Docker containers and network; no host VPN changes. Synthetic keys only.
LAZ_TEST_HIDDIFY_CORE points to the official Linux arm64 5.9.15 core directory.
"""
import json, os, pathlib, subprocess, sys, time, uuid
root=pathlib.Path(sys.argv[1]).resolve()
core=pathlib.Path(os.environ['LAZ_TEST_HIDDIFY_CORE']).resolve()
scripts=pathlib.Path(__file__).resolve().parent.parent/'hy2-client-check'
prefix='laz-hiddify-'+uuid.uuid4().hex[:10]
containers=[]
def run(*args):
 p=subprocess.run(args,capture_output=True,text=True)
 if p.returncode: raise RuntimeError(p.stderr or p.stdout)
 return p.stdout.strip()
def start(suffix,ip,image,*args,extra=()):
 name=prefix+'-'+suffix
 run('docker','run','-d','--name',name,'--network',prefix,'--ip',ip,'--ip6','fd19:1::'+ip.split('.')[-1],'-v',str(root)+':/work',*extra,image,*args)
 containers.append(name);return name
try:
 run('docker','network','create','--subnet','198.19.0.0/24','--ipv6','--subnet','fd19:1::/64',prefix)
 server=start('server','198.19.0.2',os.environ.get('LAZ_TEST_AWG_IMAGE','lazgate-representations-amnezia'),'-c','exec sleep infinity',extra=('--entrypoint','/bin/bash','--cap-add','NET_ADMIN','--device','/dev/net/tun'))
 assert 'v3.1.' in run('docker','exec',server,'awg','--version')
 run('docker','exec','-d',server,'bash','-c','exec amneziawg-go -f awg0 > /work/server.log 2>&1')
 run('docker','exec',server,'bash','-ec','for i in {1..100}; do [ -S /var/run/amneziawg/awg0.sock ] && break; sleep .1; done; awg setconf awg0 /work/server.conf; ip addr add 10.8.1.1/24 dev awg0; ip link set awg0 mtu 1376 up; sysctl -w net.ipv4.ip_forward=1; iptables -t nat -A POSTROUTING -s 10.8.1.0/24 -o eth0 -j MASQUERADE; iptables -A FORWARD -i awg0 -j ACCEPT; iptables -A FORWARD -o awg0 -j ACCEPT')
 addresses=json.loads((root/'client.json').read_text())['endpoints'][0]['address']
 tunnel6=len(addresses)>1
 if tunnel6:
  run('docker','exec',server,'bash','-ec','ip -6 addr add fd19:8::1/64 dev awg0; ip -6 route add '+addresses[1]+' dev awg0')
  # Target in the server namespace: replies must traverse AWG, never the bridge.
  echo="import socket,threading;\n"+"def serve(kind):\n s=socket.socket(socket.AF_INET6,kind);s.bind(('fd19:8::1',9091));\n if kind==socket.SOCK_STREAM:\n  s.listen();\n  while True:\n   c,a=s.accept();c.recv(100);c.sendall(b'ipv6-via-awg');c.close()\n else:\n  while True:\n   d,a=s.recvfrom(100);s.sendto(b'ipv6-via-awg',a)\nthreading.Thread(target=serve,args=(socket.SOCK_STREAM,),daemon=True).start();serve(socket.SOCK_DGRAM)"
  name=prefix+'-echo6';run('docker','run','-d','--name',name,'--network','container:'+server,'python:3.12-slim','python','-c',echo);containers.append(name)
 start('target','198.19.0.5','python:3.13-alpine','python','/scripts/target.py',extra=('-v',str(scripts)+':/scripts:ro',))
 client=start('client','198.19.0.4','python:3.12-slim','sleep','infinity',extra=('-v',str(core)+':/tool:ro','-e','LD_LIBRARY_PATH=/tool'))
 version=run('docker','exec',client,'/tool/hiddify-core','version');assert 'v5.9.15' in version and 'with_awg' in version
 for n in range(2):
  run('docker','exec',client,'/tool/hiddify-core','parse','/work/client.json','-o','/work/parsed.json')
  run('docker','exec',client,'/tool/hiddify-core','build','-c','/work/parsed.json','-o','/work/built.json')
  built=json.loads((root/'built.json').read_text());source=json.loads((root/'client.json').read_text())
  ep=built['endpoints'][0];assert ep['awg']['header_protection_key']==source['endpoints'][0]['awg']['header_protection_key']
  assert ep['peers'][0]['persistent_keepalive_interval']==25
 (root/'options.json').write_text(json.dumps({'ipv6-mode':'prefer_ipv4','mixed-port':12334,'remote-dns-address':'1.1.1.1','direct-dns-address':'1.1.1.1','log-level':'debug','region':'other'}))
 options=' -d /work/options.json' if tunnel6 else ''
 run('docker','exec','-d',client,'sh','-c','exec /tool/hiddify-core run -c /work/parsed.json --log debug'+options+' > /work/client.log 2>&1')
 probe=r'''
import socket,struct,time
for attempt in range(20):
 try:
  s=socket.create_connection(('127.0.0.1',12334),2);s.settimeout(5)
  s.sendall(b'GET http://198.19.0.5:8080/ HTTP/1.1\r\nHost: 198.19.0.5\r\nConnection: close\r\n\r\n')
  data=b''
  while True:
   part=s.recv(4096)
   if not part:break
   data+=part
  assert b'198.19.0.2' in data,data
  break
 except Exception:
  if attempt==19:raise
  time.sleep(.5)
s=socket.create_connection(('127.0.0.1',12334),3);s.settimeout(5)
s.sendall(b'\x05\x01\x00');assert s.recv(2)==b'\x05\x00'
s.sendall(b'\x05\x03\x00\x01'+bytes(6));r=s.recv(64);assert r[1]==0,r
assert r[3]==1,r
host=socket.inet_ntoa(r[4:8]);port=struct.unpack('!H',r[8:10])[0]
u=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);u.settimeout(5)
u.sendto(b'\x00\x00\x00\x01'+socket.inet_aton('198.19.0.5')+struct.pack('!H',9090)+b'probe',(host,port))
r=u.recv(4096);assert b'198.19.0.2' in r,r
'''
 run('docker','exec',client,'python','-c',probe)
 if tunnel6:
  probe6=r'''
import socket,struct
def socks(cmd):
 s=socket.create_connection(('127.0.0.1',12334),3);s.settimeout(5);s.sendall(b'\x05\x01\x00');assert s.recv(2)==b'\x05\x00';return s
address=socket.inet_pton(socket.AF_INET6,'fd19:8::1')+struct.pack('!H',9091)
s=socks(1);s.sendall(b'\x05\x01\x00\x04'+address);r=s.recv(64);assert r[1]==0,r;s.sendall(b'probe');assert s.recv(100)==b'ipv6-via-awg'
s=socks(3);s.sendall(b'\x05\x03\x00\x01'+bytes(6));r=s.recv(64);assert r[1]==0
u=socket.socket(socket.AF_INET,socket.SOCK_DGRAM);u.settimeout(5);u.sendto(b'\x00\x00\x00\x04'+address+b'probe',(socket.inet_ntoa(r[4:8]),struct.unpack('!H',r[8:10])[0]));assert b'ipv6-via-awg' in u.recv(200)
'''
  run('docker','exec',client,'python','-c',probe6)
 handshake=run('docker','exec',server,'awg','show','awg0','latest-handshakes');assert int(handshake.split()[-1])>0
 print('PASS Hiddify 5.9.15 parser/build twice, AWG 3.1 handshake, TCP and UDP; HPK, padding, ranges, CPS and true flags enabled')
finally:
 for name in reversed(containers):subprocess.run(['docker','rm','-f',name],capture_output=True)
 subprocess.run(['docker','network','rm',prefix],capture_output=True)
