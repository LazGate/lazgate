import os,subprocess,time,json,base64,uuid
from pathlib import Path
assert Path('/etc/isolated-test').exists()
assert not subprocess.check_output(['ip','route','show','default'])
assert os.uname().machine=='aarch64'
def cmd(a,op,body={}):
    return json.loads(subprocess.check_output(['python3','/root/network.py',a,op,base64.b64encode(json.dumps(body).encode()).decode()]))
for _ in range(40):
    if Path('/sys/class/net/eth0/device').exists():break
    time.sleep(.25)
op=str(uuid.uuid4())
marker=Path('/root/boot-id')
mq=Path('/etc/test-mq').exists()
if mq and not marker.exists():
    # Simulate live settings applied by hand and lost on a fresh boot.
    subprocess.run(['ethtool','-K','eth0','gro','off'],check=True)
current=cmd('inspect',op,{'interface':'eth0'})
print('Observed',current,flush=True)
assert current['driver']=='virtio_net'
boot=Path('/proc/sys/kernel/random/boot_id').read_text()
assert not current.pop('pending')
if mq:
    assert current['max_queues']==2
if not marker.exists():
    owner=Path('/var/lib/lazgate-provisioning/owners/lazgate-shoes-agent')
    owner.parent.mkdir(parents=True,exist_ok=True)
    owner.write_text(str(uuid.uuid4()))
    changes={'napi':{'gro_flush_timeout':800000,'napi_defer_hard_irqs':1},'buffers':{'rmem_max':8388608,'wmem_max':8388608}}
    if mq:
        assert current['values']['queues']=={'combined':2}
        assert current['values']['offloads']['gro']=='off'
        changes.update(offloads={'gro':'off'},queues={'combined':1}, affinity={'rx-0/rps_cpus':'2'})
    assert cmd('begin',op,dict(interface='eth0',snapshot=current,confirmed=True,owner=owner.read_text(),changes=changes,helper=base64.b64encode(Path('/root/network.py').read_bytes()).decode()))['status']=='armed'
    for _ in range(50):
        state=cmd('status',op)
        if state['status']=='applied':break
        time.sleep(.25)
    result=cmd('commit',op)
    print('Committed',result,flush=True)
    assert result['status']=='confirmed' and not result['warnings']
    if mq:
        assert result['actual']['values']['queues']=={'combined':1}
        assert int(result['actual']['values']['affinity']['rx-0/rps_cpus'],16)==2
    marker.write_text(boot)
    print('FIRST BOOT PASS',flush=True)
else:
    assert marker.read_text()!=boot
    assert current['values']['napi']['gro_flush_timeout']==800000
    assert current['values']['napi']['napi_defer_hard_irqs']==1
    assert current['values']['buffers']=={'rmem_max':8388608,'wmem_max':8388608}
    probe=cmd('inspect',op,{'interface':'eth0','buffer':8388608})
    assert probe['socket']==dict(receive=8388608,send=8388608,requested=8388608)
    if mq:
        assert current['values']['queues']=={'combined':1}
        assert int(current['values']['affinity']['rx-0/rps_cpus'],16)==2
        assert current['values']['offloads']['gro']=='off'
        assert current['active']['offloads']=={'gro':'off'}
        print('MULTIQUEUE PASS',flush=True)
    print('SECOND BOOT PASS',flush=True)
