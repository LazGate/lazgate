"""Exercise the real native phases with isolated paths and mocked OS commands."""
import hashlib
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest

ENGINE = Path(__file__).resolve().parents[1] / 'internal/installer/native.sh'

class EngineTest(unittest.TestCase):
    def test_files_retry_preserves_secret_and_shared_caddy(self):
        for shared in (False, True):
            with self.subTest(shared=shared), tempfile.TemporaryDirectory() as temp:
                base = Path(temp)
                root = base / 'opt'
                state = base / 'state'
                units = base / 'units'
                for path in (root / 'caddy-sites', state / 'downloads', units):
                    path.mkdir(parents=True)
                (root / '.lazgate-installation').write_text('native-v1\n')
                config = '{\n  servers {\n    protocols h1 h2\n  }\n}\nimport ' + str(root) + '/caddy-sites/*.caddy\n'
                if shared:
                    (root / 'bin').mkdir()
                    (root / 'bin/caddy').write_text('existing caddy')
                    (root / 'Caddyfile').write_text(config)
                    (root / 'caddy-sites/hysteria.caddy').write_text('http://vpn.example.test {\n respond ok\n}\n')
                (state / 'plan').write_text(f'shared_caddy={int(shared)}\ndomain=panel.example.test\nversion=v1.2.3\nbase=https://github.com/ro-gri/lazgate/releases/download/v1.2.3\nartifact=laz-linux-amd64\n')
                for name in ('laz-linux-amd64', 'caddy', 'lazgate-updater-linux-amd64'):
                    (state / 'downloads' / name).write_text('verified binary')
                source = ENGINE.read_text()
                bridge = (ENGINE.parent / 'update-service.sh').read_text()
                source = source.replace('LAZGATE_UPDATE_ASSETS="$tmp" bash "$(dirname "$0")/update-service.sh"', '(\nexport LAZGATE_UPDATE_ASSETS="$tmp"\n' + bridge + '\n)')
                # Privileged lifecycle boundaries have separate root-container tests.
                source = source.replace('source "$(dirname "$0")/host-lock.sh"', ':')
                source = source.replace('/bin/sh "$(dirname "$0")/caddy-uninstall.sh" prepare "$(dirname "$0")/caddy-uninstall.sh"', ':')
                settings = '{"name":"Мой VPN", "telemetry_retention_days":7, "blank_page_html":"<h1>Private</h1>"}'
                (state / 'initial-settings.json').write_text(settings)
                source = source.replace('[[ $(uname -s) == Linux && -d /run/systemd/system ]]', '[[ true ]]')
                source = source.replace('/opt/lazgate', str(root)).replace('/etc/systemd/system', str(units))
                mocks = r'''
id() { if [[ ${1:-} == -u ]]; then echo 0; else return 1; fi; }
stat() { echo 0; }
uname() { echo x86_64; }
flock() { :; }
apt-get() { :; }
find() { if [[ "$*" == *"-perm /022 -print" ]]; then :; else command find "$@"; fi; }
useradd() { :; }
chown() { :; }
runuser() { :; }
systemctl() { :; }
install() {
 local args=()
 while [[ $# -gt 0 ]]; do case $1 in -o|-g) shift 2;; *) args+=("$1"); shift;; esac; done
 command install "${args[@]}"
}
'''
                # Keep strict shell flags and the actual engine; only replace OS boundaries.
                source = source.replace('umask 077', 'umask 077\n' + mocks)
                env = dict(os.environ, LAZ_INSTALLER_STATE=str(state), LAZ_DOMAIN='panel.example.test', LAZ_NAME='LazGate', LAZ_TIMEZONE='UTC', LAZ_INSTALLER_RELEASE='v1.2.3')
                def phase(name):
                    result = subprocess.run(['bash', '-s', '--', name], input=source, text=True, capture_output=True, env=env)
                    self.assertEqual(result.returncode, 0, result.stderr)
                phase('files')
                self.assertEqual((root / 'initial-settings.json').read_text(), settings)
                self.assertIn('LAZ_INITIAL_SETTINGS_FILE=', (root / '.env').read_text())
                self.assertIn('LAZ_TRUSTED_PROXY_CIDRS=127.0.0.1/32,::1/128', (root / '.env').read_text())
                route = (root / 'caddy-sites/lazgate.caddy').read_text()
                self.assertIn('header_up X-Forwarded-For {http.request.remote.host}', route)
                self.assertIn('header_up X-Forwarded-Proto {http.request.scheme}', route)
                before = {p: hashlib.sha256(p.read_bytes()).hexdigest() for p in (root / '.env', root / 'keys/agent-grpc.key', root / 'keys/agent-grpc.crt')}
                phase('files')
                self.assertEqual(before, {p: hashlib.sha256(p.read_bytes()).hexdigest() for p in before})
                self.assertIn('LAZ_BOOTSTRAP_INVITE_FILE=', (root / '.env').read_text())
                self.assertEqual((root / '.env').stat().st_mode & 0o777, 0o600)
                self.assertEqual((root / 'Caddyfile').read_text(), config)
                if shared:
                    self.assertEqual((root / 'bin/caddy').read_text(), 'existing caddy')
                    self.assertTrue((root / 'caddy-sites/hysteria.caddy').exists())
                phase('services')
                # Recover the owned panel route removed on a failed reload.
                (root / 'caddy-sites/lazgate.caddy').unlink()
                phase('services')
                self.assertTrue((root / 'caddy-sites/lazgate.caddy').exists())
                self.assertIn('ReadWritePaths=', (units / 'lazgate.service').read_text())
                self.assertTrue((root / 'bin/lazgate-updater').exists())
                self.assertIn('Group=root', (units / 'lazgate-updater.service').read_text())
                for name in ('lazgate.service', 'lazgate-updater.service'):
                    self.assertIn(f'EnvironmentFile={root}/.env', (units / name).read_text().splitlines())

if __name__ == '__main__':
    unittest.main()
