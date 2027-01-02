package shoes

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

// Export fixture scripts only. A caller runs them inside a disposable, offline
// systemd container with both binaries installed, never on a production host.
func TestExportUnitFixture(t *testing.T) {
	dir := os.Getenv("LAZ_SHOES_UNIT_FIXTURE")
	if dir == "" {
		t.Skip("set LAZ_SHOES_UNIT_FIXTURE for the offline systemd probe")
	}
	owner := util.New()
	private, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	public, err := provisioning.SSHPublicKey(private)
	if err != nil {
		t.Fatal(err)
	}
	body, err := provisioning.SSHUserScript(AgentUser, public)
	if err != nil {
		t.Fatal(err)
	}
	bootstrap, err := provisioning.OwnBootstrap(owner, AgentUser, ExistingInstallationCheck+portGuard(config.Defaults(), false), body)
	if err != nil {
		t.Fatal(err)
	}
	cleanup, err := uninstall.CleanupScript(uninstall.Shoes, owner)
	if err != nil {
		t.Fatal(err)
	}
	for name, script := range map[string]string{"bootstrap": bootstrap, "finish": provisioning.AgentActivationScript(AgentUser), "cleanup": cleanup} {
		if err = os.WriteFile(filepath.Join(dir, name+".sh"), []byte("set -eu\ntest -f /run/shoes-disposable-fixture\ntest -z \"$(ip route show default)\"\n"+script), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := config.Defaults()
	s.IPv4Only = true
	s.Salamander = "test-only"
	raw, err := s.Render("test.example.org", config.Integration{AuthSocket: "/run/lazgate-shoes-agent/auth.sock", ManagementSocket: "/run/shoes/management.sock"})
	if err != nil {
		t.Fatal(err)
	}
	var entries []map[string]any
	if err = yaml.Unmarshal(raw, &entries); err != nil {
		t.Fatal(err)
	}
	// Replace ACME with a self-signed fixture. No requests can leave this host.
	quic := entries[2]["quic_settings"].(map[string]any)
	delete(quic, "certificate_source")
	quic["cert"] = "/etc/shoes/test.crt"
	quic["key"] = "/etc/shoes/test.key"
	raw, err = yaml.Marshal([]map[string]any{entries[0], entries[2]})
	if err != nil {
		t.Fatal(err)
	}
	cfg := `node_id: ` + util.New().String() + `
installation_id: ` + util.New().String() + `
agent_type: shoes
agent_settings:
  telemetry: {collection_interval_seconds: 5, retention_days: 14, heartbeat_interval_seconds: 10}
server_url: https://localhost
agent_grpc_target: 127.0.0.1:1
state_path: /var/lib/lazgate-shoes-agent/state.db
transport_path: /var/lib/lazgate-shoes-agent/transport.db
mtls:
  ca_file: /etc/shoes/test.crt
  cert_file: /etc/shoes/test.crt
  key_file: /etc/shoes/test.key
`
	script := `set -eu
test "$(cat /proc/1/comm)" = systemd
test -f /run/shoes-disposable-fixture
test -z "$(ip route show default)"
if ! id lazgate-shoes-agent >/dev/null 2>&1; then useradd --system --user-group --no-create-home lazgate-shoes-agent; fi
install -d -o lazgate-shoes-agent -g lazgate-shoes-agent -m700 /var/lib/lazgate-shoes-agent /etc/lazgate-shoes-agent
` + serviceScript(raw) + provisioning.InitialFile("/etc/systemd/system/lazgate-shoes-agent.service", AgentUnit, "644", "root", "root") + provisioning.InitialFile("/etc/lazgate-shoes-agent/config.yaml", cfg, "600", AgentUser, AgentUser) + `
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj /CN=localhost -addext subjectAltName=DNS:localhost -keyout /etc/shoes/test.key -out /etc/shoes/test.crt
chown root:shoes /etc/shoes/test.*
chmod 640 /etc/shoes/test.*
systemctl daemon-reload
systemctl start lazgate-shoes-agent shoes
for i in $(seq 1 50);do
 test -S /run/lazgate-shoes-agent/auth.sock && test -S /run/shoes/management.sock && break
 sleep .2
done
for s in /run/lazgate-shoes-agent/auth.sock /run/shoes/management.sock;do
 stat -c '%U:%G:%a' "$s"
 test "$(stat -c '%G:%a' "$s")" = shoes:660
done
runuser -u shoes -- curl --max-time 2 --unix-socket /run/lazgate-shoes-agent/auth.sock -fsS -d '{"auth":"bad"}' http://localhost/auth |grep '"ok":false'
runuser -u lazgate-shoes-agent -g shoes -- curl --max-time 2 -fsS --unix-socket /run/shoes/management.sock http://localhost/health
runuser -u lazgate-shoes-agent -g shoes -- curl --max-time 2 -fsS --unix-socket /run/shoes/management.sock http://localhost/stats |grep certificate_expires_at
if runuser -u nobody -- test -r /etc/shoes/config.yaml;then exit 1;fi
if runuser -u shoes -- test -r /etc/lazgate-shoes-agent/config.yaml;then exit 1;fi
if runuser -u lazgate-shoes-agent -g shoes -- test -r /var/lib/shoes/acme;then exit 1;fi
systemctl stop shoes lazgate-shoes-agent
test ! -e /run/shoes && test ! -e /run/lazgate-shoes-agent
echo unit-fixture-ok
`
	if err = os.WriteFile(filepath.Join(dir, "fixture.sh"), []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
}
