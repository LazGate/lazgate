package shoes

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	pb "laz/generated/nodeproto/shoes"
	"laz/internal/common/digest"
	"laz/internal/common/protocol/cascade"
	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/queue"
	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/agent/shoes/testfixture"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"laz/internal/server/storage/securequeue"
	"laz/internal/server/storage/transport"
)

// TestDisposableInstall requires a fresh systemd fixture with SSH and a local
// release directory. Only the fixture receives the temporary root password.
func TestDisposableInstall(t *testing.T) {
	container := os.Getenv("SHOES_INSTALL_FIXTURE")
	assets := os.Getenv("SHOES_INSTALL_ASSETS")
	if container == "" || assets == "" {
		t.Skip("requires disposable Shoes installation fixture")
	}
	limit := 6 * time.Minute
	if os.Getenv("SHOES_DOMAIN_TIMEOUT") == "1" {
		limit = 23 * time.Minute
	}
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	if len(container) != 64 || strings.Trim(container, "0123456789abcdef") != "" {
		t.Fatal("invalid fixture ID")
	}
	machine, err := exec.CommandContext(ctx, "docker", "exec", container, "uname", "-m").Output()
	arch := map[string]string{"aarch64": "arm64", "x86_64": "amd64"}[strings.TrimSpace(string(machine))]
	if err != nil || arch == "" {
		t.Fatal("unsupported test architecture", err)
	}
	dir := t.TempDir()
	raw, err := store.OpenSQLite(filepath.Join(dir, "data.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	const secret = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	st, err := store.WrapSecrets(raw, secret)
	if err != nil {
		t.Fatal(err)
	}
	q, err := queue.OpenSQLite(filepath.Join(dir, "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()

	certPEM, keyPEM := testfixture.ServerCertificate(t)
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	bind := "127.0.0.1:0"
	if gateway := os.Getenv("SHOES_FIXTURE_GATEWAY"); gateway != "" {
		ip := net.ParseIP(gateway)
		if ip.To4() == nil || !ip.IsPrivate() {
			t.Fatal("expected a private fixture bridge address")
		}
		bind = net.JoinHostPort(gateway, "0")
	}
	listener, err := net.Listen("tcp", bind)
	if err != nil {
		t.Fatal(err)
	}
	journal, err := transport.New(q, secret)
	if err != nil {
		t.Fatal(err)
	}
	protected, err := securequeue.WrapSecrets(q, secret)
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(st, protected)
	hub.NodeStatus = func(id util.UUID) (string, error) {
		n, err := st.GetNode(id)
		return string(n.Status), err
	}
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

	githubRelease := os.Getenv("SHOES_TEST_GITHUB") == "1"
	if githubRelease && (os.Getenv("SHOES_NEXT_BUILD") != "" || os.Getenv("SHOES_INTERRUPT_DOWNLOAD") == "1") {
		t.Fatal("GitHub mode cannot serve alternate or interrupted fork downloads")
	}
	files := map[string][]byte{}
	fork := "shoes-linux-" + arch
	agent := "lazgate-shoes-agent-linux-" + arch
	for name, folder := range map[string]string{fork: "fork", agent: "agent"} {
		if githubRelease && name == fork {
			continue
		}
		b, e := os.ReadFile(filepath.Join(assets, folder, name))
		if e != nil {
			t.Fatal(e)
		}
		files["/"+name] = b
	}
	files["/release-v2.json"] = []byte(fmt.Sprintf(`{"version":"dev","components":{"shoes-agent":{"version":"dev","binaries":{"%s":{"sha256":"%s"}},"steps":[]}}}`, arch, digest.Sum256(files["/"+agent])))
	sums := ""
	for name, b := range files {
		sums += fmt.Sprintf("%s  %s\n", digest.Sum256(b), name[1:])
	}
	files["/checksums.txt"] = []byte(sums)
	if candidate := os.Getenv("SHOES_NEXT_BUILD"); candidate != "" {
		b, e := os.ReadFile(candidate)
		if e != nil {
			t.Fatal(e)
		}
		if digest.Sum256(b) == digest.Sum256(files["/"+fork]) {
			t.Fatal("expected a different compatible build")
		}
		files["/next/"+fork] = b
		files["/next/checksums.txt"] = []byte(fmt.Sprintf("%s  %s\n", digest.Sum256(b), fork))
		files["/damaged/"+fork] = b
		files["/damaged/checksums.txt"] = []byte(sums)
	}
	geoTest := os.Getenv("SHOES_TEST_GEO") == "1"
	if geoTest {
		if os.Getenv("SHOES_TEST_ROUTES") != "1" {
			t.Fatal("GeoIP requires the routing fixture")
		}
		testGeoFiles(t, files)
	}
	releases, err := net.Listen("tcp", bind)
	if err != nil {
		t.Fatal(err)
	}
	interrupt := os.Getenv("SHOES_INTERRUPT_DOWNLOAD") == "1"
	interruptAPT := os.Getenv("SHOES_INTERRUPT_PACKAGES") == "1"
	var packages atomic.Int32
	reject := make(chan chan struct{}, 1)
	var sessions sync.Map
	var interrupted, disconnected atomic.Bool
	web := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if interruptAPT && r.URL.Path == "/apt-running" {
			// The detached package job waits here until the panel attempts to poll it.
			if packages.Add(1) == 1 {
				dropped := make(chan struct{})
				reject <- dropped
				select {
				case <-dropped:
					w.WriteHeader(http.StatusNoContent)
				case <-time.After(35 * time.Second):
					http.Error(w, "no poll", 500)
				}
			} else {
				http.Error(w, "duplicate package operation", 500)
			}
			return
		}
		if b, ok := files[r.URL.Path]; ok {
			if interrupt && r.URL.Path == "/"+fork && interrupted.CompareAndSwap(false, true) {
				w.Write(b[:4096])
				w.(http.Flusher).Flush()
				sessions.Range(func(k, v any) bool {
					if k.(net.Conn).Close() == nil {
						disconnected.Store(true)
					}
					return true
				})
				b = b[4096:]
			}
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	})}
	go web.Serve(tls.NewListener(releases, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}))
	defer web.Close()
	source := fmt.Sprintf("https://host.docker.internal:%d", releases.Addr().(*net.TCPAddr).Port)
	installer := NewInstaller(st)
	installer.Hub = hub
	if !githubRelease {
		installer.ReleaseBase = source
	}
	installer.SetAgentServerCertPEM(string(certPEM))
	handler := SettingsOperation{Store: st, Hub: hub}
	installer.ConfirmConfiguration = handler.ConfirmInstalled
	target := fmt.Sprintf("host.docker.internal:%d", listener.Addr().(*net.TCPAddr).Port)
	install := func(container, domain, name string, opts config.Settings) (installState, util.UUID, func(string, string) string) {
		t.Helper()
		if len(container) != 64 || strings.Trim(container, "0123456789abcdef") != "" {
			t.Fatal("expected a disposable container ID")
		}

		docker := func(input string, command string) string {
			cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "sh", "-ec", "test -f /run/shoes-disposable-fixture\n"+command)
			cmd.Stdin = strings.NewReader(input)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("fixture command: %v %s", err, out)
			}
			return strings.TrimSpace(string(out))
		}
		portRaw, err := exec.CommandContext(ctx, "docker", "port", container, "22/tcp").Output()
		if err != nil {
			t.Fatal(err)
		}
		port, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(string(portRaw)), "127.0.0.1:"))
		if err != nil {
			t.Fatal(err)
		}
		if (interrupt || interruptAPT) && name == "Shoes" {
			port = forwardFixtureSSH(t, port, &sessions, reject)
		}
		hostArch := map[string]string{"aarch64": "arm64", "x86_64": "amd64"}[docker("", "uname -m")]
		if hostArch != arch {
			t.Fatal("unsupported fixture")
		}
		pass, err := token.New()
		if err != nil {
			t.Fatal(err)
		}
		docker("root:"+pass.String()+"\n", "chpasswd")
		key, err := provisioning.ProbeSSHHostKey(ctx, "127.0.0.1", port)
		if err != nil {
			t.Fatal(err)
		}
		if err = st.ConfirmSSHHostKey(ctx, "127.0.0.1", port, "", key); err != nil {
			t.Fatal(err)
		}
		docker(string(certPEM), "cat >/usr/local/share/ca-certificates/shoes-test.crt; update-ca-certificates")
		if githubRelease {
			docker("", ArtifactCheck(installer.ReleaseBase, source))
			t.Log("verified release and agent availability", installer.ReleaseBase)
		}
		if os.Getenv("SHOES_FIRST_ACME") == "1" {
			// HTTP and HTTP-01 must share this specific TCP address, without
			// also opening a wildcard listener. HTTPS remains dual-stack.
			addr := docker("", `getent ahostsv4 test.example.org | awk 'NR==1 {print $1}'`)
			if ip := net.ParseIP(addr); ip == nil || !ip.IsPrivate() || ip.To4() == nil {
				t.Fatal("missing test CA network address")
			}
			opts.Web.Mode = "manual"
			opts.Web.HTTP = net.JoinHostPort(addr, "80")
			opts.Web.HTTPS = "[::]:443"
		}
		if geoTest {
			docker(source, "cat >/run/test-geo-url; chmod 644 /run/test-geo-url")
			docker("", testGeoTransport)
			opts.BlockedCountries = []string{"FI", "SE"}
			opts.ACLYAML = "- conditions: {ip_cidr: ['192.0.2.0/24']}\n  action: allow"
		}
		// The adjacent service occupies TCP only. It must not block a UDP
		// endpoint on that port, but must reject a colliding HTTP listener.
		portSettings := opts
		portSettings.Port = 51820
		docker("", portGuard(portSettings, false))
		portSettings.Web = &config.Web{Mode: "manual", HTTP: "127.0.0.1:51820"}
		if got := docker("", "if (set -e; "+portGuard(portSettings, false)+"); then exit 1; fi"); !strings.Contains(got, "tcp port 51820 occupied") {
			t.Fatal("missed manual listener conflict", got)
		}
		op := operations.Operation{ID: util.New(), Initiator: util.New(), NodeName: name, Kind: "shoes.install"}
		if err := journal.ReserveBootstrap(ctx, op, "host:127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		installer.StartInstall(ctx, journal, op, InstallCommand{Request: InstallRequest{Settings: opts, SSHHost: "127.0.0.1", SSHPort: port, BootstrapUser: "root", BootstrapPassword: pass.String(), PublicDomain: domain, NodeName: name, Region: "FI", OutgoingIPv6: provisioning.IPv6Off}, ServerURL: "https://host.docker.internal", AgentGRPCTarget: target, AgentDownloadBase: source}, nil)
		armed := false
		var state installState
		var conn util.UUID
		status := runInstallQueue(t, ctx, protected, journal, st, installer, op.ID, interrupt && name == "Shoes", func(msg queue.Message) {
			if msg.Type == operations.InstallSystem {
				if !armed && interruptAPT && name == "Shoes" {
					armed = true
					docker(fmt.Sprintf("APT::Update::Pre-Invoke { \"curl --max-time 40 -fsS %s/apt-running\"; };\n", source), "cat >/etc/apt/apt.conf.d/99shoes-fixture")
				}
				return
			}
			if err := json.Unmarshal(msg.Payload, &state); err != nil {
				t.Fatal(err)
			}
			if msg.Type == "shoes.install.register" {
				if os.Getenv("SHOES_FIRST_ACME") == "1" {
					docker("", initialOrderFixture)
					return
				}
				// Seed valid durable ACME material so this scenario never contacts a public CA.
				docker("", strings.ReplaceAll(testfixture.SeedCertificate, "test.example.org", domain))
			}
			if msg.Type == "shoes.install.agent" {
				user, err := st.CreateUser(model.User{Username: "client-" + name})
				if err != nil {
					t.Fatal(err)
				}
				hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
				if err != nil {
					t.Fatal(err)
				}
				bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: state.NodeID, Protocol: model.ProtocolHysteria2, Name: "test"}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "secret", PasswordHash: string(hash)}})
				if err != nil {
					t.Fatal(err)
				}

				conn = bundle.Connection.ID
			}
		})
		if interruptAPT && name == "Shoes" {
			docker("", "rm /etc/apt/apt.conf.d/99shoes-fixture")
			if packages.Load() != 1 || len(reject) != 0 {
				t.Fatal("missing or repeated package transaction")
			}
			t.Log("verified package transaction despite interrupted SSH poll")
		}
		if interrupt && name == "Shoes" && len(status.Attempts) < 2 {
			t.Fatal("interruption did not create a new attempt")
		}
		public, err := json.Marshal(status)
		if err != nil {
			t.Fatal(err)
		}
		for label, value := range map[string]string{"bootstrap": pass.String(), "SSH": state.SSHKey, "mTLS": state.MTLS.NodeKeyPEM, "Salamander": opts.Salamander} {
			if value == "" {
				continue
			}
			for _, line := range strings.Split(value, "\n") {
				if len(line) > 12 && !strings.HasPrefix(line, "-----") && strings.Contains(string(public), line) {
					t.Fatalf("%s secret exposed in installation journal", label)
				}
			}
		}
		if conn.IsZero() {
			t.Fatal("missing account")
		}
		return state, conn, docker
	}
	opts := config.Defaults()
	opts.Salamander = "test-transport"
	opts.Web = &config.Web{Mode: "auto", Content: "fixture", Status: 200}
	state, conn, docker := install(container, "test.example.org", "Shoes", opts)
	if githubRelease {
		if state.ReleaseBase != ReleaseURL {
			t.Fatal("unexpected release source", state.ReleaseBase)
		}
		if got := docker("", "sha256sum /usr/local/bin/shoes"); got != releaseSHA256+"  /usr/local/bin/shoes" {
			t.Fatal("unexpected installed binary", got)
		}
		t.Log(docker("", "/usr/local/bin/shoes --version"))
	}
	if interrupt && (!interrupted.Load() || !disconnected.Load()) {
		t.Fatal("download fault not injected")
	}
	req := fmt.Sprintf(`{"auth":"%s:secret"}`, conn)
	if !strings.Contains(docker(req, "curl -fsS --unix-socket /run/lazgate-shoes-agent/auth.sock --data-binary @- http://localhost/auth"), conn.String()) {
		t.Fatal("authorization failed")
	}
	pid := func() string { return docker("", "systemctl show -p MainPID --value shoes.service") }
	if os.Getenv("SHOES_FIRST_ACME") == "1" {
		docker("", initialOrderVerified)
	}
	old := pid()
	if e := handler.ConfirmInstalled(ctx, state.NodeID, state.OperationID); e != nil {
		t.Fatal(e)
	}
	if old == "0" || pid() != old {
		t.Fatal("repeated apply restarted the service")
	}
	if why, e := installer.Upgrade(ctx, operations.RestartPayload{ID: util.New(), NodeID: state.NodeID, Command: UpdateFork, NodeType: model.NodeTypeNativeShoes}); e != nil || why != "" {
		t.Fatal(why, e)
	}
	if pid() != old {
		t.Fatal("unchanged binary restarted the service")
	}
	if got := docker("", "curl -fsS --cacert /var/lib/shoes/acme/production/test.example.org/test.crt --resolve test.example.org:443:127.0.0.1 https://test.example.org/"); got != "fixture" {
		t.Fatal("site mismatch")
	}
	if goBin := os.Getenv("SHOES_GO_CLIENT"); goBin != "" {
		if err := exec.CommandContext(ctx, "docker", "cp", goBin, container+":/var/tmp/go-client").Run(); err != nil {
			t.Fatal(err)
		}
		cfg, _ := json.Marshal(map[string]any{"server": "127.0.0.1:443", "auth": conn.String() + ":secret", "tls": map[string]string{"sni": "test.example.org", "ca": "/var/lib/shoes/acme/production/test.example.org/test.crt"}, "obfs": map[string]any{"type": "salamander", "salamander": map[string]string{"password": opts.Salamander}}})
		docker(string(cfg), `umask 077
cat >/var/tmp/go.yaml
chmod +x /var/tmp/go-client
/var/tmp/go-client speedtest -c /var/tmp/go.yaml --data-size 131072 --disable-update-check >/var/tmp/go.log 2>&1
grep 'upload test complete' /var/tmp/go.log
grep 'download test complete' /var/tmp/go.log
curl -fsS --unix-socket /run/shoes/management.sock http://localhost/stats|python3 -c 'import json,sys;r=json.load(sys.stdin)["users"];assert len(r)==1 and r[0]["rx"]==r[0]["tx"]==131072'`)
		docker("", `umask 077
sed 's/127[.]0[.]0[.]1:443/[::1]:443/g' /var/tmp/go.yaml >/var/tmp/go6.yaml
grep -Fq '[::1]:443' /var/tmp/go6.yaml
/var/tmp/go-client speedtest -c /var/tmp/go6.yaml --data-size 131072 --disable-update-check >/var/tmp/go6.log 2>&1
grep 'upload test complete' /var/tmp/go6.log
grep 'download test complete' /var/tmp/go6.log
curl -fsS --unix-socket /run/shoes/management.sock http://localhost/stats|python3 -c 'import json,sys;r=json.load(sys.stdin)["users"];assert len(r)==1 and r[0]["rx"]==r[0]["tx"]==262144'`)
		t.Log("stock Go client over IPv4 and IPv6 and both counters verified")
	}
	if os.Getenv("SHOES_FIRST_ACME") == "1" {
		return
	}
	if os.Getenv("SHOES_DOMAIN") == "1" {
		checkDomainChange(t, ctx, handler, state.NodeID, docker)
		return
	}
	if os.Getenv("SHOES_DEFERRED") == "1" {
		checkDeferredSettings(t, ctx, st, protected, journal, handler, state.NodeID, conn, docker)
		return
	}
	if os.Getenv("SHOES_REINSTALL") == "1" {
		checkReinstallation(t, ctx, installer, st, protected, journal, state, docker)
		return
	}
	if peer := os.Getenv("SHOES_EXIT_FIXTURE"); peer != "" {
		out := config.Defaults()
		exit, transit, remote := install(peer, "exit.example.org", "Exit", out)
		runPair(t, ctx, handler, state.NodeID, exit.NodeID, transit, docker, remote)
		return
	}
	if os.Getenv("SHOES_TEST_ROUTES") == "1" {
		if geoTest {
			sha := digest.Sum256(files["/geoip.dat"])
			docker("", fmt.Sprintf(`test "$(stat -c '%%U:%%G:%%a' /etc/shoes/geoip-%s.dat)" = root:shoes:640
grep -Fq '/etc/shoes/geoip-%s.dat' /etc/shoes/config.yaml`, sha, sha))
		}
		t.Log(docker("", "python3 /var/tmp/routes.py"))
		if geoTest {
			return
		}
	}
	// Revoke and restore the same UUID over the real manifest transport.
	// An unavailable authentication socket must not count as a denial.
	originalConfig := docker("", "sha256sum /etc/shoes/config.yaml")
	for _, desired := range []model.ConnectionStatus{model.ConnectionStatusHeld, model.ConnectionStatusActive} {
		change, e := st.UpdateConnectionDesiredStatus(conn, desired)
		if e != nil {
			t.Fatal(e)
		}
		cursor, e := hub.RefreshAuthApplied(ctx, state.NodeID, change.UserID)
		if e != nil || cursor < change.DesiredVersionMS {
			t.Fatal("auth synchronization failed", desired, cursor, e)
		}
		if _, e = st.FinalizeConnectionsForAuthSnapshot(state.NodeID, change.UserID, cursor); e != nil {
			t.Fatal(e)
		}
		var auth struct {
			OK bool
			ID string
		}
		response := docker(req, "curl -fsS --unix-socket /run/lazgate-shoes-agent/auth.sock --data-binary @- http://localhost/auth")
		if json.Unmarshal([]byte(response), &auth) != nil || auth.OK != (desired == model.ConnectionStatusActive) || (auth.OK && auth.ID != conn.String()) {
			t.Fatal("unexpected auth result", desired)
		}
		if pid() != old || docker("", "sha256sum /etc/shoes/config.yaml") != originalConfig {
			t.Fatal("credential operation changed the running service")
		}
	}
	t.Log("revocation and restoration without YAML change or restart verified")
	previous, err := st.GetHysteria2NodeConfig(state.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	updated := previous
	o, err := config.Decode([]byte(previous.SettingsJSON))
	if err != nil {
		t.Fatal(err)
	}
	o.Web.Content = "second"
	data, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	updated.SettingsJSON = string(data)
	updated.ConfigVersionMS++
	updated.UpdatedAt = time.Now().UTC()
	edit := operations.SettingsUpdate{DeferRecoveryCommit: true, OperationID: util.New(), NodeID: state.NodeID, Shoes: &updated, PreviousShoes: &previous}
	if reason, e := handler.Apply(ctx, util.New(), edit, false); e != nil || reason != "" {
		t.Fatal("apply", reason, e)
	}
	if old == pid() {
		t.Fatal("edited configuration did not restart")
	}
	// Lose SSH after the agent has replaced the file. The panel must retain
	// the old revision until it can confirm the same transaction on a new SSH session.
	editedPID := pid()
	docker("", "systemctl stop ssh.socket ssh.service")
	probe, stop := context.WithTimeout(ctx, 5*time.Second)
	_, lost := handler.SettingsRecovery(probe, edit, "commit")
	stop()
	if lost == nil {
		t.Fatal("commit succeeded without SSH")
	}
	stored, err := st.GetHysteria2NodeConfig(state.NodeID)
	if err != nil || stored.SettingsJSON != previous.SettingsJSON {
		t.Fatal("published unconfirmed configuration", err)
	}
	docker("", "systemctl start ssh.service")
	for _, action := range []string{"check", "commit", "commit"} {
		phase, err := handler.SettingsRecovery(ctx, edit, action)
		expected := "committed"
		if action == "check" {
			expected = "pending"
		}
		if err != nil || phase != expected || pid() != editedPID {
			t.Fatal("recovery after SSH loss", action, phase, err)
		}
	}
	t.Log("SSH loss and idempotent confirmation verified")
	if reason, e := handler.Publish(edit); e != nil || reason != "" {
		t.Fatal("publish", reason, e)
	}
	if got := docker("", "curl -fsS --cacert /var/lib/shoes/acme/production/test.example.org/test.crt --resolve test.example.org:443:127.0.0.1 https://test.example.org/"); got != "second" {
		t.Fatal("edited site mismatch")
	}
	t.Log("recovery transaction and edited website verified")
	if candidate := files["/next/"+fork]; candidate != nil {
		apply := func(path string, success bool) {
			installer.ReleaseBase = source + path
			why, e := installer.Upgrade(ctx, operations.RestartPayload{ID: util.New(), NodeID: state.NodeID, Command: UpdateFork, NodeType: model.NodeTypeNativeShoes})
			if e != nil || (why == "") != success {
				t.Fatalf("update %s: %v %q", path, e, why)
			}
		}
		check := func(expected []byte) {
			got := docker("", `systemctl is-active --quiet shoes
curl -fsS --unix-socket /run/shoes/management.sock http://localhost/health >/dev/null
sha256sum /usr/local/bin/shoes | cut -d' ' -f1`)
			if got != fmt.Sprint(digest.Sum256(expected)) {
				t.Fatal("unexpected active binary")
			}
		}
		original := files["/"+fork]
		before := pid()
		apply("/damaged", false)
		check(original)
		if pid() != before {
			t.Fatal("bad digest restarted service")
		}
		// An ordinary service startup error exercises the host rollback.
		// Limit fault injection to the candidate inode via the checksum guard.
		docker(fmt.Sprintf("%s  /usr/local/bin/shoes\n", digest.Sum256(original)), `cat >/run/expected-shoes
sed -i '/^\[Service\]/a ExecStartPre=/usr/bin/sha256sum --status -c /run/expected-shoes' /etc/systemd/system/shoes.service
systemctl daemon-reload`)
		apply("/next", false)
		check(original)
		if pid() == before {
			t.Fatal("startup failure did not exercise rollback")
		}
		docker("", `sed -i '/^ExecStartPre=.*expected-shoes/d' /etc/systemd/system/shoes.service
systemctl daemon-reload`)
		apply("/next", true)
		check(candidate)
		apply("", true)
		check(original)
		t.Log("digest rejection, systemd rollback, alternate build and return verified")
	}
	transition := func(from, to model.Status) {
		t.Helper()
		session := hub.Get(state.NodeID)
		if session == nil {
			t.Fatal("missing agent session before", to)
		}
		if err := st.TransitionNodeStatus(state.NodeID, from, to); err != nil {
			t.Fatal(err)
		}
		session.Close()
		until := time.Now().Add(35 * time.Second)
		for time.Now().Before(until) {
			if current := hub.Get(state.NodeID); current != nil && current != session {
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatal("agent did not reconnect in", to)
	}
	transition(model.StatusActive, model.StatusMaintenance)
	docker("", `for i in $(seq 1 20); do
 test "$(systemctl show -p ActiveState --value shoes)" = inactive && break
 sleep 1
done
test "$(systemctl show -p ActiveState --value shoes)" = inactive
systemctl is-active --quiet lazgate-shoes-agent
test -z "$(ss -H -lun 'sport = :443')"`)
	transition(model.StatusMaintenance, model.StatusResuming)
	docker("", `curl --retry 12 --retry-all-errors --retry-delay 1 -fsS --unix-socket /run/shoes/management.sock http://localhost/health >/dev/null`)
	transition(model.StatusResuming, model.StatusActive)
	if os.Getenv("SHOES_GO_CLIENT") != "" {
		docker("", `/var/tmp/go-client speedtest -c /var/tmp/go.yaml --data-size 131072 --disable-update-check >/var/tmp/resume.log 2>&1
grep 'upload test complete' /var/tmp/resume.log
grep 'download test complete' /var/tmp/resume.log`)
	}
	t.Log("maintenance, agent reconnect, resume and Go traffic verified")
	if os.Getenv("SHOES_TEST_CASCADE") == "1" {
		checkCascadeRollback(t, ctx, st, handler, state.NodeID, docker, pid)
	}
	if os.Getenv("SHOES_COEXIST") == "1" {
		script, e := uninstall.CleanupScript(uninstall.Shoes, state.InstallationID)
		if e != nil {
			t.Fatal(e)
		}
		docker("", `python3 /run/systemd_fixture.py --retain-for-removal
systemctl is-enabled --quiet lazgate-network.service
test -s /var/lib/lazgate/network/active.json`)
		docker(script, `test -s /run/hy2.pid
umask 077
cat >/run/cleanup.sh
find /var/lib/shoes/acme -type f -name state.json -exec sha256sum {} + >/run/acme.sha256
test -s /run/acme.sha256`)
		docker("ACK\n", "sh /run/cleanup.sh")
		docker("", `test ! -e /etc/shoes
test ! -e /usr/local/bin/shoes
test ! -e /usr/local/bin/lazgate-shoes-agent
sha256sum --check /run/acme.sha256
test ! -e /etc/systemd/system/lazgate-network.service
test ! -L /etc/systemd/system/multi-user.target.wants/lazgate-network.service
test ! -e /var/lib/lazgate/network/network.py
test ! -e /var/lib/lazgate/network/active.json
test "$(cat /var/tmp/net-fixture/net/ens3/gro_flush_timeout)" = 800000`)
		t.Log("Removed Shoes, preserved ACME")
	}
}

// Exercise the real panel-to-agent edit path. No DNS or public certificate
// is needed for an idle tunnel. Traffic tests run separately with two peers.
func checkCascadeRollback(t *testing.T, ctx context.Context, st *store.SecureStore, handler SettingsOperation, node util.UUID, docker func(string, string) string, pid func() string) {
	t.Helper()
	exit, err := st.CreateNode(model.Node{Type: model.NodeTypeNativeShoes, Name: "test-exit", Region: "FI", Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	opts := config.Defaults()
	opts.Port = 28444
	raw, err := json.Marshal(opts)
	if err != nil {
		t.Fatal(err)
	}
	target, err := st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: exit.ID, EndpointHost: "exit.example.org", EndpointPort: int(opts.Port), SettingsJSON: string(raw)})
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser(model.User{Username: "transit"})
	if err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("transit"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{NodeID: exit.ID, UserID: u.ID, Protocol: model.ProtocolHysteria2, Name: "transit"}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "transit", PasswordHash: string(hash)}})
	if err != nil {
		t.Fatal(err)
	}
	job := operations.CascadeUpdate{OperationID: util.New(), NodeID: node, Shoes: true}
	job.Plan.Link.ExitNodeID = exit.ID
	job.Plan.Link.ConnectionID = bundle.Connection.ID
	job.Plan.Membership.NodeID = node
	job.Plan.Membership.Policy = cascade.Policy{Default: cascade.Tunnel}
	signature := func() string {
		return docker("", "sha256sum /etc/shoes/config.yaml; stat -c '%U:%G:%a' /etc/shoes/config.yaml")
	}
	original := signature()
	docker("", "echo '127.0.0.1 exit.example.org next-exit.example.org' >> /etc/hosts")
	if err := handler.ApplyCascade(ctx, job); err != nil {
		t.Fatal("attach", err)
	}
	attached := signature()
	if attached == original {
		t.Fatal("cascade not applied")
	}
	docker("", `grep -Fq 'exit.example.org:28444' /etc/shoes/config.yaml
test "$(grep -c client_group: /etc/shoes/config.yaml)" = 1
systemctl reset-failed shoes || true
sed -i '/^\[Service\]/a ExecStartPre=/bin/sh -ec "! grep -Fq next-exit.example.org /etc/shoes/config.yaml"' /etc/systemd/system/shoes.service
systemctl daemon-reload`)
	previousPID := pid()
	target.EndpointHost = "next-exit.example.org"
	job.ExitHysteria = &target
	job.OperationID = util.New()
	if err := handler.ApplyCascade(ctx, job); err == nil {
		t.Fatal("expected node restart failure")
	}
	if attached != signature() || pid() == previousPID || pid() == "0" {
		t.Fatal("failed to restore the previous tunnel")
	}
	docker("", `systemctl is-active --quiet shoes
curl -fsS --unix-socket /run/shoes/management.sock http://localhost/health
sed -i '/^ExecStartPre=.*next-exit.example.org/d' /etc/systemd/system/shoes.service
systemctl daemon-reload`)
	job.OperationID = util.New()
	if err := handler.ApplyCascade(ctx, job); err != nil {
		t.Fatal("retry", err)
	}
	docker("", "grep -Fq 'next-exit.example.org:28444' /etc/shoes/config.yaml")
	job.Detach = true
	job.OperationID = util.New()
	if err := handler.ApplyCascade(ctx, job); err != nil {
		t.Fatal("detach", err)
	}
	if signature() != original {
		t.Fatal("unexpected configuration after detach")
	}
	t.Log("cascade attach, failed update, restoration, retry and detach verified")
}

