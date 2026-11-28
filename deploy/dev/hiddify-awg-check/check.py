"""Official 5.9.15 parser/build/runtime IPC regression; synthetic fixtures only.
Usage: python3 check.py CORE_DIR FIXTURE_DIR
Writes *.ipc for the pinned device test. Never use customer configurations here.
"""
import json,pathlib,re,subprocess,sys
core,root=[pathlib.Path(p).resolve() for p in sys.argv[1:]]
def run(*args):
 p=subprocess.run(['docker','run','--rm','-v',str(core)+':/tool:ro','-v',str(root)+':/work','-e','LD_LIBRARY_PATH=/tool','--entrypoint','/tool/hiddify-core','debian:bookworm-slim',*args],capture_output=True,text=True)
 if p.returncode:raise RuntimeError('Hiddify failed: '+p.stderr[:300])
 return p.stdout
assert 'v5.9.15' in run('version') and 'with_awg' in run('version')
def normalized(v):return v if isinstance(v,list) else [v]
for path in sorted(root.glob('matrix-*.json')):
 source=json.loads(path.read_text())['endpoints'][0]
 for n in range(2):
  run('parse','/work/'+path.name,'-o','/work/parsed.json')
  run('build','-c','/work/parsed.json','-o','/work/built.json')
  ep=json.loads((root/'built.json').read_text())['endpoints'][0]
  for key in ('private_key','mtu','mtu_discovery'):assert ep[key]==source[key],key
  assert normalized(ep['address'])==source['address']
  for k,v in source['awg'].items():assert ep['awg'].get(k,False if isinstance(v,bool) else 0 if isinstance(v,int) else '')==v,k
  peer=ep['peers'][0];want=source['peers'][0]
  for k,v in want.items():assert (normalized(peer[k]) if k=='allowed_ips' else peer.get(k,0))==v,k
 # These are documentation/test-net peers only. No host ports, routes or TUN.
 subprocess.run(['docker','run','--rm','-v',str(core)+':/tool:ro','-v',str(root)+':/work','-e','LD_LIBRARY_PATH=/tool','debian:bookworm-slim','sh','-c',f'/tool/hiddify-core run -c /work/{path.name} --log debug > /work/runtime.log 2>&1 & probe_pid=$!; sleep 2; kill "$probe_pid"; wait "$probe_pid"'],capture_output=True)
 log=re.sub(r'\x1b\[[0-9;]*m','',(root/'runtime.log').read_text())
 assert 'sing-box started' in log, 'AWG did not start'
 ipc=log.split('AWG IPC config:\n',1)[1]
 lines=[]
 for line in ipc.splitlines():
  if not re.match(r'^[a-z0-9_]+=.*$',line):break
  lines.append(line)
 assert lines
 path.with_suffix('.ipc').write_text('\n'.join(lines)+'\n')
 print('PASS parser/build twice + runtime IPC:',path.name)
# Demonstrate that full-config still replaces supplied DNS and routing.
x=json.loads(next(root.glob('matrix-*.json')).read_text());x['route']={'rules':[{'domain':['sentinel.test'],'action':'reject'}]};x['dns']={'servers':[{'type':'udp','tag':'sentinel','server':'192.0.2.53'}]}
(root/'full.json').write_text(json.dumps(x));run('build','--full-config','-c','/work/full.json','-o','/work/full-built.json')
b=(root/'full-built.json').read_text();assert 'sentinel.test' not in b and '192.0.2.53' not in b
print('PASS: confirmed DNS/routing replacement even with --full-config')
