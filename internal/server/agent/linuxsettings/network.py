# Managed by LazGate network settings
"""One-shot adapter. Only known kernel keys, physical interfaces and ethtool commands."""
import base64
import fcntl
import json
import os
import pathlib
import re
import socket
import stat
import subprocess
import sys
import tempfile
import time
import uuid

Path = pathlib.Path
ROOT = Path('/var/lib/lazgate/network')
LOCK = Path('/run/lazgate-host.lock')
PENDING = ROOT / 'pending.json'
HELPER = ROOT / 'network.py'
PLAN = ROOT / 'active.json'
SYSCTL = Path('/etc/sysctl.d/90-lazgate-network.conf')
UNIT = Path('/etc/systemd/system/lazgate-network.service')
MARK = '# Managed by LazGate network settings\n'
NET = Path('/sys/class/net')
CORE = Path('/proc/sys/net/core')
GROUPS = ('buffers', 'offloads', 'napi', 'coalesce', 'queues', 'affinity')
FEATURES = {'gro': 'generic-receive-offload', 'gso': 'generic-segmentation-offload',
            'rx-gro-hw': 'rx-gro-hw', 'tx-udp-segmentation': 'tx-udp-segmentation'}
NAPI = ('gro_flush_timeout', 'napi_defer_hard_irqs')
BUFFERS = ('rmem_max', 'wmem_max')
COALESCE = ('rx-usecs', 'tx-usecs', 'rx-frames', 'tx-frames')


def run(*cmd):
    return subprocess.run(cmd, check=True, capture_output=True, text=True, timeout=8).stdout


def optional(*cmd):
    try:
        return run(*cmd)
    except (OSError, subprocess.SubprocessError):
        return ''


def write(path, data, mode=0o600):
    if path.is_symlink():
        raise ValueError('unsafe path')
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as f:
        f.write(data)
        os.fchmod(f.fileno(), mode)
        f.flush()
        os.fsync(f.fileno())
    os.replace(f.name, path)


def physical(name):
    if not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9_.-]{0,14}', name):
        return False
    dev = NET / name
    return (dev/'device').exists() and (dev/'type').read_text().strip() == '1' and not (dev/'master').exists()


def inspect(name):
    eligible = sorted(d.name for d in NET.iterdir() if physical(d.name))
    if not name:
        routes = []
        for family in ('-4', '-6'):
            routes += json.loads(run('ip', '-j', family, 'route', 'show', 'default'))
        devices = {r.get('dev') for r in routes}
        if len(devices) != 1 or not devices.issubset(eligible):
            return dict(interfaces=eligible, ambiguous=True)
        name = devices.pop()
    if name not in eligible:
        raise ValueError('ineligible interface')
    dev = NET/name
    values = {key: {} for key in GROUPS}
    fixed = []
    for key in BUFFERS:
        values['buffers'][key] = int((CORE/key).read_text())
    for key in NAPI:
        if (dev/key).exists():
            values['napi'][key] = int((dev/key).read_text())
    for line in optional('ethtool', '-k', name).splitlines():
        field, _, value = line.strip().partition(': ')
        for key, feature in FEATURES.items():
            if field == feature and value.split()[0] in ('on', 'off'):
                values['offloads'][key] = value.split()[0]
                if '[fixed]' in value:
                    fixed.append(key)
    for line in optional('ethtool', '-c', name).splitlines():
        key, _, value = line.partition(':')
        if key in COALESCE and value.strip().isdigit():
            values['coalesce'][key] = int(value)
    queues = re.findall(r'^Combined:\s*(\d+)', optional('ethtool', '-l', name), re.M)
    if len(queues) == 2:
        values['queues']['combined'] = int(queues[1])
    for pattern in ('rx-*/rps_cpus','tx-*/xps_cpus'):
        for mask in (dev/'queues').glob(pattern):
            # A virtio queue may expose xps_cpus but return ENOENT on read
            # while the interface is down. Only advertise readable masks.
            try:
                value = mask.read_text().strip()
            except FileNotFoundError:
                continue
            values['affinity'][mask.parent.name+'/'+mask.name] = value
    return dict(interface=name, interfaces=eligible, kernel=os.uname().release, driver=(dev/'device/driver').resolve().name,
                mtu=int((dev/'mtu').read_text()), cpus=len(os.sched_getaffinity(0)), fixed=fixed, values=values,
                max_queues=int(queues[0]) if len(queues)==2 else 0)


