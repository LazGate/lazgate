"""Disposable Linux network fixture; dummy interfaces do not test Amnezia DKMS."""
import importlib.util
import json
import os
import pathlib
import subprocess

if os.environ.get('LAZGATE_UNINSTALL_FIXTURE') != '1' or not pathlib.Path('/.dockerenv').exists() or os.geteuid() != 0:
    raise SystemExit('dedicated disposable root container required')
source = pathlib.Path(__file__).with_name('host.py')
spec = importlib.util.spec_from_file_location('host', source)
host = importlib.util.module_from_spec(spec);spec.loader.exec_module(host)
if any(pathlib.Path(path).exists() for path in ('/etc/lazgate-cascade', host.ROOT, '/usr/local/bin/lazgate-cascade-utils')):
    raise SystemExit('existing cascade state; refusing takeover')

def command(*args): return subprocess.check_output(args, text=True)
def write(path, value):
    p=pathlib.Path(path);p.parent.mkdir(parents=True, exist_ok=True);p.write_text(value);p.chmod(0o600)
def procedure(component):
    return ("#!/bin/sh\nset -eu\nLAZGATE_PROCEDURE_PATH=$0\nexport LAZGATE_PROCEDURE_PATH\nexec python3 - '"+component+"' \"$@\" 3<&0 <<'LAZGATE_UNINSTALL_PYTHON'\n"+source.read_text()+"\nLAZGATE_UNINSTALL_PYTHON\n").encode()
# Binary is copied outside its managed path until provenance has been recorded.
with host.locked(): host.prepare('cascade', procedure('cascade'))
command('install','-m','755','/root/cascade-test-binary','/usr/local/bin/lazgate-cascade-utils')
command('useradd','--system','--no-create-home','masque')
for interface in ('awg0','masque0','lz-awg-out'):
    command('ip','link','add',interface,'type','dummy');command('ip','link','set',interface,'up')
for component,interface in (('amnezia','awg0'),('masque','masque0')):
    src={'name':component,'interface':interface,'policy':{'default':'tunnel','rules':[]}}
    if component=='masque':src['local_user']='masque'
    target='/etc/lazgate-'+component+'-agent/cascade-routing.json'
    write(target,json.dumps({'version':1,'source':src,'outgoing_ipv6':False}))
    pathlib.Path('/etc/lazgate-cascade').mkdir(exist_ok=True,mode=0o700)
    os.symlink(target,'/etc/lazgate-cascade/'+interface+'.conf')
write('/etc/amnezia/amneziawg/lz-awg-out.conf','fixture\n')
write('/etc/systemd/system/awg-quick@lz-awg-out.service','[Service]\nType=oneshot\nRemainAfterExit=yes\nExecStart=/bin/true\nExecStop=/usr/sbin/ip link del lz-awg-out\n[Install]\nWantedBy=multi-user.target\n')
command('systemctl','daemon-reload');command('systemctl','start','awg-quick@lz-awg-out.service')
command('/usr/local/bin/lazgate-cascade-utils','update')
# A foreign chain and route must survive both detach operations.
command('iptables','-N','FIXTURE_FOREIGN')
command('ip','route','add','198.51.100.0/24','dev','lo','table','12345')
saved=host.procedure_path('cascade', host.VERSION)
command('/bin/sh',saved,'detach','amnezia')
assert pathlib.Path('/etc/lazgate-cascade/masque0.conf').is_symlink()
assert not pathlib.Path('/etc/lazgate-cascade/awg0.conf').exists()
snapshot=json.loads(pathlib.Path('/etc/lazgate-cascade/conf.json').read_text())
assert [source['name'] for source in snapshot['sources']]==['masque']
assert 'lz-awg-out' in command('ip','-o','link','show')
assert 'LZC_OUT' in command('iptables','-t','mangle','-S')
command('/bin/sh',saved,'detach','masque')
assert 'lz-awg-out' not in command('ip','-o','link','show')
assert 'LZC_' not in command('iptables','-t','mangle','-S')
assert 'LZC_' not in command('iptables','-t','filter','-S')
assert '51823' not in command('ip','rule','show')
assert '51823' not in command('ip','-6','rule','show')
assert 'FIXTURE_FOREIGN' in command('iptables','-S')
assert '198.51.100.0/24' in command('ip','route','show','table','12345')
command('/bin/sh',saved,'collect-shared')
assert not pathlib.Path('/usr/local/bin/lazgate-cascade-utils').exists()
print('PASS: selected participant detached; neighbour and shared tunnel survived; last detach removed only owned network resources')
# Dispose only fixture-created resources; this is not part of the production procedure.
for interface in ('awg0','masque0'):command('ip','link','del',interface)
command('iptables','-X','FIXTURE_FOREIGN')
command('ip','route','del','198.51.100.0/24','dev','lo','table','12345')
command('userdel','masque')
for path in ('/etc/lazgate-amnezia-agent','/etc/lazgate-masque-agent'):
    pathlib.Path(path).rmdir()
pathlib.Path('/etc/systemd/system/awg-quick@lz-awg-out.service').unlink()
command('systemctl','daemon-reload')

with host.locked(): host.final_cleanup(host.registry())
