"""When there is no verification account, only count data on actual relay sockets."""
import ipaddress
import json
import os
from pathlib import Path
import select
import socket
import sys
import time


def endpoint(raw):
    address, port = raw.split(':')
    data = bytes.fromhex(address)
    if sys.byteorder == 'little':
        data = b''.join(data[i:i+4][::-1] for i in range(0,len(data),4))
    ip = ipaddress.ip_address(data)
    return getattr(ip, "ipv4_mapped", None) or ip, int(port,16)


def relays(proc, pending):
    owned = set()
    for fd in (proc/'fd').iterdir():
        try:
            target = os.readlink(fd)
        except FileNotFoundError:
            continue
        if target.startswith('socket:['):
            owned.add(target[8:-1])
    sockets = {}
    for proto in sorted({kind.split('/')[0] for kind in pending}):
        rows = []
        bound = set()
        for suffix in ('', '6'):
            table = proc/'net'/(proto + suffix)
            if not table.exists():
                continue
            for line in table.read_text().splitlines()[1:]:
                fields = line.split()
                if fields[9] not in owned:
                    continue
                local = endpoint(fields[1])
                if fields[3] in ('0A','07'):
                    bound.add(local[1])
                elif fields[3] == '01':
                    rows.append((local,endpoint(fields[2]),fields[9]))
        for local, remote, inode in rows:
            # Exclude accepted listener connections, local control and DNS lookups.
            if local[1] in bound or remote[0].is_loopback or remote[1] in (0,53):
                continue
            kind = proto + '/' + str(remote[0].version)
            if kind in pending:
                sockets[(kind,local,remote)] = inode
    return sockets


def verify(pid, pending):
    proc = Path('/proc')/str(pid)
    until = time.monotonic()+12
    refresh = 0
    sent = set()
    with socket.socket(socket.AF_PACKET,socket.SOCK_DGRAM,socket.htons(3)) as sock:
        while pending and time.monotonic()<until:
            if time.monotonic()>=refresh:
                connections=relays(proc,pending)
                sent.intersection_update(connections.values())
                refresh=time.monotonic()+.25
            if not select.select([sock],[],[],.2)[0]:
                continue
            data,addr=sock.recvfrom(256)
            info=packet(data)
            if info is None or addr[0]=='lo':
                continue
            family,proto,src,dst,sport,dport,_,_=info
            if proto not in (6,17):
                continue
            if proto==6:
                # Pure TCP acknowledgements do not prove application data.
                offset=(data[0]&15)*4 if family==4 else 40
                if family==6 and data[6]!=6:
                    continue
                if len(data)<=offset+((data[offset+12]>>4)*4):
                    continue
            kind=('tcp' if proto==6 else 'udp')+'/'+str(family)
            outgoing=addr[2]==socket.PACKET_OUTGOING
            local,remote=((src,sport),(dst,dport)) if outgoing else ((dst,dport),(src,sport))
            inode=connections.get((kind,local,remote))
            if inode is None:
                continue
            if outgoing:
                sent.add(inode)
            elif inode in sent:
                pending.discard(kind)
    if pending:
        print('UNVERIFIED MASQUE CONNECT '+', '.join(sorted(pending)))
    else:
        print('VERIFIED')


verify(int(sys.argv[1]),set(json.loads(sys.argv[2])))
