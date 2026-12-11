"""Use the installed VPN clients with dedicated verification credentials, if available."""
import concurrent.futures
import ipaddress
import json
import os
import pathlib
import stat
import subprocess
import socket
import signal
import tempfile
import time
import sys

ROOT = pathlib.Path('/etc/lazgate-probes')


def protected(name):
    path = ROOT / name
    if not os.path.lexists(path):
        return None
    directory = ROOT.lstat()
    info = path.lstat()
    if (not stat.S_ISDIR(directory.st_mode) or directory.st_uid or directory.st_mode & 0o022
            or not stat.S_ISREG(info.st_mode) or info.st_uid or info.st_mode & 0o077):
        raise ValueError('Unsafe VPN verification credentials')
    return path


def hysteria_udp(cfg, path):
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as reservation:
        reservation.bind(('127.0.0.1', 0))
        port = reservation.getsockname()[1]
    client = {k: cfg[k] for k in ('server', 'auth', 'tls', 'obfs', 'transport', 'quic') if k in cfg}
    target = '1.1.1.1:53' if path.endswith('/4') else '[2606:4700:4700::1111]:53'
    client['udpForwarding'] = [{'listen': '127.0.0.1:' + str(port), 'remote': target}]
    with tempfile.TemporaryFile(mode='w+', dir='/run') as config, tempfile.TemporaryDirectory(dir='/run') as directory:
        json.dump(client, config)
        config.flush()
        config.seek(0)
        # Viper selects its parser from the extension. Keep the actual credentials
        # on an unnamed descriptor, including if verification is interrupted.
        filename = pathlib.Path(directory)/'client.json'
        filename.symlink_to('/proc/self/fd/' + str(config.fileno()))
        child = subprocess.Popen(['timeout', '--foreground', '-k', '1', '10', '/usr/local/bin/hysteria', 'client', '-c', str(filename)],
                                 pass_fds=(config.fileno(),), start_new_session=True,
                                 stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        try:
            with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
                sock.settimeout(.4)
                sock.connect(('127.0.0.1', port))
                nonce = os.urandom(2)
                query = nonce + bytes.fromhex('01000001000000000000076578616d706c6503636f6d0000010001')
                end = time.monotonic() + 8
                while child.poll() is None and time.monotonic() < end:
                    try:
                        sock.send(query)
                        reply = sock.recv(4096)
                        if len(reply) >= 12 and reply[:2] == nonce and reply[2] & 128:
                            return True
                    except (TimeoutError, ConnectionRefusedError, socket.timeout):
                        time.sleep(.1)
            return False
        finally:
            try:
                os.killpg(child.pid, signal.SIGKILL)
            except ProcessLookupError:
                pass
            child.wait()


def main(plan):
    component = plan['component']
    profile = protected('masque.json' if component == 'masque' else 'hysteria.json')
    if not profile and plan.get('auth', True):
        print('UNAVAILABLE')
        return
    jobs = []
    secret = None
    if component == 'masque':
        opts = json.loads(profile.read_text()) if profile else {}
        endpoint = opts.get('server_name')
        if not endpoint and not plan['auth'] and plan.get('certificate'):
            # No client account is needed for an open listener, but its public
            # certificate may identify a DNS name rather than the local bind IP.
            san = subprocess.check_output(['openssl','x509','-in',plan['certificate'],'-noout',
                                           '-ext','subjectAltName'], text=True, timeout=2)
            names = [name.strip()[4:] for name in ','.join(san.splitlines()[1:]).split(',')
                     if name.strip().startswith('DNS:') and '*' not in name]
            endpoint = next(iter(names), None)
        endpoint = endpoint or plan['address']
        if not endpoint or endpoint.startswith('-') or '/' in endpoint:
            raise ValueError('Invalid MASQUE verification endpoint')
        if ':' in endpoint:
            endpoint = '[' + endpoint + ']'
        base = ['/usr/local/bin/laz-masque-probe', endpoint + ':' + str(plan['port']),
                '--transport', plan['transport'], '--resolve', plan['address'], '--timeout', '5']
        if plan['auth']:
            if plan['auth_mode'] == 'client_cert':
                enrollment = protected('masque-enrollment.json')
                if not enrollment:
                    raise ValueError('Missing MASQUE verification enrollment')
                base += ['--client-config', str(enrollment)]
            else:
                base += ['--username', opts['username'], '--password-stdin']
                secret = (opts['password'] + '\n').encode()
        if plan['auth_mode'] != 'client_cert' and protected('masque-ca.pem'):
            base += ['--ca-cert', str(ROOT/'masque-ca.pem')]
        for path in plan['checks']:
            kind, family = path.split('/')
            ip = '1.1.1.1' if family == '4' else '2606:4700:4700::1111'
            standard = {'address': ip, 'port': 443 if kind == 'tcp' else 53,
                        'mode': 'tls' if kind == 'tcp' else 'dns'}
            targets = opts.get('targets', {}).get(path, [standard])
            if not isinstance(targets, list) or not 1 <= len(targets) <= 8:
                raise ValueError('Invalid verification targets')
            for target in targets:
                address = ipaddress.ip_address(target['address'])
                port, mode = target['port'], target['mode']
                if (str(address.version) != family or not isinstance(port, int) or not 1 <= port <= 65535 or
                        mode not in ('echo', standard['mode'])):
                    raise ValueError('Invalid verification target')
                destination = (str(address) if family == '4' else '[' + str(address) + ']') + ':' + str(port)
                args = {'tcp': ['--skip-udp'], 'udp': ['--skip-tcp'],
                        'ip': ['--skip-tcp', '--skip-udp', '--connect-ip']}[kind]
                jobs.append((path, base + args + ['--' + kind + '-target', destination, '--' + kind + '-mode', mode]))
    else:
        cfg = json.loads(profile.read_text())
        host = plan['address']
        local = ('[' + host + ']' if ':' in host else host) + ':' + str(plan['port'])
        if cfg.get('server') != local or not cfg.get('tls', {}).get('sni') or cfg.get('tls', {}).get('insecure'):
            raise ValueError('Hysteria verification must use the installed listener and verified TLS')
        for path in plan['checks']:
            if path.startswith('udp/'):
                jobs.append((path, None))
                continue
            target = '1.1.1.1:443' if path.endswith('/4') else '[2606:4700:4700::1111]:443'
            jobs.append((path, ['/usr/local/bin/hysteria', '-c', str(profile), 'ping', target]))

    def run(job):
        path, args = job
        try:
            if args is None:
                return None if hysteria_udp(cfg, path) else path
            ok = subprocess.run(args, input=secret or b'', stdout=subprocess.DEVNULL,
                                stderr=subprocess.DEVNULL, timeout=9).returncode == 0
        except (OSError, subprocess.TimeoutExpired):
            ok = False
        return path if not ok else None

    if len(jobs) > 16:
        raise ValueError('Too many VPN verification targets')
    with concurrent.futures.ThreadPoolExecutor(max_workers=min(16, max(1,len(jobs)))) as pool:
        failed = [path for path in pool.map(run, jobs) if path]
    if failed:
        raise SystemExit('VPN verification failed: ' + component + ' ' + ', '.join(failed))
    print('VERIFIED')


if __name__ == '__main__':
    try:
        main(json.loads(sys.argv[1]))
    except (OSError, KeyError, ValueError, TypeError):
        raise SystemExit('Invalid or unavailable VPN verification configuration')
