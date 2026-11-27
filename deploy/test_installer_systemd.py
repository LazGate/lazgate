#!/usr/bin/env python3
"""Opt-in smoke test INSIDE a disposable systemd container; see dual-installation report.

/fixture contains current laz, lazgate-installer, caddy and install-server.sh.
Only release download and public ACME are replaced with local fixtures.
Never execute on a user VPS: this installs real services/users in /opt/lazgate.
"""
import json
import os
from pathlib import Path
import pty
import select
import subprocess
import sys
import time
import urllib.error
import urllib.request

def main():
    assert os.environ.get('LAZ_INSTALLER_LAB') == '1' and Path('/.dockerenv').exists(), 'Disposable container only'
    STATE = Path('/var/lib/lazgate-installer')
    FIXTURE = Path('/fixture')
    assert not Path('/opt/lazgate').exists(), 'Clean container required'
    with open('/etc/hosts', 'a') as f:
        f.write('\n127.0.0.1 panel.localhost\n')


    def wait(fn, seconds=180):
        end = time.monotonic() + seconds
        while time.monotonic() < end:
            result = fn()
            if result:
                return result
            time.sleep(.2)
        raise AssertionError('Timed out')


    def fixture(runtime):
        native = runtime / 'native.sh'
        native.rename(runtime / 'native-real.sh')
        native.write_text('''#!/bin/bash
    set -eu
    case "$1" in
     download)
      mkdir -p "$LAZ_INSTALLER_STATE/downloads"
      cp /fixture/laz "$LAZ_INSTALLER_STATE/downloads/laz-linux-arm64"
      cp /fixture/caddy "$LAZ_INSTALLER_STATE/downloads/caddy"
      printf 'domain=panel.localhost\\nversion=v0.0.0\\nbase=https://example.test/releases/v0.0.0\\nartifact=laz-linux-arm64\\nshared_caddy=0\\n' > "$LAZ_INSTALLER_STATE/plan"
      exit;;
     services)
      if [ -e /fixture/fail-once ]; then
       rm /fixture/fail-once
       echo 'Injected service failure; retry the same operation.' > "$LAZ_INSTALLER_STATE/error.txt"
       exit 1
      fi;;
     health) export CURL_CA_BUNDLE=/opt/lazgate/caddy/data/caddy/pki/authorities/local/root.crt;;
    esac
    bash "$(dirname "$0")/native-real.sh" "$1"
    if [ "$1" = files ]; then
     sed -i '/panel.localhost {/a\\  tls internal' /opt/lazgate/caddy-sites/lazgate.caddy
     sed -i '/panel.localhost {/a\\  tls internal' "$LAZ_INSTALLER_STATE/downloads/lazgate.caddy"
    fi
    ''')


    def state():
        try:
            return json.loads((STATE / 'state.json').read_text())
        except FileNotFoundError:
            return {}


    mode = sys.argv[1]
    if mode == 'web':
        process = subprocess.Popen([str(FIXTURE / 'lazgate-installer')], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        wait(lambda: (STATE / 'access.json').exists())
        fixture(next(STATE.glob('runtime-*')))
        access = json.loads((STATE / 'access.json').read_text())
        base = 'http://127.0.0.1:' + str(access['port'])
        session = ''
        def api(path, body=None):
            data = None if body is None else json.dumps(body).encode()
            request = urllib.request.Request(base + '/api/' + path, data=data, headers={
                'Origin': base, 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + session})
            with urllib.request.urlopen(request, timeout=120) as response:
                return json.load(response)
        session = api('session', {'secret': access['secret']})['session']
        config = api('state')['config'] | {'domain': 'panel.localhost', 'name': 'Console/Web smoke', 'timezone': 'Europe/Moscow'}
        checked = api('check', config)
        assert not checked['fields'] and all(c['level'] != 'error' for c in checked['checks']), checked
        (FIXTURE / 'fail-once').touch()
        api('start', checked['config'])
        # Another interface must not change config or start a second operation.
        competing = subprocess.run(['python3', str(next(STATE.glob('runtime-*')) / 'runner.py'), 'run'], capture_output=True)
        assert competing.returncode and b'already running' in competing.stderr
        wait(lambda: state().get('status') == 'error')
        before = api('state')
        assert before['steps'][4]['status'] == 'error'
        # Reopening a browser obtains the same checkpoint under a fresh session.
        session = api('session', {'secret': access['secret']})['session']
        assert api('state') == before
        api('start', config)
        wait(lambda: state().get('status') in ('done', 'error'))
        assert state()['status'] == 'done', state()['steps']
        assert all(s['status'] == 'done' for s in api('state')['steps'])
        api('finish', {})
        process.wait(timeout=10)
    elif mode == 'console':
        master, slave = pty.openpty()
        def terminal():
            os.setsid()
            import fcntl, termios
            fcntl.ioctl(slave, termios.TIOCSCTTY, 0)
        process = subprocess.Popen(['sh', str(FIXTURE / 'install-server.sh')], stdin=slave, stdout=slave, stderr=slave, preexec_fn=terminal)
        os.close(slave)
        wait(lambda: list(STATE.glob('console-runtime.*/native.sh')))
        fixture(next(STATE.glob('console-runtime.*')))
        os.write(master, 'panel.localhost\nConsole/Web smoke\nEurope/Moscow\nyes\n'.encode())
        transcript = bytearray()
        end = time.monotonic() + 180
        while process.poll() is None and time.monotonic() < end:
            if select.select([master], [], [], .5)[0]:
                try:
                    transcript.extend(os.read(master, 65536))
                except OSError:
                    break
        process.wait(timeout=10)
        os.close(master)
        assert process.returncode == 0 and state()['status'] == 'done', transcript.decode(errors='replace')
        assert 'Название сервиса'.encode() in transcript
        assert state()['result']['invite']['Code'].encode() in transcript
        ports = subprocess.check_output(['ss', '-Hltn']).decode()
        assert not any(f':{p} ' in ports for p in range(18089, 18094))
    else:
        raise AssertionError('web or console required')

    saved = state()
    assert saved['config']['name'] == 'Console/Web smoke'
    assert saved['config']['timezone'] == 'Europe/Moscow'
    assert saved['config']['telemetry_retention_days'] == 14
    assert saved['result']['healthy']
    assert (STATE / 'state.json').stat().st_mode & 0o777 == 0o600
    assert Path('/opt/lazgate/.env').stat().st_mode & 0o777 == 0o600
    assert Path('/opt/lazgate/data/bootstrap-invite.json').stat().st_mode & 0o777 == 0o600
    journal = subprocess.check_output(['journalctl', '-u', 'lazgate', '-u', 'lazgate-caddy', '--no-pager'])
    log = (STATE / 'diagnostic.private.log').read_bytes()
    invite = saved['result']['invite']['Code'].encode()
    assert invite not in journal and invite not in log
    env = dict(line.split('=', 1) for line in Path('/opt/lazgate/.env').read_text().splitlines() if '=' in line)
    key = env['LAZ_SECRET_KEY'].encode()
    assert key not in journal and key not in log
    if mode == 'console':
        assert key not in transcript
    subprocess.run(['curl', '-fsS', 'http://127.0.0.1:8088/healthz'], check=True, stdout=subprocess.DEVNULL)
    print(mode + ': real systemd services, private invitation, shared state and health checks passed (fixture downloads / local TLS).')


if __name__ == "__main__":
    main()