// A private issuer cannot be added to the release binary's bundled roots.
// Pin the exact exit certificate in a fixture-only runtime copy. The panel,
// agent and durable YAML continue to use normal domain verification.
func runPair(t *testing.T, ctx context.Context, handler SettingsOperation, entry, exit, transit util.UUID, local, remote func(string, string) string) {
	t.Helper()
	pin := remote("", "openssl x509 -in /var/lib/shoes/acme/production/exit.example.org/test.crt -outform DER | sha256sum | cut -d' ' -f1")
	if len(pin) != 64 || strings.Trim(pin, "0123456789abcdef") != "" {
		t.Fatal("invalid test fingerprint")
	}
	local(pin, `umask 077
cat >/etc/shoes/exit.pin
chown root:shoes /etc/shoes/exit.pin
chmod 640 /etc/shoes/exit.pin
cat >/usr/local/bin/pair-start <<'SCRIPT'
#!/bin/sh
set -eu
pin=$(cat /etc/shoes/exit.pin)
sed -E "s/^( *)verify: true$/\\1verify: false\\n\\1server_fingerprints: ['$pin']/" /etc/shoes/config.yaml >/run/shoes/test.yaml
exec /usr/local/bin/shoes --no-reload /run/shoes/test.yaml
SCRIPT
chmod 755 /usr/local/bin/pair-start
mkdir -p /etc/systemd/system/shoes.service.d
printf '[Service]\nExecStart=\nExecStart=/usr/local/bin/pair-start\n' >/etc/systemd/system/shoes.service.d/test.conf
systemctl daemon-reload`)
	job := operations.CascadeUpdate{OperationID: util.New(), NodeID: entry, Shoes: true}
	job.Plan.Link.ExitNodeID = exit
	job.Plan.Link.ConnectionID = transit
	job.Plan.Membership.NodeID = entry
	job.Plan.Membership.Policy = cascade.Policy{Default: cascade.Tunnel, Rules: []cascade.Rule{{Kind: cascade.Network, Values: []string{"192.0.2.41/32"}, Action: cascade.Direct}}}
	if err := handler.ApplyCascade(ctx, job); err != nil {
		t.Fatal("pair attach", err)
	}
	check := func() {
		t.Helper()
		local("", "python3 /var/tmp/pair.py online")
		raw := remote("", "curl -fsS --unix-socket /run/shoes/management.sock http://localhost/stats")
		var snap struct {
			Users []struct {
				ID          string
				Connections int
				TX, RX      int64
			}
		}
		if json.Unmarshal([]byte(raw), &snap) != nil || len(snap.Users) != 1 {
			t.Fatal("invalid transit stats")
		}
		u := snap.Users[0]
		if u.ID != transit.String() || u.Connections != 1 || u.TX != 2 || u.RX != 8 {
			t.Fatal("unexpected transit usage", u.Connections, u.TX, u.RX)
		}
	}
	check()
	t.Log("two managed nodes, direct and tunneled TCP/UDP, one connection and exact transit usage verified")
	remote("", "systemctl stop shoes")
	local("", "python3 /var/tmp/pair.py offline")
	remote("", "systemctl start shoes; curl --retry 10 --retry-all-errors --retry-delay 1 -fsS --unix-socket /run/shoes/management.sock http://localhost/health")
	check()
	t.Log("direct traffic survived the exit outage, tunnel failed closed and recovered")
	// Change the exit while the route is in use, then reject that update at
	// the entry. The current exit revision must not be published prematurely.
	current, err := handler.Store.GetHysteria2NodeConfig(exit)
	if err != nil {
		t.Fatal(err)
	}
	next := current
	opts, err := config.Decode([]byte(current.SettingsJSON))
	if err != nil {
		t.Fatal(err)
	}
	opts.Salamander = "pair-change"
	raw, err := json.Marshal(opts)
	if err != nil {
		t.Fatal(err)
	}
	next.SettingsJSON = string(raw)
	next.ObfsEnabled = true
	next.ObfsType = "salamander"
	next.ObfsPassword = opts.Salamander
	next.UpdatedAt = time.Now().UTC()
	next.ConfigVersionMS = next.UpdatedAt.UnixMilli()
	edit := operations.SettingsUpdate{OperationID: util.New(), NodeID: exit, Shoes: &next, PreviousShoes: &current, DeferRecoveryCommit: true}
	digestCommand := "sha256sum /etc/shoes/config.yaml; stat -c '%U:%G:%a' /etc/shoes/config.yaml"
	beforeEntry, beforeExit := local("", digestCommand), remote("", digestCommand)
	local("", `sed -i '/^\[Service\]/a ExecStartPre=/bin/sh -ec "! grep -Fq pair-change /etc/shoes/config.yaml"' /etc/systemd/system/shoes.service.d/test.conf
systemctl reset-failed shoes || true
systemctl daemon-reload`)
	local("", `mkdir /run/pair-check
echo started >/run/pair-check/stage
systemd-run --unit=pair-check /usr/bin/python3 /var/tmp/pair.py monitor`)
	waitTraffic := func(stage string) {
		t.Helper()
		local("", `cd /run/pair-check
echo `+stage+` >stage.next
mv stage.next stage
for i in $(seq 1 60);do
 systemctl is-active --quiet pair-check
 if test -f `+stage+`; then exit 0;fi
 sleep 1
done
exit 1`)
	}
	waitTraffic("started")
	if reason, e := handler.Apply(ctx, util.New(), edit, false); e != nil || reason != "" {
		t.Fatal("change exit", reason, e)
	}
	if remote("", digestCommand) == beforeExit {
		t.Fatal("exit did not apply new settings")
	}
	job.OperationID = util.New()
	job.ExitHysteria = &next
	entryPID := local("", "systemctl show -p MainPID --value shoes")
	if e := handler.ApplyCascade(ctx, job); e == nil {
		t.Fatal("expected dependent failure")
	}
	if local("", "systemctl show -p MainPID --value shoes") == entryPID {
		t.Fatal("dependent restart failure not exercised")
	}
	if reason, e := handler.Apply(ctx, util.New(), edit, true); e != nil || reason != "" {
		t.Fatal("rollback exit", reason, e)
	}
	if local("", digestCommand) != beforeEntry || remote("", digestCommand) != beforeExit {
		t.Fatal("configuration not restored")
	}
	restored, err := handler.Store.GetHysteria2NodeConfig(exit)
	if err != nil || restored.ConfigVersionMS != current.ConfigVersionMS {
		t.Fatal("unexpected saved revision", err)
	}
	remote("", "curl --retry 10 --retry-all-errors --retry-delay 1 -fsS --unix-socket /run/shoes/management.sock http://localhost/health")
	waitTraffic("recovered")
	t.Log("dependent restart failed, both managed configurations restored and live TCP/UDP verified")
	local("", `sed -i '/^ExecStartPre=.*pair-change/d' /etc/systemd/system/shoes.service.d/test.conf
systemctl daemon-reload`)
	edit.OperationID = util.New()
	if reason, e := handler.Apply(ctx, util.New(), edit, false); e != nil || reason != "" {
		t.Fatal("retry exit", reason, e)
	}
	job.OperationID = util.New()
	if e := handler.ApplyCascade(ctx, job); e != nil {
		t.Fatal("retry dependent", e)
	}
	waitTraffic("updated")
	local("", `echo finish >/run/pair-check/stage
for i in $(seq 1 12); do
 if test "$(systemctl show -p ActiveState --value pair-check)" = inactive; then break; fi
 sleep 1
done
test "$(systemctl show -p ActiveState --value pair-check)" = inactive
test ! -f /run/wrong-destination
test "$(cat /run/pair-check/attempts)" -gt 12`)
	remote("", "test ! -f /run/wrong-destination")
	t.Log("live client survived dependent failure and retry without direct or tunnel misrouting")
	if phase, e := handler.SettingsRecovery(ctx, edit, "commit"); e != nil || phase != "committed" {
		t.Fatal("commit exit", phase, e)
	}
	if reason, e := handler.Publish(edit); e != nil || reason != "" {
		t.Fatal("publish exit", reason, e)
	}
	t.Log("both legs using independent Salamander settings, TCP and UDP verified")

}
