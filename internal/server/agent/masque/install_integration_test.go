package masque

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
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	pb "laz/generated/nodeproto/masque"
	"laz/internal/cascade"
	"laz/internal/common/digest"
	"laz/internal/common/firewall"
	cfg "laz/internal/common/protocol/masque/config"
	"laz/internal/common/queue"
	"laz/internal/common/security/token"
	"laz/internal/common/util"
	masquesettings "laz/internal/server/agent/masque/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"laz/internal/server/storage/securequeue"
	journal "laz/internal/server/storage/transport"
)

// Opt-in: a disposable systemd/SSH Docker target and a Pebble ACME service.
// The production installer, agent binary, release and certificate scripts run unchanged.
func TestInstallDocker(t *testing.T) {
	container := os.Getenv("MASQUE_INSTALL_CONTAINER")
	if container == "" {
		t.Skip("set MASQUE_INSTALL_CONTAINER for a disposable SSH target on localhost:2299")
	}
	sshPort := 2299
	if value := os.Getenv("MASQUE_INSTALL_SSH_PORT"); value != "" {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			t.Fatalf("invalid MASQUE_INSTALL_SSH_PORT %q", value)
		}
		sshPort = port
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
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
	ufwMode := os.Getenv("MASQUE_INSTALL_UFW")
	withUFW := ufwMode == "1" || ufwMode == "inactive"
	dualStack := withUFW && os.Getenv("MASQUE_INSTALL_UFW_IPV6") == "1"
	enableUFW := func() {
		docker("", "sh", "-ec", `state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) echo "Fixture systemd is $state" >&2; exit 1 ;; esac
apt-get update -qq
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw nftables ipset
ufw allow 22/tcp
ufw default deny routed
ufw allow in proto tcp from 0.0.0.0/0 to 0.0.0.0/0 port 24443 comment 'fixture external listener'
sha256sum /etc/ufw/user.rules /etc/ufw/user6.rules >/tmp/ufw-before-install
test "$1" = inactive || ufw --force enable
`, "fixture", ufwMode)
	}
	if withUFW {
		enableUFW()
	}
	outgoingIPv6 := provisioning.IPv6Off
	if dualStack {
		outgoingIPv6 = provisioning.IPv6On
		docker("", "sh", "-ec", `
ip netns add ufw-v6-target
ip link add echo6 type veth peer name target6 netns ufw-v6-target
ip link set echo6 up
ip -6 addr add 2001:db8:18::1/64 dev echo6 nodad
ip -n ufw-v6-target link set target6 up
ip -n ufw-v6-target -6 addr add 2001:db8:18::2/64 dev target6 nodad
ip -6 route add default via 2001:db8:18::2 dev echo6
ip netns exec ufw-v6-target python3 -u -c 'import socket
s = socket.socket(socket.AF_INET6, socket.SOCK_DGRAM)
s.bind(("2001:db8:18::2", 28443))
while True:
    data, peer = s.recvfrom(4096)
    print(peer[0], flush=True)
    s.sendto(data, peer)
' </dev/null >/tmp/ufw-fixture-v6.log 2>&1 &
`)
	}
	password, err := token.New()
	if err != nil {
		t.Fatal(err)
	}
	docker("root:"+password.String()+"\n", "chpasswd")
	docker("server = https://laz-masque-acme:14000/dir\nno-verify-ssl = true\n", "sh", "-c", "mkdir -p /etc/letsencrypt; cat > /etc/letsencrypt/cli.ini")
	dir := t.TempDir()
	raw, err := store.OpenSQLite(filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	q, err := queue.OpenSQLite(filepath.Join(dir, "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	key, err := provisioning.ProbeSSHHostKey(ctx, "127.0.0.1", sshPort)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.ConfirmSSHHostKey(ctx, "127.0.0.1", sshPort, "", key); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM := integrationServerCertificate(t)
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(st, q)
	server := grpc.NewServer(grpc.Creds(credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAnyClientCert, VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
		if len(raw) == 0 {
			return fmt.Errorf("missing client certificate")
		}
		_, e := st.GetActiveAgentInstallationByCertificateFingerprint(digest.Sum256(raw[0]))
		return e
	}})))
	pb.RegisterAgentServer(server, hub)
	go server.Serve(listener)
	defer server.Stop()
	arch := "arm64"
	if strings.TrimSpace(docker("", "uname", "-m")) == "x86_64" {
		arch = "amd64"
	}
	asset := "lazgate-masque-agent-linux-" + arch
	assetDir := filepath.Join(dir, "assets")
	if err = os.Mkdir(assetDir, 0700); err != nil {
		t.Fatal(err)
	}
	build := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(assetDir, asset), "../../../../cmd/lazgate-masque-agent")
	build.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0")
	if out, e := build.CombinedOutput(); e != nil {
		t.Fatalf("build agent: %v %s", e, out)
	}
	binary, err := os.ReadFile(filepath.Join(assetDir, asset))
	if err != nil {
		t.Fatal(err)
	}
	manifest := []byte(fmt.Sprintf(`{"version":"dev","components":{"masque-agent":{"version":"dev","binaries":{"%s":{"sha256":"%s"}},"steps":[]}}}`, arch, digest.Sum256(binary)))
	if err = os.WriteFile(filepath.Join(assetDir, "release.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("%s  %s\n%s  release.json\n", digest.Sum256(binary), asset, digest.Sum256(manifest))
	if err = os.WriteFile(filepath.Join(assetDir, "checksums.txt"), []byte(sums), 0600); err != nil {
		t.Fatal(err)
	}

	assets, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	httpServer := &http.Server{Handler: http.FileServer(http.Dir(assetDir)), ReadHeaderTimeout: 5 * time.Second}
	go httpServer.Serve(assets)
	defer httpServer.Close()
	installer := NewInstaller(st)
	installer.ConfirmConfiguration = (SettingsOperation{Store: st, Hub: hub}).ConfirmInstalled
	installer.SetAgentServerCertPEM(string(certPEM))
	settings := cfg.Defaults()
	settings.Listeners = append(settings.Listeners, cfg.Listener{Transport: cfg.HTTP2, Port: 24443})
	settings.ProtectInternal = false // The echo target lives on the disposable Docker bridge.
	requirements := preflight.FirewallRequirements{
		Listeners: []preflight.FirewallListener{{Address: ":80", Transport: firewall.TCP, Reason: "ACME"}},
		Flows: []firewall.Requirement{{Flow: firewall.Flow{Family: firewall.IPv4, Direction: firewall.Routed,
			Input: "masque0", Source: netip.MustParsePrefix(settings.IP.IPv4Pool)}, Reason: "CONNECT-IP"}},
		IPv6Flows: []firewall.Requirement{{Flow: firewall.Flow{Family: firewall.IPv6, Direction: firewall.Routed,
			Input: "masque0", Source: netip.MustParsePrefix(settings.IP.IPv6Pool)}, Reason: "CONNECT-IP"}},
		ProxyTransports: []firewall.Transport{firewall.TCP, firewall.UDP},
	}
	for _, l := range settings.Listeners {
		requirements.Listeners = append(requirements.Listeners, preflight.FirewallListener{
			Address: fmt.Sprintf(":%d", l.Port), Transport: masqueTransport(l), Reason: "MASQUE listener",
		})
	}
	ssh := provisioning.SSHConfig{Trust: st, Host: "127.0.0.1", Port: sshPort, User: "root", Password: password.String()}
	report := preflight.CheckInstallation(ctx, preflight.Installation{SSH: ssh, IPv6: outgoingIPv6, Firewall: &requirements}, nil)
	if !report.OK || report.Snapshot == nil {
		t.Fatalf("installation preflight: %s", report.Failure())
	}
	installCtx := provisioning.WithServerSnapshot(ctx, *report.Snapshot)
	command := InstallCommand{Request: InstallRequest{NodeName: "Docker-MASQUE", SSHHost: "127.0.0.1", SSHPort: sshPort, BootstrapUser: "root", BootstrapPassword: password.String(), PublicDomain: "vpn.example.com", OutgoingIPv6: outgoingIPv6, Settings: settings}, ServerURL: "http://host.docker.internal:18088", AgentGRPCTarget: fmt.Sprintf("host.docker.internal:%d", listener.Addr().(*net.TCPAddr).Port), AgentDownloadBase: fmt.Sprintf("http://host.docker.internal:%d", assets.Addr().(*net.TCPAddr).Port)}
	state, err := installer.bootstrap(installCtx, util.New(), command)
	if err != nil {
		t.Fatal(err)
	}
	var probeID util.UUID
	const probePassword = "disposable-fixture-password"
	createProbe := func() {
		user, e := st.CreateUser(model.User{Username: "ufw-probe", DisplayName: "UFW probe"})
		if e != nil {
			t.Fatal(e)
		}
		probeID = util.New()
		rawSettings, e := json.Marshal(settings)
		if e != nil {
			t.Fatal(e)
		}
		material, e := masquesettings.NewMaterial(model.MasqueNodeConfig{SettingsJSON: string(rawSettings)}, probeID, func() (string, error) { return probePassword, nil })
		if e != nil {
			t.Fatal(e)
		}
		bundle, e := st.CreateConnectionBundle(model.ConnectionBundle{
			Connection:     model.Connection{ID: probeID, NodeID: state.NodeID, UserID: user.ID, Name: "UFW probe", Protocol: model.ProtocolMasque},
			MasqueMaterial: &material,
		})
		if e != nil {
			t.Fatal(e)
		}
		probeID = bundle.Connection.ID
	}
	message := state.message(InstallSteps[0])
	for _, step := range InstallSteps {
		t.Log("install", step)
		if message.Type != step {
			t.Fatal("incorrect next step", message.Type, step)
		}
		for {
			result, e := installer.Handle(installCtx, message)
			if e == nil && result.Status == queue.StatusPending && !result.RetryAt.IsZero() {
				timer := time.NewTimer(max(time.Until(result.RetryAt), 100*time.Millisecond))
				select {
				case <-ctx.Done():
					timer.Stop()
					t.Fatalf("%s: %v", step, ctx.Err())
				case <-timer.C:
				}
				continue
			}
			if e != nil || result.Status != queue.StatusApplied {
				t.Fatalf("%s: %+v %v\n%s", step, result, e, docker("", "journalctl", "-u", "laz-masque", "-u", "lazgate-masque-agent", "--no-pager", "-n", "30"))
			}
			if len(result.Next) > 0 {
				message = result.Next[0]
			}
			if step == "masque.install.register" {
				createProbe()
			}
			break
		}
	}
	probe := setupUFWPacketProbe(t, ctx, container, docker, probeID.String(), probePassword, dualStack, ufwMode == "1")
	if ufwMode != "1" {
		t.Logf("packet round trip over HTTP/3 and HTTP/2 before UFW is active (mode %q)", ufwMode)
		probe(true)
	}
	if ufwMode == "inactive" {
		docker("", "sh", "-ec", `test "$(LC_ALL=C ufw status)" = 'Status: inactive'
systemctl is-active --quiet laz-masque.service
systemctl is-active --quiet lazgate-masque-agent.service
test ! -e /etc/masque/.lazgate-ufw-listeners
sha256sum -c /tmp/ufw-before-install`)
	}
	if !withUFW {
		docker("", "sh", "-ec", `! command -v ufw && ! test -f /etc/masque/.lazgate-ufw-listeners`)
	}
	if ufwMode == "1" {
		docker("", "sh", "-ec", `test -f /etc/masque/.lazgate-ufw-listeners
iptables -C ufw-user-input -p udp --dport 443 -j ACCEPT
if iptables -C INPUT -j LZ_MASQUE_IN 2>/dev/null; then exit 1; fi
if iptables -C FORWARD -j LZ_MASQUE_FWD 2>/dev/null; then exit 1; fi
iptables -S ufw-user-forward | grep -- '-i masque0'
iptables -t nat -S LZ_MASQUE_NAT | grep -- '-j MASQUERADE'
ufw reload
iptables -C ufw-user-input -p udp --dport 443 -j ACCEPT
iptables -S ufw-user-forward | grep -- '-i masque0'
iptables -t nat -S LZ_MASQUE_NAT | grep -- '-j MASQUERADE'
`)
	}

	current, err := st.GetMasqueNodeConfig(state.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	adapter := SettingsOperation{Store: st, Hub: hub, Certificate: installer.EnsureCertificate}
	if ufwMode == "1" {
		t.Log("packet round trip over HTTP/3 and HTTP/2 with CONNECT-IP")
		probe(true)
		if os.Getenv("MASQUE_INSTALL_UFW_CONTINUE") == "1" {
			testFirewallContinuationAfterSSHDrop(t, ctx, state, installer)
		}
		docker("", "sh", "-ec", `systemctl restart laz-masque.service lazgate-masque-agent.service
ufw disable
ufw --force enable`)
		probe(true)
		t.Log("authenticated agent reconnects while the VPN cascade fails closed")
		routing, e := cascade.LinuxRoutingScript([]cascade.LinuxSource{
			{Name: "masque", Interface: "masque0", LocalUser: "masque", Policy: cascade.Policy{Default: cascade.Tunnel}},
		}, nil, dualStack)
		if e != nil {
			t.Fatal(e)
		}
		docker("", "sh", "-ec", `ip link add lz-awg-out type dummy
ip link set lz-awg-out up`)
		docker(routing, "/bin/sh", "-s")
		docker("", "sh", "-ec", `ip link del lz-awg-out
ufw reload
if ip route get 198.51.100.10 mark 0x20000000; then
    echo 'marked VPN traffic still has an exit' >&2
    exit 1
fi
systemctl restart lazgate-masque-agent.service`)
		ackCtx, cancelAck := context.WithTimeout(ctx, 25*time.Second)
		var ackErr error
		for ackCtx.Err() == nil {
			ackErr = adapter.ConfirmInstalled(ackCtx, state.NodeID, util.New())
			if ackErr == nil {
				break
			}
			select {
			case <-ackCtx.Done():
			case <-time.After(time.Second):
			}
		}
		cancelAck()
		if ackErr != nil {
			t.Fatalf("authenticated gRPC configuration acknowledgement during cascade loss: %v\n%s", ackErr,
				docker("", "journalctl", "-u", "lazgate-masque-agent", "--no-pager", "-n", "30"))
		}
		clearRouting, e := cascade.LinuxRoutingScript(nil, nil, dualStack)
		if e != nil {
			t.Fatal(e)
		}
		docker(clearRouting, "/bin/sh", "-s")
		probe(true)
		if hysteria := os.Getenv("MASQUE_INSTALL_UFW_HYSTERIA"); hysteria != "" {
			var reboot func() func(bool)
			if os.Getenv("MASQUE_INSTALL_UFW_REBOOT") == "1" {
				if dualStack {
					t.Fatal("the shared-service restart fixture uses a recreated IPv4 namespace")
				}
				reboot = func() func(bool) {
					docker("", "sh", "-ec", "sha256sum /etc/ufw/user.rules /etc/ufw/user6.rules >/root/ufw-before-restart")
					if out, err := exec.CommandContext(ctx, "docker", "restart", container).CombinedOutput(); err != nil {
						t.Fatalf("restart of the disposable host: %v\n%s", err, out)
					}
					docker("", "sh", "-ec", `
for i in $(seq 1 50); do
    test ! -S /run/systemd/private || break
    sleep .1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) exit 1 ;; esac
LC_ALL=C ufw status | grep '^Status: active$'
for unit in lazgate-caddy hysteria-server laz-masque lazgate-masque-agent; do
    if ! systemctl is-active --quiet "$unit"; then
        systemctl status --no-pager "$unit" || :
        journalctl -u "$unit" --no-pager -n 40
        exit 1
    fi
done
sha256sum -c /root/ufw-before-restart
`)
					return setupUFWPacketProbe(t, ctx, container, docker, probeID.String(), probePassword, false, true)
				}
			}
			probe = testSharedVPNOnUFW(t, docker, hysteria, probe, reboot)
		}
		t.Log("reconcile added and removed default egress")
		docker("", "sh", "-ec", `ip link add test-egress type dummy
ip link set test-egress up
ip route add default dev test-egress metric 4096
ufw route deny in on masque0 out on test-egress from 10.89.0.0/16 to any`)
		if _, e := adapter.ReconcileUFWTransit(ctx, state.NodeID, true); e == nil || !strings.Contains(e.Error(), "test-egress") {
			t.Fatalf("reconcile should report external denial on the new interface: %v", e)
		}
		probe(true)
		docker("", "sh", "-ec", `ufw route delete deny in on masque0 out on test-egress from 10.89.0.0/16 to any`)
		if changed, e := adapter.ReconcileUFWTransit(ctx, state.NodeID, false); e != nil || !changed {
			t.Fatalf("new egress not detected: %t, %v", changed, e)
		}
		if _, e := adapter.ReconcileUFWTransit(ctx, state.NodeID, true); e != nil {
			t.Fatal(e)
		}
		docker("", "sh", "-ec", `iptables -C ufw-user-forward -i masque0 -o test-egress -s 10.89.0.0/16 -j ACCEPT
ip link del test-egress`)
		if _, e := adapter.ReconcileUFWTransit(ctx, state.NodeID, true); e != nil {
			t.Fatal(e)
		}
		docker("", "sh", "-ec", `! iptables -C ufw-user-forward -i masque0 -o test-egress -s 10.89.0.0/16 -j ACCEPT`)
		t.Log("replace the CONNECT-IP subnet and UFW rules in the same apply")
		moved := current
		settings.IP.IPv4Pool = "10.90.0.0/16"
		payload, e := json.Marshal(settings)
		if e != nil {
			t.Fatal(e)
		}
		moved.SettingsJSON = string(payload)
		moved.ConfigVersionMS++
		move := operations.SettingsUpdate{OperationID: util.New(), NodeID: state.NodeID, Masque: &moved, PreviousMasque: &current}
		if reason, e := adapter.Apply(ctx, util.New(), move, false); e != nil || reason != "" {
			t.Fatal(reason, e)
		}
		docker("", "sh", "-ec", `! iptables -S ufw-user-forward | grep -q '10.89.0.0/16'
iptables -S ufw-user-forward | grep -q '10.90.0.0/16'`)
		probe(true)
		if reason, e := adapter.Publish(move); e != nil || reason != "" {
			t.Fatal(reason, e)
		}
		docker("", "sh", "-ec", `! iptables -S ufw-user-forward | grep -q '10.89.0.0/16'`)
		current = moved
		t.Log("packet round trip after disabling CONNECT-IP")
		next := current
		settings.IP.Enabled = false
		rawSettings, e := json.Marshal(settings)
		if e != nil {
			t.Fatal(e)
		}
		next.SettingsJSON = string(rawSettings)
		next.ConfigVersionMS++
		update := operations.SettingsUpdate{OperationID: util.New(), NodeID: state.NodeID, Masque: &next, PreviousMasque: &current}
		if reason, e := adapter.Apply(ctx, util.New(), update, false); e != nil || reason != "" {
			t.Fatal(reason, e)
		}
		if reason, e := adapter.Publish(update); e != nil || reason != "" {
			t.Fatal(reason, e)
		}
		current = next
		docker("", "sh", "-ec", `! ip link show masque0 && ! iptables -S ufw-user-forward | grep -q -- '-i masque0' && ! iptables -t nat -S LZ_MASQUE_NAT`)
		probe(false)

		switched, err := cfg.Decode([]byte(current.SettingsJSON))
		if err != nil {
			t.Fatal(err)
		}
		for index := range switched.Listeners {
			if switched.Listeners[index].Transport == cfg.HTTP3 {
				switched.Listeners[index].Port = 24445
			}
		}
		data, err := json.Marshal(switched)
		if err != nil {
			t.Fatal(err)
		}
		newPort := current
		newPort.SettingsJSON = string(data)
		newPort.ConfigVersionMS++
		change := operations.SettingsUpdate{OperationID: util.New(), NodeID: state.NodeID, PreviousMasque: &current, Masque: &newPort}
		checkPort := func(open, retired string) {
			t.Helper()
			docker("", "sh", "-ec", `iptables -C ufw-user-input -p udp --dport "$1" -j ACCEPT
if iptables -C ufw-user-input -p udp --dport "$2" -j ACCEPT; then exit 1; fi
if grep -q -- "--dport $2 " /etc/ufw/user.rules; then exit 1; fi
iptables -C ufw-user-input -p tcp --dport 24443 -j ACCEPT`, "fixture", open, retired)
			t.Log(docker(probePassword+"\n", "ip", "netns", "exec", "ufw-probe", "timeout", "35",
				"/usr/local/bin/laz-masque-probe", "vpn.example.com:"+open, "--transport", "http3", "--resolve", "192.0.2.1",
				"--insecure", "--username", probeID.String(), "--password-stdin", "--skip-tcp", "--skip-udp"))
		}
		if reason, err := adapter.Apply(ctx, util.New(), change, false); err != nil || reason != "" {
			t.Fatalf("switch MASQUE UDP: %s %v", reason, err)
		}
		checkPort("24445", "443")
		if reason, err := adapter.Apply(ctx, util.New(), change, true); err != nil || reason != "" {
			t.Fatalf("rollback MASQUE UDP: %s %v", reason, err)
		}
		checkPort("443", "24445")
		t.Log("MASQUE UDP switch and rollback each kept only the current permission and preserved external TCP")
	}
	for _, mode := range []cfg.AuthMode{cfg.ClientCertificate, cfg.Basic} {
		t.Log("apply", mode)
		next := current
		settings := cfg.Defaults()
		settings.AuthMode = mode
		settings.Limits.MaxConnections = 1234
		b, _ := json.Marshal(settings)
		next.SettingsJSON = string(b)
		next.ConfigVersionMS++
		payload := operations.SettingsUpdate{OperationID: util.New(), NodeID: state.NodeID, Masque: &next, PreviousMasque: &current}
		reason, e := adapter.Apply(ctx, util.New(), payload, false)
		if e != nil || reason != "" {
			t.Fatal(reason, e, docker("", "journalctl", "-u", "lazgate-masque-agent", "--no-pager", "-n", "20"))
		}
		if reason, e = adapter.Publish(payload); e != nil || reason != "" {
			t.Fatal(reason, e)
		}
		current = next
	}
	t.Log("domain certificate change and rollback")
	changed := current
	changed.EndpointHost = "new.example.com"
	changed.ConfigVersionMS++
	domainUpdate := operations.SettingsUpdate{OperationID: util.New(), NodeID: state.NodeID, Masque: &changed, PreviousMasque: &current}
	if reason, e := adapter.Apply(ctx, util.New(), domainUpdate, false); e != nil || reason != "" {
		t.Fatal("domain apply", reason, e)
	}
	docker("", "openssl", "x509", "-in", "/etc/masque/certs/server.crt", "-noout", "-checkhost", "new.example.com")
	if reason, e := adapter.Apply(ctx, util.New(), domainUpdate, true); e != nil || reason != "" {
		t.Fatal("domain rollback", reason, e)
	}
	docker("", "openssl", "x509", "-in", "/etc/masque/certs/server.crt", "-noout", "-checkhost", "vpn.example.com")
	docker("", "certbot", "renew", "--force-renewal", "--non-interactive", "--no-random-sleep-on-renew")
	t.Log("rollback on occupied HTTP/2 port")
	next := current
	settings = cfg.Defaults()
	settings.Listeners = []cfg.Listener{{Transport: cfg.HTTP2, Port: 22}}
	b, _ := json.Marshal(settings)
	next.SettingsJSON = string(b)
	next.ConfigVersionMS++
	p := operations.SettingsUpdate{OperationID: util.New(), NodeID: state.NodeID, Masque: &next, PreviousMasque: &current}
	handler := operations.NewSettingsUpdateHandler(adapter)
	result, err := handler.Handle(ctx, p.Message(operations.SettingsApply))
	if err != nil || len(result.Next) != 1 || result.Next[0].Type != operations.SettingsRollback {
		t.Fatalf("expected rollback for occupied TCP/22: %+v %v", result, err)
	}
	if ufwMode == "1" {
		docker("", "sh", "-ec", `iptables -C ufw-user-input -p udp --dport 443 -j ACCEPT
iptables -C ufw-user-input -p tcp --dport 22 -j ACCEPT`)
	}
	result, err = handler.Handle(ctx, result.Next[0])
	if err != nil || result.OperationState != "restored" {
		t.Fatalf("rollback: %+v %v", result, err)
	}
	if ufwMode == "1" {
		docker("", "sh", "-ec", `iptables -C ufw-user-input -p udp --dport 443 -j ACCEPT
iptables -C ufw-user-input -p tcp --dport 22 -j ACCEPT`)
		t.Log("rollback after an occupied port restored the original UDP rule and preserved SSH")
	}
	if got := strings.TrimSpace(docker("", "systemctl", "is-active", "laz-masque.service", "lazgate-masque-agent.service")); got != "active\nactive" {
		t.Fatal(got)
	}
	if ufwMode == "1" {
		instance, e := st.GetActiveNodeInstance(state.NodeID)
		if e != nil {
			t.Fatal(e)
		}
		active, e := st.GetActiveAgentInstallation(instance.ID)
		if e != nil {
			t.Fatal(e)
		}
		procedure, e := uninstall.ProcedureVersion.Path(uninstall.Masque)
		if e != nil {
			t.Fatal(e)
		}
		docker("", "sh", "-ec", `
/bin/sh "$1" ufw-inspect "$2" 4 24443 tcp | grep -Fx 'LAZGATE_UFW_RECORD absent'
/bin/sh "$1" resources
iptables -C ufw-user-input -p tcp --dport 24443 -j ACCEPT
LC_ALL=C ufw status | grep -F 'fixture external listener'
iptables -C ufw-user-input -p tcp --dport 22 -j ACCEPT
`, "fixture", procedure, active.ID.String())
		if node, e := st.GetNode(state.NodeID); e != nil || node.ID != state.NodeID {
			t.Fatalf("firewall cleanup removed server-side node registration: %+v, %v", node, e)
		}
	}

}

// Two live VPNs share a managed Caddy on the same host. Test the surviving
// data plane through the registered MASQUE configuration after Hysteria cleanup.
func testSharedVPNOnUFW(t *testing.T, docker func(string, ...string) string, hysteria string, probeMasque func(bool), reboot func() func(bool)) func(bool) {
	t.Helper()
	binary, err := os.ReadFile(hysteria)
	if err != nil {
		t.Fatal(err)
	}
	owner := util.New()
	docker("set -eu\n"+uninstall.PrepareScript(uninstall.Caddy)+uninstall.FinishScript(uninstall.Caddy)+
		uninstall.PrepareInstallationScript(uninstall.Hysteria, owner), "/bin/sh", "-s")
	docker(string(binary), "sh", "-ec", "umask 022; cat >/usr/local/bin/hysteria; chmod 755 /usr/local/bin/hysteria")
	procedure, err := uninstall.ProcedureVersion.Path(uninstall.Hysteria)
	if err != nil {
		t.Fatal(err)
	}
	docker("set -eu\n"+uninstall.FinishScript(uninstall.Hysteria)+`
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq caddy >/tmp/ufw-shared-apt.log 2>&1 || { cat /tmp/ufw-shared-apt.log; exit 1; }
systemctl disable --now caddy.service
install -d /opt/lazgate/bin /opt/lazgate/caddy-sites /etc/hysteria
install /usr/bin/caddy /opt/lazgate/bin/caddy
cat >/opt/lazgate/Caddyfile <<'CONFIG'
{
  servers {
    protocols h1 h2
  }
}
import /opt/lazgate/caddy-sites/*.caddy
CONFIG
for profile in hysteria masque; do
    cat >"/opt/lazgate/caddy-sites/$profile.caddy" <<CONFIG
# LazGate route owner: $profile
http://$profile.fixture {
  handle /.well-known/acme-challenge/* {
    respond "$profile"
  }
}
CONFIG
done
cat >/etc/systemd/system/lazgate-caddy.service <<'UNIT'
[Service]
ExecStart=/opt/lazgate/bin/caddy run --config /opt/lazgate/Caddyfile --adapter caddyfile
ExecReload=/opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile

[Install]
WantedBy=multi-user.target
UNIT
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=hysteria.fixture \
  -keyout /etc/hysteria/key.pem -out /etc/hysteria/cert.pem >/tmp/ufw-shared-tls.log 2>&1
cat >/etc/hysteria/config.yaml <<'CONFIG'
listen: :35600
tls:
  cert: /etc/hysteria/cert.pem
  key: /etc/hysteria/key.pem
auth:
  type: password
  password: shared-fixture
CONFIG
cat >/etc/systemd/system/hysteria-server.service <<'UNIT'
[Service]
ExecStart=/usr/local/bin/hysteria server --config /etc/hysteria/config.yaml

[Install]
WantedBy=multi-user.target
UNIT
cat >/root/hysteria-fixture-client.yaml <<'CONFIG'
server: 192.0.2.1:35600
auth: shared-fixture
tls:
  insecure: true
CONFIG
open_listener() {
    digest=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
    raw=$(/bin/sh "$procedure" ufw-open "$owner" 4 "$1" "$digest" "$2" active)
    marker=$(printf '%s\n' "$raw" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
    /bin/sh "$procedure" ufw-confirm "$owner" 4 "$1" "$marker" "$2"
}
procedure=$1
owner=$2
open_listener 35600 udp
if ! iptables -C ufw-user-input -p tcp --dport 80 -j ACCEPT 2>/dev/null; then open_listener 80 tcp; fi
systemctl daemon-reload
systemctl enable --now lazgate-caddy.service hysteria-server.service
`, "/bin/sh", "-s", "--", procedure, owner.String())
	probeBoth := func() {
		docker("", "sh", "-ec", `
challenge() {
    ip netns exec ufw-probe curl --fail --silent --retry 5 --retry-connrefused \
        -H "Host: $1.fixture" http://192.0.2.1/.well-known/acme-challenge/fixture
}
test "$(challenge hysteria)" = hysteria
test "$(challenge masque)" = masque
ip netns exec ufw-probe timeout 10 /usr/local/bin/hysteria -c /root/hysteria-fixture-client.yaml ping 127.0.0.1:80
`)
		probeMasque(true)
	}
	probeBoth()
	if reboot != nil {
		probeMasque = reboot()
		probeBoth()
	}
	docker("", "sh", "-ec", `
/bin/sh "$1" resources
if iptables -C ufw-user-input -p udp --dport 35600 -j ACCEPT 2>/dev/null; then exit 1; fi
test "$(ip netns exec ufw-probe curl -fsS -H 'Host: masque.fixture' http://192.0.2.1/.well-known/acme-challenge/fixture)" = masque
`, "fixture", procedure)
	probeMasque(true)
	caddyProcedure, err := uninstall.ProcedureVersion.Path(uninstall.Caddy)
	if err != nil {
		t.Fatal(err)
	}
	docker("", "sh", "-ec", `
rm /opt/lazgate/caddy-sites/masque.caddy
/bin/sh "$1" collect-shared
test ! -e /etc/systemd/system/lazgate-caddy.service
`, "fixture", caddyProcedure)
	return probeMasque
}

func testFirewallContinuationAfterSSHDrop(t *testing.T, ctx context.Context, state installState, installer *Installer) {
	t.Helper()
	const secret = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	transport, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "journal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	store, err := journal.New(transport, secret)
	if err != nil {
		t.Fatal(err)
	}
	protected, err := securequeue.WrapSecrets(transport, secret)
	if err != nil {
		t.Fatal(err)
	}
	fresh := installer.freshFirewallSSH(state)
	const listRules = "iptables -S ufw-user-input"
	initial, err := fresh(provisioning.ObservationContext(ctx), listRules)
	if err != nil {
		t.Fatal(err)
	}
	op := operations.Operation{ID: util.New(), NodeID: state.NodeID, Initiator: queue.ServerActorID, Kind: operations.FirewallTransitReconcile}
	payload, err := json.Marshal(map[string]util.UUID{"operation_id": op.ID, "node_id": op.NodeID})
	if err != nil {
		t.Fatal(err)
	}
	message := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: op.Kind, Payload: payload,
		Status: queue.StatusPending, ExpirationBase: time.Now(), AvailableAt: time.Now()}
	if err := store.StartOperation(ctx, op, "node:"+op.NodeID.String(), message); err != nil {
		t.Fatal(err)
	}
	runWorker := func(disconnect bool, terminal string) operations.Operation {
		worker, err := operations.New(protected, store, queue.ServerActorID, nil)
		if err != nil {
			t.Fatal(err)
		}
		confirm := fresh
		if disconnect {
			confirm = func(ctx context.Context, script string) (string, error) {
				if strings.Contains(script, "ufw-confirm") {
					return fresh(ctx, pauseUFWReloadAndDropSSH)
				}
				return fresh(ctx, script)
			}
		}
		worker.Register(op.Kind, operations.FirewallTransitMonitor{
			GetNode: func(id util.UUID) (model.Node, error) {
				return model.Node{ID: id, Type: model.NodeTypeNativeMasque, Status: model.StatusActive}, nil
			},
			Checks: map[model.NodeType]operations.FirewallTransitCheck{
				model.NodeTypeNativeMasque: func(ctx context.Context, id util.UUID, _ bool) (bool, error) {
					if id != state.NodeID {
						return false, fmt.Errorf("unexpected node %s", id)
					}
					err := provisioning.EnsureUFWListener(ctx, fresh, confirm, uninstall.Masque, state.Input.SSHHost, state.InstallationID, firewall.UDP, 29443)
					return err == nil, err
				},
			},
		})
		runCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			worker.Run(runCtx)
		}()
		defer func() { cancel(); <-done }()
		for i := 0; i < 120; i++ {
			got, err := store.GetOperation(ctx, op.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.State == terminal {
				return got
			}
			time.Sleep(250 * time.Millisecond)
		}
		t.Fatalf("operation %s did not reach %s", op.ID, terminal)
		return operations.Operation{}
	}
	failed := runWorker(true, "failed")
	if !failed.Continuation.Available {
		t.Fatalf("failed operation cannot be continued: %+v", failed)
	}
	out, err := fresh(ctx, `set -eu
test -s /run/lazgate-test-reload/entered
test ! -e /run/lazgate-test-reload/finished
kill -0 "$(cat /run/lazgate-test-reload/entered)"
systemctl is-active --quiet lazgate-test-journal-ufw-reload.service
rm /etc/ufw/before.init
touch /run/lazgate-test-reload/release
printf '%s\n' 'SSH lost while ufw reload was executing its before.init hook'
`)
	if err != nil {
		t.Fatalf("reload was not still executing after SSH loss: %v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(out))
	restored, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	for {
		out, err := fresh(provisioning.ObservationContext(restored),
			"test -e /run/lazgate-test-reload/released && test -e /run/lazgate-test-reload/finished && "+listRules)
		if err == nil && out == initial {
			break
		}
		select {
		case <-restored.Done():
			t.Fatal("local watchdog did not restore the original rules over a fresh SSH connection")
		case <-time.After(time.Second):
		}
	}
	if err := store.ContinueOperation(ctx, op.ID, op.Initiator, failed.AttemptID); err != nil {
		t.Fatal(err)
	}
	completed := runWorker(false, "done")
	if len(completed.Attempts) != 2 || completed.AttemptID == failed.AttemptID {
		t.Fatalf("continuation did not retain the interrupted attempt: %+v", completed)
	}
	out, err = fresh(provisioning.ObservationContext(ctx), listRules)
	if err != nil || strings.Count(out, "--dport 29443 ") != 1 {
		t.Fatalf("expected one rule after continuation: %v\n%s", err, out)
	}
	t.Log("same journal operation completed after SSH loss, local watchdog rollback and worker restart")
}

// Only this disposable fixture installs an init hook. The second SSH session
// must see the hook process still alive before allowing the real reload to exit.
const pauseUFWReloadAndDropSSH = `set -eu
test ! -e /etc/ufw/before.init && test ! -L /etc/ufw/before.init
mkdir /run/lazgate-test-reload
cat >/etc/ufw/before.init <<'TEST_HOOK'
#!/bin/sh
set -eu
dir=/run/lazgate-test-reload
printf '%s\n' "$$" >"$dir/entered.next"
mv "$dir/entered.next" "$dir/entered"
for attempt in $(seq 1 250); do
    if test -e "$dir/release"; then
        touch "$dir/released"
        exit 0
    fi
    sleep .1
done
exit 1
TEST_HOOK
chmod 700 /etc/ufw/before.init
systemd-run --quiet --no-block --unit=lazgate-test-journal-ufw-reload \
    /bin/sh -ec 'ufw reload; touch /run/lazgate-test-reload/finished'
for attempt in $(seq 1 100); do
    test ! -s /run/lazgate-test-reload/entered || break
    sleep .1
done
test -s /run/lazgate-test-reload/entered
kill -KILL "$$"
`

func setupUFWPacketProbe(t *testing.T, ctx context.Context, container string, docker func(string, ...string) string, username, password string, dualStack, checkUnrelated bool) func(bool) {
	t.Helper()
	runDocker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	network := runDocker("inspect", "-f", "{{range $name, $value := .NetworkSettings.Networks}}{{$name}}{{end}}", container)
	echo := runDocker("run", "-d", "--network", network, "python:3.12-slim", "python3", "-u", "-c", `
import asyncio

class Echo(asyncio.DatagramProtocol):
    def connection_made(self, transport):
        self.transport = transport

    def datagram_received(self, data, peer):
        self.transport.sendto(data, peer)

async def tcp(reader, writer):
    try:
        while data := await reader.read(4096):
            writer.write(data)
            await writer.drain()
    finally:
        writer.close()

async def main():
    loop = asyncio.get_running_loop()
    transport, _ = await loop.create_datagram_endpoint(Echo, local_addr=("0.0.0.0", 28443))
    try:
        async with await asyncio.start_server(tcp, "0.0.0.0", 28443) as server:
            await server.serve_forever()
    finally:
        transport.close()

asyncio.run(main())
`)
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "rm", "-f", echo).CombinedOutput(); err != nil {
			t.Errorf("remove echo container: %v\n%s", err, out)
		}
	})
	address := runDocker("inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", echo)
	if net.ParseIP(address) == nil {
		t.Fatalf("missing echo target address %q", address)
	}
	docker("", "sh", "-ec", `
ip netns add ufw-probe
ip link add probe0 type veth peer name client0
ip link set client0 netns ufw-probe
ip addr add 192.0.2.1/30 dev probe0
ip link set probe0 up
ip -n ufw-probe link set lo up
ip -n ufw-probe addr add 192.0.2.2/30 dev client0
ip -n ufw-probe link set client0 up
ip -n ufw-probe route add default via 192.0.2.1
for attempt in $(seq 1 10); do
    if timeout 1 bash -c 'exec 3<>/dev/tcp/$1/28443' probe "$1"; then break; fi
    sleep 1
done
timeout 2 bash -c 'exec 3<>/dev/tcp/$1/28443' probe "$1"
if test "$2" = true && ip netns exec ufw-probe timeout 2 bash -c 'exec 3<>/dev/tcp/$1/28443' probe "$1"; then
    echo 'UFW permitted unrelated routed traffic' >&2
    exit 1
fi
`, "fixture", address, strconv.FormatBool(checkUnrelated))
	return func(connectIP bool) {
		t.Helper()
		target := net.JoinHostPort(address, "28443")
		for _, listener := range []struct{ transport, port string }{{"http3", "443"}, {"http2", "24443"}} {
			args := []string{"ip", "netns", "exec", "ufw-probe", "timeout", "35", "/usr/local/bin/laz-masque-probe", "vpn.example.com:" + listener.port, "--transport", listener.transport,
				"--resolve", "192.0.2.1", "--insecure", "--username", username, "--password-stdin"}
			args = append(args, "--tcp-target", target, "--tcp-mode", "echo", "--udp-target", target, "--udp-mode", "echo")
			if connectIP && dualStack {
				ipv6 := append(append([]string(nil), args...), "--connect-ip", "--ip-target", "[2001:db8:18::2]:28443", "--ip-mode", "echo")
				t.Log(docker(password+"\n", ipv6...))
				docker("", "grep", "-q", "^2001:db8:18::1$", "/tmp/ufw-fixture-v6.log")
			}
			if connectIP {
				args = append(args, "--connect-ip", "--ip-target", target, "--ip-mode", "echo")
			}
			t.Log(docker(password+"\n", args...))
		}
	}
}

func integrationServerCertificate(t *testing.T) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"host.docker.internal"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	cert, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})
}