def validate(snapshot, changes):
    if not isinstance(changes, dict) or set(changes)-set(GROUPS):
        raise ValueError('unsupported group')
    for group, fields in changes.items():
        current = snapshot['values'][group]
        if not isinstance(fields,dict) or not fields.keys() <= current.keys():
            raise ValueError('unsupported option')
        for k, v in fields.items():
            if v == current[k] and type(v) is type(current[k]):
                continue
            if group == 'offloads':
                if k in snapshot['fixed'] or v not in ('on','off'):
                    raise ValueError('unsupported offload')
            elif group == 'affinity':
                if not isinstance(v,str) or not re.fullmatch(r'[a-fA-F0-9]{1,8}(,[a-fA-F0-9]{8})*',v):
                    raise ValueError('invalid CPU mask')
                if int(v.replace(',',''),16) >> os.cpu_count():
                    raise ValueError('invalid CPU number')
            else:
                if type(v) is not int or v<0 or v>2147483647:
                    raise ValueError('invalid integer')
                if group=='buffers' and (v<current[k] or v>16<<20):
                    raise ValueError('buffer limits cannot be lowered')
                if group=='napi' and v>(10000000 if k=='gro_flush_timeout' else 64):
                    raise ValueError('NAPI range')
                if group=='coalesce' and v>65535:
                    raise ValueError('coalescing range')
                if group=='queues' and (snapshot['driver']!='virtio_net' or not 1<=v<=snapshot['max_queues']):
                    raise ValueError('unsupported queues')


def change(name, group, new):
    dev = NET/name
    current = inspect(name)['values'][group]
    for key, value in new.items():
        if current.get(key) == value:
            continue
        if key not in current:
            raise ValueError('queue or setting disappeared')
        if group == 'buffers':
            (CORE/key).write_text(str(value))
        elif group == 'napi':
            (dev/key).write_text(str(value))
        elif group == 'affinity':
            (dev/'queues'/key).write_text(value)
        else:
            run('ethtool', {'queues':'-L','offloads':'-K','coalesce':'-C'}[group], name, key, str(value))
    after = inspect(name)['values'][group]
    for key,value in new.items():
        if group=='affinity':
            if key in after and int(after[key].replace(',',''),16)==int(value.replace(',',''),16):
                continue
        if after.get(key)!=value:
            raise ValueError('read-back mismatch')


def apply_groups(snapshot, changes):
    name=snapshot['interface']
    validate(snapshot,changes)
    successful, warnings = {}, []
    for group in GROUPS:
        desired=changes.get(group)
        if not desired:
            continue
        before=dict(inspect(name)['values'][group])
        try:
            validate(inspect(name),{group:desired})
            change(name,group,desired)
        except (OSError,ValueError,subprocess.SubprocessError):
            change(name,group,before)
            if group=='queues':
                change(name,'affinity',snapshot['values']['affinity'])
            warnings.append(group)
        else:
            actual=inspect(name)['values'][group]
            successful[group]={key:actual[key] for key in desired}
    return successful, warnings


def active_files():
    files={}
    for path in (PLAN,SYSCTL,UNIT,HELPER):
        if path.is_symlink():
            raise ValueError('unsafe file')
        data=path.read_bytes() if path.exists() else None
        if data is not None and path in (SYSCTL, UNIT, HELPER) and not data.startswith(MARK.encode()):
            raise ValueError('unmanaged file')
        files[str(path)] = base64.b64encode(data).decode() if data is not None else None
    return files


