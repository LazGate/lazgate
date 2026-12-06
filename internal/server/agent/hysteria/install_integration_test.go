package hysteria

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	pb "laz/generated/nodeproto/hysteria"
	"laz/internal/common/digest"
	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/queue"
	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/agent/hysteria/enrollment"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	storage "laz/internal/server/storage"
)

// This opt-in test takes a disposable systemd/SSH target on a Docker network
// with Pebble at laz-masque-acme and the target alias vpn.localhost.
func TestInstallWithSharedCaddyUFW(t *testing.T) {
	container := os.Getenv("HYSTERIA_INSTALL_CONTAINER")
	if container == "" {
		t.Skip("set HYSTERIA_INSTALL_CONTAINER and HYSTERIA_INSTALL_SSH_PORT to a disposable Docker target")
	}
	port, err := strconv.Atoi(os.Getenv("HYSTERIA_INSTALL_SSH_PORT"))
	if err != nil || port < 1 || port > 65535 {
		t.Fatal("invalid fixture SSH port")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	docker := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "docker", append([]string{"exec", "-i", container}, args...)...)
		cmd.Stdin = strings.NewReader(input)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("docker %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	docker(sharedCaddyUFWFixture, "sh", "-s")
	secret, err := token.New()
	if err != nil {
		t.Fatal(err)
	}
	docker("root:"+secret.String()+"\n", "chpasswd")
	const domain = "vpn.localhost"

	dir := t.TempDir()
	raw, err := storage.OpenSQLite(filepath.Join(dir, "server.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := storage.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	q, err := queue.OpenSQLite(filepath.Join(dir, "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	key, err := provisioning.ProbeSSHHostKey(ctx, "127.0.0.1", port)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ConfirmSSHHostKey(ctx, "127.0.0.1", port, "", key); err != nil {
		t.Fatal(err)
	}
	cert, pair := hysteriaFixtureCertificate(t)
	grpcListener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer grpcListener.Close()
	grpcServer := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAnyClientCert,
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			_, err := st.GetActiveAgentInstallationByCertificateFingerprint(digest.Sum256(raw[0]))
			return err
		},
	})))
	hub := NewHub(st, "hysteria2", q)
	pb.RegisterAgentServer(grpcServer, hub)
	go grpcServer.Serve(grpcListener)
	defer grpcServer.Stop()

	assets := hysteriaFixtureAgentAssets(t, ctx, strings.TrimSpace(docker("", "dpkg", "--print-architecture")))
	installer := NewInstaller(st)
	installer.SetAgentServerCertPEM(string(cert))
	installer.ConfirmConfiguration = (SettingsOperation{Store: st, Hub: hub}).ConfirmConfiguration
	settings := hy2config.Defaults()
	settings.ListenPort = 24444
	settings.Masquerade.Type = "off"
	firewall := preflight.HysteriaFirewallRequirements(&settings, settings.ListenPort, "")
	report := preflight.CheckInstallation(ctx, preflight.Installation{
		SSH:    provisioning.SSHConfig{Host: "127.0.0.1", Port: port, User: "root", Password: secret.String(), Trust: st},
		Domain: domain, Certificate: true, IPv6: provisioning.IPv6Off, Firewall: &firewall,
	}, nil)
	if !report.OK || report.Snapshot == nil {
		t.Fatalf("preflight: %s", report.Failure())
	}
	var plannedHTTPS bool
	for _, check := range report.Checks {
		if strings.Contains(check.Title, "incoming tcp/443") && strings.Contains(check.Detail, "HTTPS общего Caddy") {
			plannedHTTPS = true
		}
	}
	if !plannedHTTPS {
		t.Fatal("shared Caddy TCP/443 missing from preflight")
	}
	t.Log("preflight planned shared TCP/443 with Hysteria masquerade off")
	installCtx := provisioning.WithServerSnapshot(ctx, *report.Snapshot)
	state, err := installer.BootstrapHysteriaInstall(installCtx, Hysteria2Command{
		Request: Hysteria2Request{NodeName: "hysteria-ufw-fixture", SSHHost: "127.0.0.1", SSHPort: port, BootstrapUser: "root",
			BootstrapPassword: secret.String(), PublicDomain: domain, Settings: &settings, OutgoingIPv6: provisioning.IPv6Off},
		ServerURL: "http://host.docker.internal:18088", AgentGRPCTarget: "host.docker.internal:" + strconv.Itoa(grpcListener.Addr().(*net.TCPAddr).Port),
		AgentDownloadBase: "http://host.docker.internal:" + strconv.Itoa(assets.Listener.Addr().(*net.TCPAddr).Port),
	})
	if err != nil {
		t.Fatal(err)
	}

	const clientPassword = "disposable-hysteria-fixture"
	var connection model.Connection
	handler := HysteriaInstallHandler{Installer: installer}
	message := NewHysteriaInstallMessage(util.New(), state)
	for {
		result, err := handler.Handle(installCtx, message)
		if err != nil || result.Status == queue.StatusFailed {
			t.Fatalf("install %s: %v %s", message.Type, err, result.PublicReason)
		}
		if result.Status == queue.StatusPending && !result.RetryAt.IsZero() {
			timer := time.NewTimer(max(time.Until(result.RetryAt), 100*time.Millisecond))
			select {
			case <-ctx.Done():
				timer.Stop()
				t.Fatal(ctx.Err())
			case <-timer.C:
			}
			continue
		}
		if result.Status != queue.StatusApplied {
			t.Fatalf("install %s: unexpected status %s", message.Type, result.Status)
		}
		t.Log("applied", message.Type)
		if message.Type == StepTypeCertificate {
			docker("", "sh", "-ec", `grep -Fx 'http://vpn.localhost {' /opt/lazgate/caddy-sites/hysteria.caddy
if grep -q '^https://' /opt/lazgate/caddy-sites/hysteria.caddy; then exit 1; fi
if iptables -C ufw-user-input -p tcp --dport 443 -j ACCEPT; then exit 1; fi`)
		}
		if message.Type == StepTypeWriteConfig {
			docker("", "sh", "-ec", `iptables -C ufw-user-input -p tcp --dport 443 -j ACCEPT
grep -Fx 'https://vpn.localhost {' /opt/lazgate/caddy-sites/hysteria.caddy
grep -Fx '  respond 404' /opt/lazgate/caddy-sites/hysteria.caddy
if grep -Eq '^masquerade:' /etc/hysteria/config.yaml; then exit 1; fi`)
		}
		if message.Type == StepTypeRegisterNode {
			user, err := st.CreateUser(model.User{Username: "ufw-probe", DisplayName: "UFW probe"})
			if err != nil {
				t.Fatal(err)
			}
			adapter := enrollment.Adapter{Store: st, NewPassword: func() (string, error) { return clientPassword, nil }}
			bundle, err := adapter.Prepare(model.Node{ID: state.NodeID}, model.Connection{
				NodeID: state.NodeID, UserID: user.ID, Name: "quic-probe", Protocol: model.ProtocolHysteria2,
			})
			if err != nil {
				t.Fatal(err)
			}
			created, err := st.CreateConnectionBundle(bundle)
			if err != nil {
				t.Fatal(err)
			}
			connection = created.Connection
		}
		if len(result.Next) == 0 {
			if message.Type != StepTypeDone {
				t.Fatalf("install stopped after %s", message.Type)
			}
			break
		}
		message = result.Next[0]
	}
	docker(fmt.Sprintf("server: 192.0.2.1:%d\nauth: %q\ntls:\n  sni: %s\n  insecure: true\n", settings.ListenPort, connection.ID.String()+":"+clientPassword, domain),
		"sh", "-ec", "umask 077; cat >/tmp/hysteria-fixture-client.yaml")
	t.Log(docker("", "sh", "-ec", `systemctl is-active --quiet lazgate-caddy
systemctl is-active --quiet hysteria-server
ip netns exec ufw-hysteria-client curl --noproxy '*' -ksSf --retry 5 --retry-connrefused --connect-timeout 2 --resolve panel.localhost:443:192.0.2.1 https://panel.localhost/ | grep -Fx 'panel is online'
code=$(ip netns exec ufw-hysteria-client curl --noproxy '*' -ksS --retry 5 --retry-connrefused --connect-timeout 2 --resolve vpn.localhost:443:192.0.2.1 https://vpn.localhost/ -o /dev/null -w '%{http_code}')
test "$code" = 404
printf "HTTPS with masquerade off: %s\n" "$code"
ip netns exec ufw-hysteria-client timeout 20 /usr/local/bin/hysteria -c /tmp/hysteria-fixture-client.yaml ping 192.0.2.1:443
LC_ALL=C ufw status | grep '^Status: active$'`))

	current, err := st.GetHysteria2NodeConfig(state.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	var switched hy2config.Config
	if err := json.Unmarshal([]byte(current.SettingsJSON), &switched); err != nil {
		t.Fatal(err)
	}
	switched.ListenPort = 24445
	rawSettings, err := json.Marshal(switched)
	if err != nil {
		t.Fatal(err)
	}
	next := current
	next.SettingsJSON = string(rawSettings)
	next.EndpointPort = switched.ListenPort
	next.ConfigVersionMS++
	change := operations.SettingsUpdate{OperationID: util.New(), NodeID: state.NodeID, PreviousHysteria: &current, Hysteria: &next}
	adapter := SettingsOperation{Store: st, Hub: hub}
	checkPort := func(open, retired int) {
		t.Helper()
		docker("", "sh", "-ec", `iptables -C ufw-user-input -p udp --dport "$1" -j ACCEPT
if iptables -C ufw-user-input -p udp --dport "$2" -j ACCEPT; then exit 1; fi
if grep -q -- "--dport $2 " /etc/ufw/user.rules; then exit 1; fi
iptables -C ufw-user-input -p tcp --dport 443 -j ACCEPT`, "fixture", strconv.Itoa(open), strconv.Itoa(retired))
		docker(fmt.Sprintf("server: 192.0.2.1:%d\nauth: %q\ntls:\n  sni: %s\n  insecure: true\n", open, connection.ID.String()+":"+clientPassword, domain),
			"sh", "-ec", "umask 077; cat >/tmp/hysteria-fixture-client.yaml")
		t.Log(docker("", "ip", "netns", "exec", "ufw-hysteria-client", "timeout", "20", "/usr/local/bin/hysteria", "-c", "/tmp/hysteria-fixture-client.yaml", "ping", "192.0.2.1:443"))
	}
	if reason, err := adapter.Apply(ctx, util.New(), change, false); err != nil || reason != "" {
		t.Fatalf("switch Hysteria UDP: %s %v", reason, err)
	}
	checkPort(switched.ListenPort, settings.ListenPort)
	if reason, err := adapter.Apply(ctx, util.New(), change, true); err != nil || reason != "" {
		t.Fatalf("rollback Hysteria UDP: %s %v", reason, err)
	}
	checkPort(settings.ListenPort, switched.ListenPort)
	t.Log("Hysteria UDP switch and rollback each kept only the current permission and preserved shared HTTPS")
}

