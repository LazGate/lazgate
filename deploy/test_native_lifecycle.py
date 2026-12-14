"""Exercise deploy scripts in a temporary filesystem, without root/systemd."""
import os
import json
import uuid
import re
import shutil
from pathlib import Path
import subprocess
import tempfile
import unittest


DEPLOY = Path(__file__).resolve().parent
ENGINE = DEPLOY.parent / "internal/installer/native.sh"


class NativeLifecycleTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.base = Path(self.temp.name)
        self.root = self.base / "opt/lazgate"
        self.units = self.base / "units"
        self.units.mkdir()
        for directory in ("bin", "caddy-sites", "caddy", "data", "keys"):
            (self.root / directory).mkdir(parents=True, exist_ok=True)
        self.config = (
            "{\n  servers {\n    protocols h1 h2\n  }\n}\n"
            f"import {self.root}/caddy-sites/*.caddy\n"
        )
        for name, content in {
            ".lazgate-installation": "native-v1\n",
            "Caddyfile": self.config,
            "bin/caddy": "binary",
            "caddy/certificate": "private TLS data",
            "caddy-sites/hysteria.caddy": "http://vpn.example.com {\n respond ok\n}\n",
        }.items():
            (self.root / name).write_text(content)
        (self.root / "bin/caddy").chmod(0o755)
        self.unit = self.units / "lazgate-caddy.service"
        self.unit.write_text(
            "User=lazgate-caddy\n"
            f"ExecStart={self.root}/bin/caddy run --config {self.root}/Caddyfile --adapter caddyfile\n"
            f"ExecReload={self.root}/bin/caddy reload --config {self.root}/Caddyfile --adapter caddyfile\n"
        )
        self.log = self.base / "commands"
        state = self.base / "state.json"
        state.write_text(json.dumps({"id": str(uuid.uuid4())}))
        state.chmod(0o600)

    def run_script(self, name, **extra_env):
        source = (ENGINE if name == "install.sh" else DEPLOY / name).read_text()
        if name == "install.sh":
            # Run the actual ownership/preflight logic, not downloads or user setup.
            source = (
                'set -Eeuo pipefail\nfail() { echo "$*" >&2; exit 1; }\n'
                'set -- '+extra_env.pop('TEST_PHASE', 'reserve')+'\nLAZ_INSTALLER_STATE='+str(self.base)+'\nLAZ_DOMAIN=panel.example.com\nLAZ_NAME=LazGate\nLAZ_TIMEZONE=UTC\nLAZ_INSTALLER_RELEASE=v1.2.3\nroot=/opt/lazgate'
                + source.split("root=/opt/lazgate", 1)[1].split('safe "$root"; safe "$root/.lazgate-installation"; safe "$sites"\nlock\nexport', 1)[0]
            )
        # Host lock is exercised by the disposable root fixtures; this harness
        # mocks privileged commands and redirects only the ownership filesystem.
        source = source.replace('source "$(dirname "$0")/host-lock.sh"', ":")
        source = source.replace("/run/lazgate-host.lock", str(self.base / "host.lock"))
        source = source.replace("/var/lib/lazgate", str(self.base / "lifecycle"))
        source = source.replace("/opt/lazgate", str(self.root))
        source = source.replace("/etc/systemd/system", str(self.units))
        mocks = r'''
id() {
  if [[ ${1:-} == -u ]]; then echo 0;
  elif [[ ${1:-} == lazgate-caddy && ${CADDY_USER:-1} == 1 ]]; then return 0;
  else return 1; fi
}
stat() { if [[ "$*" == *"%u:%a"* ]]; then echo 0:600; else echo 0; fi; }
install() {
  local args=()
  while [[ $# -gt 0 ]]; do
    case $1 in
      -o|-g) shift 2 ;;
      *) args+=("$1"); shift ;;
    esac
  done
  command install "${args[@]}"
}
find() {
  if [[ "$*" == *"-perm /022 -print" ]]; then
    python3 -c 'import os, sys; p=sys.argv[1]; print(p) if os.stat(p).st_mode & 0o022 else None' "$1"
  else command find "$@"; fi
}
journal_action() { :; }
journal_done() { :; }
flock() { :; }
ss() {
  if [[ ${RACE_ROOT:-0} == 1 ]]; then
    command mkdir -p "$root"
    printf 'other installer\n' >"$root/concurrent"
  fi
}
getent() { return 1; }
userdel() { echo "userdel $*" >>"$LOG"; }
groupdel() { echo "groupdel $*" >>"$LOG"; }
runuser() { echo "validate" >>"$LOG"; [[ ${BAD_VALIDATE:-0} == 0 ]]; }
systemctl() {
  echo "systemctl $*" >>"$LOG"
  case "$*" in
    *FragmentPath*) echo "$UNIT" ;;
    *DropInPaths*) echo "${DROPINS:-}" ;;
    *LoadState*) echo not-found ;;
    "reload lazgate-caddy.service") [[ ${BAD_RELOAD:-0} == 0 ]] ;;
  esac
}
'''
        env = dict(os.environ, LAZ_FORCE="1", LOG=str(self.log), UNIT=str(self.unit), LAZ_INSTALLER_RUNTIME=str(ENGINE.parent), **extra_env)
        return subprocess.run(["bash", "-c", mocks + source], env=env, text=True, capture_output=True)

    def add_app(self):
        for name in ("bin/laz", ".env", "version", "data/db", "keys/key", "caddy-sites/lazgate.caddy"):
            (self.root / name).write_text("app data")
        (self.units / "lazgate.service").write_text("app service")

    def test_successful_preflight_returns_zero_without_reservation(self):
        shutil.rmtree(self.root)
        result = self.run_script("install.sh", CADDY_USER="0", TEST_PHASE="preflight")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(self.root.exists())

    def test_shared_uninstall_and_reinstall_preflight(self):
        self.add_app()
        preserved = {p: p.read_bytes() for p in (
            self.root / "bin/caddy", self.root / "Caddyfile",
            self.root / "caddy-sites/hysteria.caddy", self.root / "caddy/certificate", self.unit,
        )}
        result = self.run_script("uninstall.sh")
        self.assertEqual(result.returncode, 0, result.stderr)
        for path, content in preserved.items():
            self.assertEqual(path.read_bytes(), content)
        for name in ("bin/laz", ".env", "version", "data", "keys", "caddy-sites/lazgate.caddy"):
            self.assertFalse((self.root / name).exists(), name)
        self.assertNotIn("userdel lazgate-caddy", self.log.read_text())
        result = self.run_script("install.sh")
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_validation_failure_restores_route(self):
        self.check_rollback(BAD_VALIDATE="1")

    def test_reload_failure_restores_route(self):
        self.check_rollback(BAD_RELOAD="1")

    def check_rollback(self, **env):
        self.add_app()
        result = self.run_script("uninstall.sh", **env)
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual((self.root / "caddy-sites/lazgate.caddy").read_text(), "app data")
        self.assertTrue((self.root / "data/db").exists())
        self.assertNotIn("disable --now", self.log.read_text())
        self.assertEqual(list((self.root / "caddy-sites").glob(".lazgate-remove.*")), [])

    def test_unshared_uninstall_removes_caddy(self):
        self.add_app()
        (self.root / "caddy-sites/hysteria.caddy").unlink()
        result = self.run_script("uninstall.sh")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(
            {str(p.relative_to(self.root)) for p in self.root.rglob("*")},
            {".lazgate-installation", "caddy-sites", "caddy-sites/.web-lock"},
        )
        self.assertFalse(self.unit.exists())
        self.assertIn("userdel lazgate-caddy", self.log.read_text())
        inode = (self.root / "caddy-sites/.web-lock").stat().st_ino
        result = self.run_script("install.sh", CADDY_USER="0")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual((self.root / "caddy-sites/.web-lock").stat().st_ino, inode)

    def test_unknown_fragment_refuses_uninstall_without_changes(self):
        (self.root / "caddy-sites/hysteria.caddy").rename(self.root / "caddy-sites/other.caddy")
        self.add_app()
        result = self.run_script("uninstall.sh")
        self.assertNotEqual(result.returncode, 0)
        self.assertTrue((self.root / "caddy-sites/other.caddy").exists())
        self.assertTrue((self.root / "data/db").exists())

    def test_refuse_unowned_shared_caddy(self):
        (self.root / ".lazgate-installation").unlink()
        self.assertNotEqual(self.run_script("install.sh").returncode, 0)

    def test_refuse_h3_and_monolithic_config(self):
        for config in (self.config.replace("h1 h2", "h1 h2 h3"), "example.com { respond ok }"):
            (self.root / "Caddyfile").write_text(config)
            self.assertNotEqual(self.run_script("install.sh").returncode, 0)

    def test_refuse_service_override(self):
        self.assertNotEqual(self.run_script("install.sh", DROPINS="override.conf").returncode, 0)

    def test_refuse_remaining_app(self):
        self.add_app()
        self.assertNotEqual(self.run_script("install.sh").returncode, 0)

    def test_uninstall_refuses_unmigrated_shared_config(self):
        self.add_app()
        (self.root / "Caddyfile").write_text("example.com { reverse_proxy 127.0.0.1:8088 }")
        self.assertNotEqual(self.run_script("uninstall.sh").returncode, 0)
        self.assertTrue((self.root / "data/db").exists())

    def test_reinstall_refuses_symlink(self):
        (self.root / "bin/caddy").unlink()
        (self.root / "bin/caddy").symlink_to("/bin/sh")
        self.assertNotEqual(self.run_script("install.sh").returncode, 0)

    def test_exact_worker_root_contract(self):
        worker = (DEPLOY.parent / "internal/common/managedweb/scripts.go").read_text()
        expected = re.search(r"const rootContents = `([^`]+)`", worker).group(1)
        source = ENGINE.read_text()
        function = source.split("caddy_config() {", 1)[1].split("\nEOF\n}", 1)[0] + "\nEOF"
        result = subprocess.run(
            ["bash", "-c", 'root=/opt/lazgate\ncaddy_config() {' + function + "\n}\ncaddy_config"],
            text=True, capture_output=True, check=True,
        )
        self.assertEqual(result.stdout, expected)
        self.assertEqual(self.config.replace(str(self.root), "/opt/lazgate"), expected)

    def test_refuse_root_whitespace_drift(self):
        (self.root / "Caddyfile").write_text(self.config.replace("  servers", " servers"))
        self.assertNotEqual(self.run_script("install.sh").returncode, 0)
        self.add_app()
        self.assertNotEqual(self.run_script("uninstall.sh").returncode, 0)

    def test_refuse_lock_symlink(self):
        (self.root / "caddy-sites/.web-lock").symlink_to(self.root / "Caddyfile")
        self.assertNotEqual(self.run_script("install.sh").returncode, 0)
        self.assertNotEqual(self.run_script("uninstall.sh").returncode, 0)
        self.assertEqual((self.root / "Caddyfile").read_text(), self.config)

    def test_refuse_writable_marker(self):
        (self.root / ".lazgate-installation").chmod(0o666)
        self.assertNotEqual(self.run_script("install.sh").returncode, 0)
        self.assertNotEqual(self.run_script("uninstall.sh").returncode, 0)

    def test_refuse_unknown_fragment_reinstall(self):
        (self.root / "caddy-sites/other.caddy").write_text("other route")
        self.assertNotEqual(self.run_script("install.sh").returncode, 0)

    def test_legacy_monolithic_uninstall_needs_no_hysteria(self):
        self.add_app()
        shutil.rmtree(self.root / "caddy-sites")
        (self.root / "Caddyfile").write_text(
            'panel.example.com {\n  encode zstd gzip\n'
            '  header X-Robots-Tag "noindex, nofollow, noarchive"\n'
            '  reverse_proxy 127.0.0.1:8088\n}\n'
        )
        result = self.run_script("uninstall.sh")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse((self.root / "bin/caddy").exists())
        self.assertFalse((self.root / "Caddyfile").exists())
        self.assertTrue((self.root / "caddy-sites/.web-lock").is_file())
        self.assertNotIn("validate", self.log.read_text())

    def test_unowned_legacy_refused_before_creating_sites(self):
        shutil.rmtree(self.root / "caddy-sites")
        self.unit.write_text("User=other\nExecStart=/usr/bin/caddy\n")
        result = self.run_script("uninstall.sh")
        self.assertNotEqual(result.returncode, 0)
        self.assertFalse((self.root / "caddy-sites").exists())

    def test_fresh_root_appearing_during_preflight_is_refused(self):
        shutil.rmtree(self.root)
        result = self.run_script("install.sh", CADDY_USER="0", RACE_ROOT="1")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("another operation", result.stderr)
        self.assertEqual({p.name for p in self.root.iterdir()}, {"concurrent"})

    def test_fresh_preflight_creates_locked_native_skeleton(self):
        shutil.rmtree(self.root)
        result = self.run_script("install.sh", CADDY_USER="0")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue((self.root / "caddy-sites/.web-lock").is_file())
        self.assertEqual((self.root / ".lazgate-installation").read_text(), "native-v1\n")

    def test_panel_domain_guard(self):
        source = ENGINE.read_text()
        body = source.split("check_hysteria_domain() {", 1)[1].split("\n}\n", 1)[0]
        script = (
            'set -Eeuo pipefail\nfail() { echo "$*" >&2; exit 1; }\n'
            'check_hysteria_domain() {' + body + '\n}\ncheck_hysteria_domain\n'
        )
        for panel, route, shared, accepted in (
            ("panel.example.com", "http://Admin.panel.example.com {\n", "1", False),
            ("panel.example.com", "# LazGate route owner: hysteria\nhttp://client.panel.example.com {\n", "1", False),
            ("vpn.example.com", "http://vpn.example.com {\n", "1", False),
            ("VPN.Example.COM", "http://vpn.example.com {\n", "1", False),
            ("vpn.example.com", "http://VPN.Example.COM {\n", "1", False),
            ("panel.example.com", "http://vpn.example.com {\n", "1", True),
            ("panel.example.com", "vpn.example.com { respond ok }\n", "1", False),
            ("vpn.example.com", "unknown format\n", "0", True),
        ):
            with self.subTest(panel=panel, route=route, shared=shared):
                (self.root / "caddy-sites/hysteria.caddy").write_text(route)
                result = subprocess.run(
                    ["bash", "-c", script], text=True, capture_output=True,
                    env=dict(os.environ, domain=panel, shared_caddy=shared, sites=str(self.root / "caddy-sites")),
                )
                self.assertEqual(result.returncode == 0, accepted, result.stderr)
        self.assertLess(source.index("\ncheck_hysteria_domain\n"), source.index('fetch "$base/$artifact"'))


if __name__ == "__main__":
    unittest.main()