def persist(data):
    previous=json.loads(PLAN.read_bytes()) if PLAN.exists() else {}
    if previous and previous['owner']!=data['owner']:
        raise ValueError('network settings belong to another installation')
    if data['disable']:
        for path in (UNIT,SYSCTL,PLAN,HELPER):
            path.unlink(missing_ok=True)
        run('systemctl','daemon-reload')
        return
    original=data['before']
    current=inspect(original['interface'])
    changes=data['accepted']
    for group,values in changes.items():
        if any(current['values'][group].get(k)!=v for k,v in values.items()):
            raise ValueError('state changed before confirmation')
    if previous and previous['interface']!=current['interface']:
        raise ValueError('disable old interface settings first')
    if not changes:
        return
    merged=previous.get('changes',{})
    if 'queues' in changes:
        # Removing queues invalidates masks; never resurrect a removed queue at boot.
        merged['affinity']={k:v for k,v in merged.get('affinity',{}).items()
                            if current['values']['affinity'].get(k)==v}
    for group,values in changes.items():
        merged.setdefault(group,{}).update(values)
    plan=dict(interface=current['interface'], driver=current['driver'],owner=data['owner'], changes=merged)
    write(PLAN,json.dumps(plan).encode())
    write(HELPER,base64.b64decode(data['helper']))
    if merged.get('buffers'):
        lines=[f'net.core.{k} = {v}\n' for k,v in sorted(merged['buffers'].items())]
        write(SYSCTL,(MARK+''.join(lines)).encode(),0o644)
    text=MARK+"""[Unit]
Description=Apply reviewed interface settings
After=network-online.target
Wants=network-online.target
[Service]
Type=oneshot
ExecStart=/usr/bin/python3 /var/lib/lazgate/network/network.py boot
[Install]
WantedBy=multi-user.target
"""
    write(UNIT,text.encode(),0o644)
    run('systemctl','daemon-reload')
    run('systemctl','enable',UNIT.name)


def restore(data):
    failed=[]
    before=data['before']
    if not data['disable']:
        for k in ('queues','offloads','coalesce','napi','affinity','buffers'):
            if k not in data['changes'] and not (k=='affinity' and 'queues' in data['changes']):
                continue
            try:
                change(before['interface'],k,before['values'][k])
            except Exception:
                failed.append(k)
    if data.get('committing'):
        optional('systemctl','disable',UNIT.name)
        for p,body in data['files'].items():
            if body is None:
                Path(p).unlink(missing_ok=True)
            else:
                write(Path(p),base64.b64decode(body),0o644 if Path(p) in (UNIT,SYSCTL) else 0o600)
        run('systemctl','daemon-reload')
        if data['enabled']:
            run('systemctl','enable',UNIT.name)
    if failed:
        raise RuntimeError('restoration incomplete: '+','.join(failed))


def boot():
    plan=json.loads(PLAN.read_bytes())
    name=plan['interface']
    if not physical(name) or inspect(name)['driver']!=plan['driver']:
        print('Configured interface missing or incompatible. Skipped.')
        return
    changes=plan['changes']
    changes.pop('buffers',None)
    if changes.get('queues',{}).get('combined',1)>inspect(name)['max_queues'] and 'queues' in changes:
        print('Configured queues unavailable. Skipped.')
        return
    try:
        _,warnings=apply_groups(inspect(name),changes)
    except ValueError:
        print('Incompatible settings. Skipped.')
        return
    if warnings:
        print('Unsupported settings:',warnings)


def timer(op):
    return 'lazgate-network-'+op


def save(data):
    write(PENDING,json.dumps(data).encode())


def finish(data,status):
    op=data['operation']
    write(ROOT/'last.json',json.dumps(dict(operation=op,status=status,warnings=data.get('warnings',[]))).encode())
    PENDING.unlink()
    (ROOT/('worker-'+op+'.py')).unlink(missing_ok=True)


