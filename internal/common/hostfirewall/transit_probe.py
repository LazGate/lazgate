"""Observe both legs of a forwarded exchange without changing the host network."""
import contextlib
import os
import pathlib
import re
import stat
import ipaddress
import json
import select
import subprocess
import socket
import sys
import time


def local_awg_clients(routes):
    """Use a resident client only when both WireGuard public keys identify the peer."""
    jobs = []
    deadline = time.monotonic() + 2
    def read(*args):
        timeout = deadline-time.monotonic()
        if timeout <= 0:
            raise TimeoutError()
        return subprocess.check_output(args, text=True, timeout=min(.5,timeout), stderr=subprocess.DEVNULL).strip()
    try:
        for inside, outside, network in sorted(routes, key=str):
            if inside != 'awg0':
                continue
            server_key = read('awg','show',inside,'public-key')
            peers = set(read('awg','show',inside,'peers').splitlines())
            for ns in json.loads(read('ip','-j','netns','list')):
                name = ns['name']
                if not re.fullmatch(r'[A-Za-z0-9_][A-Za-z0-9_.-]{0,62}', name):
                    continue
                try:
                    prefix = ['ip','netns','exec',name]
                    links = read(*prefix,'awg','show','all','peers').splitlines()
                    for row in links:
                        dev, key = row.split()
                        if key != server_key or read(*prefix,'awg','show',dev,'public-key') not in peers:
                            continue
                        address_info = json.loads(read('ip','-n',name,'-j','addr','show','dev',dev))
                        for addr in address_info[0]['addr_info']:
                            if ipaddress.ip_address(addr['local']) not in network:
                                continue
                            target = '1.1.1.1' if network.version==4 else '2606:4700:4700::1111'
                            jobs.append(prefix+['ping','-'+str(network.version),'-n','-c','3','-i','0.4',
                                                '-w','5','-I',addr['local'],target])
                except (ValueError, KeyError, subprocess.SubprocessError):
                    continue
    except (OSError, ValueError, KeyError, subprocess.SubprocessError):
        pass
    return jobs


def route_clients(routes):
    # A controlled peer namespace may carry a real VPN interface. Never create
    # a peer, change a route or run commands from a profile.
    path = pathlib.Path('/etc/lazgate-probes/routes.json')
    if not os.path.lexists(path):
        return [(cmd, False) for cmd in local_awg_clients(routes)]
    parent, item = path.parent.lstat(), path.lstat()
    if (not stat.S_ISDIR(parent.st_mode) or parent.st_uid or parent.st_mode & 0o022 or
            not stat.S_ISREG(item.st_mode) or item.st_uid or item.st_mode & 0o077):
        raise ValueError('Unsafe VPN route verification profile')
    commands = []
    remaining = set(routes)
    for profile in json.loads(path.read_text()):
        net = ipaddress.ip_network(profile['source'])
        if (profile['input'], profile['output'], net) not in routes:
            continue
        ns, address, target = profile['namespace'], ipaddress.ip_address(profile['address']), ipaddress.ip_address(profile['target'])
        if (not re.fullmatch(r'[A-Za-z0-9_][A-Za-z0-9_.-]{0,62}', ns) or address not in net
                or target.version != net.version or target.is_multicast or target.is_unspecified):
            raise ValueError('Invalid VPN route verification profile')
        remaining.discard((profile['input'],profile['output'],net))
        commands.append((['ip','netns','exec',ns,'ping','-'+str(net.version),'-n','-c','3','-i','0.4',
                         '-w','5','-I',str(address),str(target)], True))
    return commands + [(cmd, False) for cmd in local_awg_clients(remaining)]


@contextlib.contextmanager
def generate_traffic(routes, native):
    clients = []
    try:
        commands = route_clients(routes) if routes else []
        if native:
            commands.append(([sys.executable,'-I','-c',NATIVE_PROBE,json.dumps(native)], True))
        for command, required in commands:
            clients.append((subprocess.Popen(command, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL), required))
        yield
        for client, required in clients:
            if client.wait(timeout=10) and required:
                raise RuntimeError('Active VPN route exchange failed')
    finally:
        for client, _ in clients:
            if client.poll() is None:
                client.kill()
            client.wait()


def verify(entries, seconds, native=None):
    end = time.monotonic() + seconds
    pending = {(r['input_interface'], r['output_interface'], ipaddress.ip_network(r['source']))
               for r in entries if r['direction'] == 'routed'}
    listeners = {(e['family'], e['port'], ipaddress.ip_network(e['destination']) if e.get('destination') else None)
                 for e in entries if e['direction'] == 'incoming'}
    local = {ipaddress.ip_address(a['local']) for link in json.loads(subprocess.check_output(['ip','-j','address']))
             for a in link.get('addr_info', [])}
    seen, exchanges, inbound = {}, {}, {}
    with socket.socket(socket.AF_PACKET, socket.SOCK_DGRAM, socket.htons(3)) as sock, generate_traffic(pending,native):
        while (pending or listeners) and time.monotonic() < end:
            if not select.select([sock], [], [], max(0, end-time.monotonic()))[0]:
                break
            data, addr = sock.recvfrom(128)
            dev = addr[0]
            info = packet(data)
            if info is None or dev == 'lo':
                continue
            family, proto, src, dst, sport, dport, sig, hop_limit = info
            outgoing = addr[2] == socket.PACKET_OUTGOING
            if proto == 17:
                host, port, peer, peerport = (src,sport,dst,dport) if outgoing else (dst,dport,src,sport)
                if host in local and peer not in local:
                    for listener in tuple(listeners):
                        version, expected, network = listener
                        if version != family or expected != port or (network and host not in network):
                            continue
                        flow = (listener,host,peer,peerport)
                        if outgoing and flow in inbound:
                            listeners.remove(listener)
                        elif not outgoing:
                            if len(inbound) >= 8192: inbound.clear()
                            inbound[flow] = True
            for route in tuple(pending):
                inside, outside, network = route
                if family != network.version or dev not in (inside, outside):
                    continue
                inner = dev == inside
                reverse = outgoing if inner else not outgoing
                client, remote, cport, rport = (dst, src, dport, sport) if reverse else (src, dst, sport, dport)
                if inner and client not in network:
                    continue
                # Source NAT can rewrite the client address and port. Match the
                # remote tuple, transport signature and the router's hop decrement.
                token = (route, reverse, remote, proto, rport, sig, hop_limit + int(outgoing))
                previous = seen.pop(token, None)
                now = time.monotonic()
                if previous is None or previous[0] == inner or now - previous[1] > 1:
                    if len(seen) >= 8192:
                        seen.clear()
                    seen[token] = (inner, now, client, cport)
                    continue
                if not inner:
                    client, cport = previous[2:]
                flow = (route, client, cport, remote, rport, proto)
                if reverse and flow in exchanges:
                    pending.remove(route)
                elif not reverse:
                    if len(exchanges) >= 8192:
                        exchanges.clear()
                    exchanges[flow] = reverse
    if pending or listeners:
        paths = ', '.join(sorted(f'{net} {src} → {dst}' for src, dst, net in pending))
        ports = ', '.join(sorted(f'IPv{family} UDP/{port}' for family, port, _ in listeners))
        print('UNVERIFIED ' + ', '.join(x for x in (paths, ports) if x))
        return
    print('VERIFIED')


if __name__ == '__main__':
    verify(json.loads(sys.argv[1]), int(sys.argv[2]), json.loads(sys.argv[3]) if len(sys.argv)>3 else None)