func hysteriaFixtureCertificate(t *testing.T) ([]byte, tls.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"host.docker.internal"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func hysteriaFixtureAgentAssets(t *testing.T, ctx context.Context, arch string) *httptest.Server {
	t.Helper()
	if arch != "arm64" && arch != "amd64" {
		t.Fatalf("unexpected fixture architecture %q", arch)
	}
	dir := t.TempDir()
	asset := "lazgate-hysteria-agent-linux-" + arch
	path := filepath.Join(dir, asset)
	build := exec.CommandContext(ctx, "go", "build", "-o", path, "../../../../cmd/lazgate-hysteria-agent")
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build agent: %v\n%s", err, out)
	}
	binary, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte(fmt.Sprintf(`{"version":"dev","components":{"hysteria-agent":{"version":"dev","binaries":{"%s":{"sha256":"%s"}},"steps":[]}}}`, arch, digest.Sum256(binary)))
	if err := os.WriteFile(filepath.Join(dir, "release.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("%s  %s\n%s  release.json\n", digest.Sum256(binary), asset, digest.Sum256(manifest))
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte(sums), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(http.FileServer(http.Dir(dir)))
	if err := server.Listener.Close(); err != nil {
		t.Fatal(err)
	}
	server.Listener, err = net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	server.Start()
	t.Cleanup(server.Close)
	return server
}

const sharedCaddyUFWFixture = `set -eu
apt-get update -qq
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw nftables caddy
! command -v hysteria && test ! -e /etc/hysteria && test ! -e /etc/lazgate-hysteria-agent
systemctl disable --now caddy.service
useradd --system --create-home --home-dir /var/lib/lazgate-caddy lazgate-caddy
install -d -m 755 /opt/lazgate/bin /opt/lazgate/caddy-sites /etc/letsencrypt /srv/fixture-panel
printf '%s\n' native-v1 >/opt/lazgate/.lazgate-installation
printf '%s\n' 'panel is online' >/srv/fixture-panel/index.html
install /usr/bin/caddy /opt/lazgate/bin/caddy
cat >/opt/lazgate/Caddyfile <<'CADDY'
{
  servers {
    protocols h1 h2
  }
}
import /opt/lazgate/caddy-sites/*.caddy
CADDY
cat >/opt/lazgate/caddy-sites/lazgate.caddy <<'CADDY'
panel.localhost {
 encode zstd gzip
 header X-Robots-Tag "noindex, nofollow, noarchive"
 reverse_proxy 127.0.0.1:8088
}
CADDY
cat >/etc/systemd/system/lazgate-caddy.service <<'UNIT'
[Service]
User=lazgate-caddy
AmbientCapabilities=CAP_NET_BIND_SERVICE
ExecStart=/opt/lazgate/bin/caddy run --config /opt/lazgate/Caddyfile --adapter caddyfile
ExecReload=/opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile
UNIT
printf '%s\n' 'server = https://laz-masque-acme:14000/dir' 'no-verify-ssl = true' >/etc/letsencrypt/cli.ini
systemctl daemon-reload
systemd-run --quiet --unit=fixture-panel /usr/bin/python3 -m http.server 8088 --bind 127.0.0.1 --directory /srv/fixture-panel
systemctl start lazgate-caddy
for attempt in $(seq 1 50); do
    if ss -H -ltn 'sport = :443' | grep -q ':443'; then break; fi
    sleep .1
done
ss -H -ltn 'sport = :443' | grep -q ':443'
ufw allow 22/tcp
ufw default deny incoming
ufw default deny routed
ufw --force enable
ip netns add ufw-hysteria-client
ip link add probe0 type veth peer name client0 netns ufw-hysteria-client
ip addr add 192.0.2.1/30 dev probe0
ip link set probe0 up
ip -n ufw-hysteria-client link set lo up
ip -n ufw-hysteria-client addr add 192.0.2.2/30 dev client0
ip -n ufw-hysteria-client link set client0 up
`
