"""Run only inside a dedicated, network-isolated systemd fixture.

The kernel tree is simulated with ordinary files. The watchdog and service
manager are real. No real interface, routing or sysctl is changed.
"""
import base64
import json
from pathlib import Path
import subprocess
import sys
import time
import uuid

assert Path('/run/shoes-disposable-fixture').is_file()
removal = '--retain-for-removal' in sys.argv
if removal:
    assert Path('/run/hy2.pid').is_file()
    assert Path('/var/lib/lazgate-provisioning/owners/lazgate-shoes-agent').is_file()
    assert not Path('/var/lib/lazgate/network').exists()
    assert not Path('/etc/systemd/system/lazgate-network.service').exists()
else:
    assert not subprocess.check_output(['ip','route','show','default'])
assert Path('/proc/1/comm').read_text().strip()=='systemd'
home=Path('/var/tmp/net-fixture')
home.mkdir(exist_ok=True)
dev=home/'net'/'ens3'
(dev/'device'/'driver').mkdir(parents=True,exist_ok=True)
(home/'core').mkdir(exist_ok=True)
for path,value in [(dev/'mtu',1500),(dev/'type',1),(dev/'gro_flush_timeout',0),(dev/'napi_defer_hard_irqs',0),
                   (home/'core'/'rmem_max',8192),(home/'core'/'wmem_max',8192)]:
    path.write_text(str(value))
owner=Path('/var/lib/lazgate-provisioning/owners/lazgate-shoes-agent')
owner.parent.mkdir(parents=True,exist_ok=True)
if not owner.exists():
    owner.write_text(str(uuid.uuid4()))
source=Path(__file__).with_name('network.py').read_text()
source=source.replace('/sys/class/net',str(home/'net')).replace('/proc/sys/net/core',str(home/'core'))
file=home/'test.py'
file.write_text(source)
plan=Path('/var/lib/lazgate/network/active.json')
key=dev/'gro_flush_timeout'


def command(action,op,body=None):
    call=['python3',str(file),action,op]
    if body is not None:
        call.append(base64.b64encode(json.dumps(body).encode()).decode())
    return json.loads(subprocess.check_output(call))


def begin(value=None):
    op=str(uuid.uuid4())
    current=command('inspect',op,{'interface':'ens3'})
    assert not current.pop('pending')
    current.pop('active',None)
    assert command('begin',op,dict(interface='ens3',snapshot=current,confirmed=True,owner=owner.read_text().strip(),
                                   changes={} if value is None else {'napi':{'gro_flush_timeout':value}},
                                   disable=value is None,helper=base64.b64encode(source.encode()).decode()))['status']=='armed'
    for _ in range(100):
        if command('status',op)['status']=='applied':
            return op
        time.sleep(.1)
    raise RuntimeError('failed to apply')


for value in [800000,800000]:
    op=begin(value)
    assert command('commit',op)['status']=='confirmed'
    assert key.read_text()==str(value) and plan.exists()
print('confirmed and repeated',flush=True)
if removal:
    # The disposable Shoes cleanup test checks the still-active plan itself.
    sys.exit(0)
key.write_text('0')
subprocess.run(['systemctl','start','lazgate-network.service'],check=True)
assert key.read_text()=='800000'
dev.rename(dev.with_name('offline'))
subprocess.run(['systemctl','start','lazgate-network.service'],check=True)
dev.with_name('offline').rename(dev)
print('startup and missing device',flush=True)
saved=plan.read_bytes()
op=begin(1500000)
assert key.read_text()=='1500000'
print('leaving an unconfirmed operation for 120 s',flush=True)
if '--fast' in sys.argv:
    subprocess.run(['systemctl','start','lazgate-network-'+op+'.service'],check=True)
for _ in range(138):
    if not (plan.parent/'pending.json').exists():
        break
    time.sleep(1)
assert key.read_text()=='800000'
assert plan.read_bytes()==saved and command('status',op)['status']=='restored'
print('rollback verified',flush=True)
op=begin()
assert command('commit',op)['status']=='confirmed'
assert not plan.exists() and key.read_text()=='800000'
print('disabled without resetting current values',flush=True)
