package managedweb

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestShellTransactions(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0755); err != nil {
		t.Fatal(err)
	}
	// Mock Linux ownership/systemd tools while exercising real shell transactions.
	mocks := map[string]string{
		"stat":       "#!/bin/sh\ncase \"$2\" in %u) echo 0;; %U) echo root;; *) exit 1;; esac\n",
		"find":       "#!/bin/sh\nls -ld \"$1\" | awk 'substr($1,6,1)==\"w\" || substr($1,9,1)==\"w\" { print \"writable\" }'\n",
		"flock":      "#!/bin/sh\nexit 0\n",
		"real-caddy": "#!/bin/sh\nexit 0\n",
		"install": `#!/bin/sh
mode=755
directory=0
while [ $# -gt 0 ]; do
  case "$1" in
    -o|-g) shift 2;;
    -m) mode=$2; shift 2;;
    -d) directory=1; shift;;
    *) break;;
  esac
done
if [ "$directory" = 1 ]; then mkdir -p "$1"; chmod "$mode" "$1"; else cp "$1" "$2"; chmod "$mode" "$2"; fi
`,
	}
	for name, content := range mocks {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(content), 0755); err != nil {
			t.Fatal(err)
		}
	}
	apply, _ := ApplyScript("hy.example.com", true)
	off, _ := ApplyScript("other.example.com", false)
	collision, _ := ApplyScript("PANEL.example.com", true)
	replace := strings.NewReplacer("/opt/lazgate", dir+"/lazgate", "/etc/systemd/system", dir+"/systemd", "/usr/local/bin/systemctl", bin+"/systemctl", "/usr/bin/caddy", bin+"/real-caddy", "/tests", dir, "/fail-", dir+"/fail-", "/legacy", dir+"/legacy", " /previous", " "+dir+"/previous", "/saved-route", dir+"/saved-route")
	for name, script := range map[string]string{"probe": ProbeScript, "prepare": PrepareScript, "apply": apply, "off": off, "collision": collision, "remove": RemoveScript, "backup": BackupScript, "read-backup": ReadBackupScript, "clear-backup": ClearBackupScript, "root": rootContents, "run": dockerHarness, "masque-acme": mustACMERoute(t, MasqueRoute, "masque.example.com"), "hy-acme": mustACMERoute(t, HysteriaRoute, "hy.example.com"), "acme-collision": mustACMERoute(t, HysteriaRoute, "masque.example.com")} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(replace.Replace(script)), 0644); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", filepath.Join(dir, "run"))
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestDomainsAndShellSyntax(t *testing.T) {
	for _, domain := range []string{"", "localhost", "127.0.0.1", "a..com", "-a.com", "a-.com", "x.com\nwhoami", "$(id).com", "a.com;id", "*.example.com", "a.com:443", "a.com.", strings.Repeat("x", 64) + ".com"} {
		if _, err := ApplyScript(domain, true); err == nil {
			t.Fatalf("accepted %q", domain)
		}
	}
	scripts := []string{ProbeScript, PrepareScript, RemoveScript, SnapshotScript, BackupScript, ReadBackupScript, ClearBackupScript, RestoreScript([]byte("old route"))}
	for _, proxy := range []bool{false, true} {
		script, err := ApplyScript("HY.example.com", proxy)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(script, "http://hy.example.com") || !strings.Contains(script, HysteriaACMEAddress) {
			t.Fatal("missing HTTP challenge route")
		}
		scripts = append(scripts, script)
	}
	for _, script := range scripts {
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
}

// Opt-in because this integration test requires Docker and a Caddy image.
func TestDockerTransactions(t *testing.T) {
	if os.Getenv("HY2WEB_DOCKER_TEST") != "1" {
		t.Skip("set HY2WEB_DOCKER_TEST=1 for real Caddy validation")
	}
	dir := t.TempDir()
	apply, _ := ApplyScript("hy.example.com", true)
	off, _ := ApplyScript("other.example.com", false)
	collision, _ := ApplyScript("PANEL.example.com", true)
	files := map[string]string{"probe": ProbeScript, "prepare": PrepareScript, "apply": apply, "off": off, "collision": collision, "remove": RemoveScript, "backup": BackupScript, "read-backup": ReadBackupScript, "clear-backup": ClearBackupScript, "root": rootContents, "run": dockerHarness, "masque-acme": mustACMERoute(t, MasqueRoute, "masque.example.com"), "hy-acme": mustACMERoute(t, HysteriaRoute, "hy.example.com"), "acme-collision": mustACMERoute(t, HysteriaRoute, "masque.example.com")}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("docker", "run", "--rm", "-v", dir+":/tests:ro", "--entrypoint", "sh", "caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0", "/tests/run")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}

const dockerHarness = `set -eu
test "$(sh /tests/probe)" = standalone
sh /tests/remove
mkdir -p /opt/lazgate/bin /etc/systemd/system
printf 'native-v1\n' >/opt/lazgate/.lazgate-installation
cat >/etc/systemd/system/lazgate-caddy.service <<'EOF'
User=lazgate-caddy
ExecStart=/opt/lazgate/bin/caddy run --config /opt/lazgate/Caddyfile --adapter caddyfile
ExecReload=/opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile
EOF
cat >/usr/local/bin/systemctl <<'EOF'
#!/bin/sh
case "$*" in
  *FragmentPath*) echo /etc/systemd/system/lazgate-caddy.service;;
  *DropInPaths*) :;;
  reload*) if [ -f /fail-reload ]; then rm /fail-reload; exit 1; fi;;
  *) exit 1;;
esac
EOF
cat >/opt/lazgate/bin/caddy <<'EOF'
#!/bin/sh
if [ -f /fail-validate ]; then rm /fail-validate; exit 1; fi
exec /usr/bin/caddy "$@"
EOF
chmod 755 /usr/local/bin/systemctl /opt/lazgate/bin/caddy
cat >/opt/lazgate/Caddyfile <<'EOF'
panel.example.com, admin.panel.example.com, client.panel.example.com {
  encode zstd gzip
  header X-Robots-Tag "noindex, nofollow, noarchive"
  reverse_proxy 127.0.0.1:8088 {
    header_up X-Forwarded-For {http.request.remote.host}
    header_up X-Forwarded-Proto {http.request.scheme}
    header_up -Forwarded
    header_up -X-Real-IP
    header_up -True-Client-IP
  }
}
EOF
cp /opt/lazgate/Caddyfile /legacy
test "$(sh /tests/probe)" = managed
chmod 666 /opt/lazgate/Caddyfile
if sh /tests/prepare; then exit 10; fi
chmod 644 /opt/lazgate/Caddyfile
for failure in validate reload; do
  touch /fail-$failure
  if sh /tests/prepare; then exit 11; fi
  cmp /legacy /opt/lazgate/Caddyfile
  test ! -e /opt/lazgate/caddy-sites/lazgate.caddy
  test "$(sh /tests/probe)" = managed
  mkdir /opt/lazgate/caddy-sites/.prepare.leftover
  if sh /tests/probe; then exit 20; fi
  if sh /tests/prepare; then exit 21; fi
  rmdir /opt/lazgate/caddy-sites/.prepare.leftover
  sh /tests/prepare
  cmp /tests/root /opt/lazgate/Caddyfile
  cmp /legacy /opt/lazgate/caddy-sites/lazgate.caddy
  cp -p /legacy /opt/lazgate/Caddyfile
  rm /opt/lazgate/caddy-sites/lazgate.caddy
done
sh /tests/prepare
sh /tests/prepare
cmp /tests/root /opt/lazgate/Caddyfile
cmp /legacy /opt/lazgate/caddy-sites/lazgate.caddy
test "$(sh /tests/probe)" = managed
sites=/opt/lazgate/caddy-sites
sh /tests/masque-acme
cp "$sites/masque.caddy" "$sites/.test-masque"
sh /tests/hy-acme
cmp "$sites/masque.caddy" "$sites/.test-masque"
sh /tests/apply
cmp "$sites/masque.caddy" "$sites/.test-masque"
test "$(grep -c '^http://hy.example.com {' "$sites/hysteria.caddy")" = 1
cp "$sites/hysteria.caddy" "$sites/.test-hysteria"
if sh /tests/acme-collision; then exit 31; fi
cmp "$sites/hysteria.caddy" "$sites/.test-hysteria"
cmp "$sites/masque.caddy" "$sites/.test-masque"
# Exact old generated fragments may be migrated; arbitrary files may not.
tail -n +2 "$sites/hysteria.caddy" >"$sites/.test-legacy"
cat "$sites/.test-legacy" >"$sites/hysteria.caddy"
sh /tests/apply
tail -n +2 "$sites/masque.caddy" >"$sites/.test-legacy"
cat "$sites/.test-legacy" >"$sites/masque.caddy"
sh /tests/masque-acme
cmp "$sites/masque.caddy" "$sites/.test-masque"
printf 'http://foreign.example.com { respond 403 }\n' >"$sites/hysteria.caddy"
cp "$sites/hysteria.caddy" "$sites/.test-foreign"
if sh /tests/hy-acme; then exit 32; fi
cmp "$sites/hysteria.caddy" "$sites/.test-foreign"
cp "$sites/.test-hysteria" "$sites/hysteria.caddy"
rm "$sites"/.test-*
cp /opt/lazgate/caddy-sites/hysteria.caddy /previous
sh /tests/backup >/saved-route
cmp /previous /saved-route
if sh /tests/collision; then exit 12; fi
cmp /previous /opt/lazgate/caddy-sites/hysteria.caddy
for failure in validate reload; do
  touch /fail-$failure
  if sh /tests/off; then exit 13; fi
  cmp /previous /opt/lazgate/caddy-sites/hysteria.caddy
  touch /fail-$failure
  if sh /tests/remove; then exit 14; fi
  cmp /previous /opt/lazgate/caddy-sites/hysteria.caddy
done
sh /tests/off
sh /tests/read-backup >/saved-route
cmp /previous /saved-route
sh /tests/clear-backup
if sh /tests/read-backup; then exit 17; fi
grep -q 'respond 404' /opt/lazgate/caddy-sites/hysteria.caddy
sh /tests/remove
sh /tests/remove
cmp /legacy /opt/lazgate/caddy-sites/lazgate.caddy
ln -s /missing /opt/lazgate/caddy-sites/hysteria.caddy
if sh /tests/remove; then exit 15; fi
if sh /tests/probe; then exit 16; fi
rm /opt/lazgate/caddy-sites/masque.caddy
rm -rf /opt/lazgate/bin
rm /opt/lazgate/Caddyfile /opt/lazgate/caddy-sites/lazgate.caddy /opt/lazgate/caddy-sites/hysteria.caddy /etc/systemd/system/lazgate-caddy.service
test "$(sh /tests/probe)" = standalone
touch /opt/lazgate/caddy-sites/.unexpected-backup
if sh /tests/probe; then exit 18; fi
rm /opt/lazgate/caddy-sites/.unexpected-backup
chmod 666 /opt/lazgate/caddy-sites/.web-lock
if sh /tests/probe; then exit 19; fi
echo 'real Caddy validation, migration, route rollback, removal and safety checks passed'
`

func mustACMERoute(t *testing.T, owner RouteOwner, domain string) string {
	t.Helper()
	script, err := ACMERoute(owner, domain)
	if err != nil {
		t.Fatal(err)
	}
	return script
}

func TestRoutesRejectNumericDNSAlias(t *testing.T) {
	if _, err := ApplyScript("127.1", true); err == nil {
		t.Error("accepted numeric proxy host")
	}
	if _, err := ACMERoute(HysteriaRoute, "127.1"); err == nil {
		t.Error("accepted numeric ACME host")
	}
}

func TestPanelDomainsFromInstaller(t *testing.T) {
	raw, err := os.ReadFile("../../installer/native.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(raw), "cat >\"$tmp/lazgate.caddy\" <<EOF\n")
	fragment, _, end := strings.Cut(rest, "\nEOF")
	if !ok || !end {
		t.Fatal("panel fragment missing")
	}
	dir := t.TempDir()
	fragment = strings.ReplaceAll(fragment, "$domain", "panel.example.test")
	file := filepath.Join(dir, "lazgate.caddy")
	if err = os.WriteFile(file, []byte(fragment), 0600); err != nil {
		t.Fatal(err)
	}
	for host, blocked := range map[string]bool{"panel.example.test": true, "admin.panel.example.test": true, "client.panel.example.test": true, "vpn.panel.example.test": false} {
		cmd := exec.Command("sh", "-c", common+"\nsites=$1\ncheck_panel_domain \"$2\"", "sh", dir, host)
		if out, err := cmd.CombinedOutput(); (err != nil) != blocked {
			t.Errorf("%s %v %s", host, err, out)
		}
	}
}