def execute(action,op,request):
    if action=='inspect':
        info=inspect(request.get('interface',''))
        size=request.get('buffer',0)
        if size and 'values' in info:
            # Linux reports twice the effective requested amount for bookkeeping.
            with socket.socket(socket.AF_INET,socket.SOCK_DGRAM) as probe:
                info['socket']={'requested':size}
                for key,option in [('receive',socket.SO_RCVBUF),('send',socket.SO_SNDBUF)]:
                    probe.setsockopt(socket.SOL_SOCKET,option,size)
                    info['socket'][key]=probe.getsockopt(socket.SOL_SOCKET,option)//2
        info['pending']=PENDING.exists()
        if PLAN.exists():
            info['active']=json.loads(PLAN.read_bytes())['changes']
        return info
    if action=='boot':
        boot()
        return {}
    if str(uuid.UUID(op))!=op:
        raise ValueError('invalid operation')
    if action=='begin':
        before=inspect(request['interface'])
        if 'values' not in before or before!=request['snapshot']:
            raise ValueError('network has changed')
        if not request.get('confirmed') or PENDING.exists():
            raise ValueError('unconfirmed or busy')
        ROOT.mkdir(mode=0o700,parents=True,exist_ok=True)
        if ROOT.is_symlink() or ROOT.stat().st_uid or ROOT.stat().st_mode & 0o077:
            raise ValueError('unsafe network state directory')
        owner=str(uuid.UUID(request['owner']))
        if (Path('/var/lib/lazgate-provisioning/owners/lazgate-shoes-agent').read_text().strip()!=owner
                or PLAN.exists() and json.loads(PLAN.read_bytes())['owner']!=owner):
            raise ValueError('incorrect installation')
        changes=request.get('changes',{})
        validate(before,changes)
        helper=request['helper']
        script=ROOT/('worker-'+op+'.py')

        data=dict(operation=op,owner=owner,before=before,changes=changes,disable=request.get('disable',False),
                  enabled=optional('systemctl','is-enabled',UNIT.name).strip()=='enabled',
                  files=active_files(),helper=helper,deadline=time.monotonic()+120)
        if HELPER.exists() and not PLAN.exists():
            raise ValueError('unmanaged helper')
        if not PLAN.exists() and any(p.exists() for p in (UNIT,SYSCTL)):
            raise ValueError('unmanaged configuration')
        write(script,base64.b64decode(helper))
        save(data)
        try:
            run('systemd-run','--unit='+timer(op),'--on-active=120s','--timer-property=AccuracySec=1s',
                '/usr/bin/python3',str(script),'rollback',op)
        except Exception:
            finish(data,'not-armed')
            raise
        run('systemd-run','--collect','--unit='+timer(op)+'-apply','--property=RuntimeMaxSec=85s',
            '/usr/bin/python3',str(script),'apply',op)
        return dict(status='armed')
    if not PENDING.exists():
        receipt=json.loads((ROOT/'last.json').read_bytes())
        if receipt['operation']!=op:
            raise ValueError('wrong operation')
        return receipt
    data=json.loads(PENDING.read_bytes())
    if data['operation']!=op:
        raise ValueError('another operation is active')
    if action=='rollback':
        restore(data)
        finish(data,'restored')
        return dict(status='restored')
    if action=='apply':
        if data['deadline']-time.monotonic()<90:
            raise ValueError('expired')
        try:
            if data['disable']:
                data['accepted'],data['warnings']={},[]
            else:
                data['accepted'],data['warnings']=apply_groups(data['before'],data['changes'])
            save(data)
        except Exception:
            restore(data)
            finish(data,'restored')
            raise
        return dict(status='applied')
    if action=='status':
        return dict(status='applied' if 'accepted' in data else 'pending',warnings=data.get('warnings',[]))
    if action!='commit' or 'accepted' not in data or data['deadline']-time.monotonic()<15:
        raise ValueError('cannot confirm')
    data['committing']=True
    save(data)
    if data['disable'] and data['enabled']:
        run('systemctl','disable',UNIT.name)
    persist(data)
    finish(data,'confirmed')
    optional('systemctl','stop',timer(op)+'.timer')
    return dict(status='confirmed',warnings=data['warnings'],actual=inspect(data['before']['interface']))


if __name__=='__main__':
    os.umask(0o077)
    action=sys.argv[1]
    if action=='inspect':
        print(json.dumps(execute('inspect', '', json.loads(base64.b64decode(sys.argv[3])))))
        sys.exit(0)
    lock=os.open(LOCK,os.O_CREAT|os.O_RDWR|os.O_NOFOLLOW,0o600)
    st=os.fstat(lock)
    if not stat.S_ISREG(st.st_mode) or st.st_uid or stat.S_IMODE(st.st_mode)!=0o600:
        raise ValueError('unsafe lock')
    fcntl.flock(lock,fcntl.LOCK_EX)
    print(json.dumps(execute(action,sys.argv[2] if len(sys.argv)>2 else '',
                             json.loads(base64.b64decode(sys.argv[3])) if len(sys.argv)>3 else {})))
