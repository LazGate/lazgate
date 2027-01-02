package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	pb "laz/generated/nodeproto/shoes"
	"laz/internal/common/digest"
	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/queue"
	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/shoes"
	"laz/internal/server/agent/shoes/testfixture"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"laz/internal/server/subscriptions"
)

// The panel resolves only a synthetic domain. The test runs alone in a child
// process so no other package test can observe this resolver.
func testPanelDNS(t *testing.T) {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		b := make([]byte, 4096)
		for {
			n, remote, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(b[:n]) != nil || len(m.Questions) != 1 {
				continue
			}
			q := m.Questions[0]
			m.Response, m.RecursionAvailable = true, true
			m.Additionals = nil
			if q.Name.String() != "test.example.org." {
				m.RCode = dnsmessage.RCodeNameError
			} else if q.Type == dnsmessage.TypeA {
				m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class, Type: q.Type}, Body: &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}}}}
			}
			raw, err := m.Pack()
			if err == nil {
				pc.WriteTo(raw, remote)
			}
		}
	}()
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "udp4", pc.LocalAddr().String())
	}}
}

func TestDisposableShoesPanel(t *testing.T) {
	if os.Getenv("SHOES_PANEL") != "1" {
		t.Skip("requires deploy/dev/shoes/test.sh")
	}
	if os.Getenv("SHOES_PANEL_CHILD") != "1" {
		c := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestDisposableShoesPanel$", "-test.v")
		c.Env = append(os.Environ(), "SHOES_PANEL_CHILD=1")
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		if e := c.Run(); e != nil {
			t.Fatal(e)
		}
		return
	}
	testPanelDNS(t)
	container := os.Getenv("SHOES_INSTALL_FIXTURE")
	if len(container) != 64 || strings.Trim(container, "0123456789abcdef") != "" {
		t.Fatal("requires a disposable host")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 9*time.Minute)
	defer cancel()
	docker := func(input, script string) (string, error) {
		c := exec.CommandContext(ctx, "docker", "exec", "-i", container, "sh", "-ec", "test -f /run/shoes-disposable-fixture\n"+script)
		c.Stdin = strings.NewReader(input)
		out, e := c.Output()
		return strings.TrimSpace(string(out)), e
	}
	portRaw, err := exec.CommandContext(ctx, "docker", "port", container, "22/tcp").Output()
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(string(portRaw)), "127.0.0.1:"))
	if err != nil {
		t.Fatal(err)
	}
	machine, err := docker("", "uname -m")
	arch := map[string]string{"aarch64": "arm64", "x86_64": "amd64"}[machine]
	if err != nil || arch == "" {
		t.Fatal("unexpected architecture", err)
	}
	pass, err := token.New()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = docker("root:"+pass.String()+"\n", "chpasswd"); err != nil {
		t.Fatal(err)
	}
	roots, key := testfixture.ServerCertificate(t)
	if _, err = docker(string(roots), "cat >/usr/local/share/ca-certificates/panel.crt; update-ca-certificates"); err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(roots, key)
	if err != nil {
		t.Fatal(err)
	}
	assets := os.Getenv("SHOES_INSTALL_ASSETS")
	fork, agent := "shoes-linux-"+arch, "lazgate-shoes-agent-linux-"+arch
	read := func(path string) []byte {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	initial := read(filepath.Join(assets, "fork", fork))
	measure := os.Getenv("SHOES_PANEL_METER") == "1"
	var replacement []byte
	if !measure {
		replacement = read(os.Getenv("SHOES_NEXT_BUILD"))
		if bytes.Equal(initial, replacement) {
			t.Fatal("alternate build required")
		}
	}
	agentBin := read(filepath.Join(assets, "agent", agent))
	manifest := []byte(fmt.Sprintf(`{"version":"dev","components":{"shoes-agent":{"version":"dev","binaries":{"%s":{"sha256":"%s"}},"steps":[]}}}`, arch, digest.Sum256(agentBin)))
	var upgrade atomic.Bool
	catalog := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Log(r.Method, r.URL.Path)
		bin := initial
		if upgrade.Load() {
			bin = replacement
		}
		switch r.URL.Path {
		case "/" + fork:
			w.Write(bin)
		case "/" + agent:
			w.Write(agentBin)
		case "/release-v2.json":
			w.Write(manifest)
		case "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n%s  %s\n%s  release-v2.json\n", digest.Sum256(bin), fork, digest.Sum256(agentBin), agent, digest.Sum256(manifest))
		default:
			http.NotFound(w, r)
		}
	}))
	catalog.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	catalog.StartTLS()
	defer catalog.Close()
	base := strings.Replace(catalog.URL, "127.0.0.1", "host.docker.internal", 1)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	target := fmt.Sprintf("host.docker.internal:%d", listener.Addr().(*net.TCPAddr).Port)
	raw := newRouteTestStore(t)
	const secret = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	st, err := store.WrapSecrets(raw, secret)
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewUnstartedServer(nil)
	defer web.Close()
	origin := fmt.Sprintf("https://localhost:%d", web.Listener.Addr().(*net.TCPAddr).Port)
	srv := newTestServer(t, Config{SecretKey: secret, WebPrefix: "/admin", PublicBaseURL: origin, AgentGRPCTarget: target, AgentDownloadBase: base, ShoesReleaseBase: base}, st)
	srv.SetProvisioningAgentServerCertPEM(string(roots))
	var meter shoesTestMeter
	grpcServer := grpc.NewServer(grpc.StreamInterceptor(meter.intercept), grpc.Creds(credentials.NewTLS(&tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13, ClientAuth: tls.RequireAnyClientCert, VerifyPeerCertificate: func(chain [][]byte, _ [][]*x509.Certificate) error {
		if len(chain) == 0 {
			return errors.New("missing peer")
		}
		_, err := st.GetActiveAgentInstallationByCertificateFingerprint(digest.Sum256(chain[0]))
		return err
	}})))
	pb.RegisterAgentServer(grpcServer, srv.ShoesAgent())
	go grpcServer.Serve(listener)
	defer grpcServer.Stop()
	// Preload the same private ACME fixture used for queue tests. No external CA.
	guard := srv.worker.Guard
	srv.worker.Guard = func(c context.Context, m queue.Message) (*operations.Result, error) {
		if guard != nil {
			if r, e := guard(c, m); r != nil || e != nil {
				return r, e
			}
		}
		t.Log(m.Type)
		if m.Type == "shoes.install.register" {
			if _, e := docker("", testfixture.SeedCertificate); e != nil {
				return nil, e
			}
		}
		return nil, nil
	}
	done := make(chan struct{})
	go func() { defer close(done); srv.worker.Run(ctx) }()
	defer func() { cancel(); <-done }()
	session, cookie := createRouteTestAdminSession(t, srv, raw, "fixture", model.AdminRoleOwner)
	t.Setenv("LAZ_BOOTSTRAP_INVITE_FILE", filepath.Join(t.TempDir(), "bootstrap.json"))
	routes := srv.Routes()
	csrf := srv.adminAuth.NewCSRFToken(session.ID)
	request := func(method, path string, data any, check string, want int, out any) {
		t.Helper()
		body, e := json.Marshal(data)
		if e != nil {
			t.Fatal(e)
		}
		endpoint := "/admin/api/v1/nodes/" + path
		if strings.HasPrefix(path, "/") {
			endpoint = "/admin/api/v1" + path
		}
		r := apiTestRequest(method, endpoint, bytes.NewReader(body)).WithContext(ctx)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", csrf)
		r.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: cookie})
		if check != "" {
			r.Header.Set("X-Lazgate-Installation-Check", check)
		}
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s returned HTTP %d", method, path, w.Code)
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	ssh := map[string]any{"host": "127.0.0.1", "port": port}
	var observed struct{ Key provisioning.SSHHostKey }
	request("POST", "ssh-key", ssh, "", 200, &observed)
	actual, e := provisioning.ProbeSSHHostKey(ctx, "127.0.0.1", port)
	if e != nil || observed.Key != actual {
		t.Fatal("wrong test host key")
	}
	ssh["key"] = actual
	request("POST", "ssh-key/confirm", ssh, "", 200, nil)
	var job struct {
		ID util.UUID `json:"operation_id"`
	}
	wait := func() util.UUID {
		t.Helper()
		for {
			op, e := srv.operations.GetOperation(ctx, job.ID)
			if e != nil {
				t.Fatal(e)
			}
			if op.FinishedAtMS > 0 {
				if op.State != "done" {
					reason := ""
					if len(op.Steps) > 0 {
						reason = strings.ReplaceAll(op.Steps[len(op.Steps)-1].Reason, pass.String(), "[redacted]")
					}
					t.Fatalf("operation %s at %s: %.240s", op.State, op.CurrentStep, reason)
				}
				return op.NodeID
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	module := os.Getenv("LAZ_CSP_PLAYWRIGHT")
	browser := func(action string, node util.UUID) {
		t.Helper()
		pin := sha256.Sum256(web.Certificate().RawSubjectPublicKeyInfo)
		params := map[string]any{"url": web.URL, "cookieName": srv.adminAuth.CookieName(), "cookie": cookie, "csrf": csrf, "action": action, "node": node.String(), "pin": base64.StdEncoding.EncodeToString(pin[:])}
		if action == "install" {
			params["password"] = pass.String()
			params["port"] = port
		}
		input, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		c := exec.CommandContext(ctx, "node", "common/front/tests/shoes.panel.mjs", module)
		c.Stdin = bytes.NewReader(input)
		c.Stderr = os.Stderr
		receipt, err := c.Output()
		if err != nil {
			t.Fatal("wizard", err)
		}
		job.ID = util.UUID{}
		if json.Unmarshal(receipt, &job) != nil || (job.ID.IsZero() && action != "edit" && action != "maintenance") {
			t.Fatal("unexpected browser result", action)
		}
		t.Log("browser submitted", action)
	}
	if module != "" {
		web.Config.Handler = routes
		web.StartTLS()
		browser("install", util.UUID{})
	} else {
		enabled := false
		opts := config.Defaults()
		opts.Web = &config.Web{Mode: "auto", Content: "panel", Status: 200}
		input := shoes.InstallRequest{Settings: opts, SSHHost: "127.0.0.1", SSHPort: port, BootstrapUser: "root", BootstrapPassword: pass.String(), PublicDomain: "test.example.org", NodeName: "Panel", Region: "FI", OutgoingIPv6: provisioning.IPv6Off, AllowPackageUpgrade: &enabled}
		var report struct {
			OK     bool
			ID     string `json:"check_id"`
			Checks []struct{ ID, Status, Detail string }
		}
		request("POST", "install-shoes?check=1", input, "", 200, &report)
		if !report.OK || report.ID == "" {
			for _, c := range report.Checks {
				if c.Status == "error" {
					t.Log(c.ID, strings.ReplaceAll(c.Detail, pass.String(), "[redacted]"))
				}
			}
			t.Fatal("preflight failed")
		}
		invalid := input
		invalid.NodeName = "Changed"
		request("POST", "install-shoes", invalid, report.ID, 409, nil)
		request("POST", "install-shoes", input, report.ID, 202, &job)
		request("POST", "install-shoes", input, report.ID, 409, nil)
	}
	node := wait()
	check := func(expected []byte) {
		t.Helper()
		out, e := docker("", `systemctl is-active --quiet shoes
systemctl is-active --quiet lazgate-shoes-agent
curl --cacert /var/lib/shoes/acme/production/test.example.org/test.crt -fsS --resolve test.example.org:443:127.0.0.1 https://test.example.org/ |grep -q panel
sha256sum /usr/local/bin/shoes`)
		if e != nil || !strings.HasPrefix(out, digest.Sum256(expected).String()) {
			t.Fatal("unexpected installation", e)
		}
	}
	check(initial)
	t.Log("panel installation, SSH trust, admission binding and release digest verified")
	var policy struct{ ID util.UUID }
	request("POST", "/access-policies", map[string]any{"name": "Panel test", "allowed_node_ids": []util.UUID{node}, "connection_limit": 1}, "", 200, &policy)
	var enrollment struct {
		User    struct{ ID util.UUID }
		Results []struct{ Connection struct{ ID util.UUID } }
	}
	request("POST", "/enrollments", map[string]any{"username": "fixture-user", "connection_name": "fixture-phone", "node_ids": []util.UUID{node}, "policy_ids": []util.UUID{policy.ID}}, "", 201, &enrollment)
	if len(enrollment.Results) != 1 {
		t.Fatal("missing connection")
	}
	conn := enrollment.Results[0].Connection.ID
	profile, err := subscriptions.NewExporter(st).Build(enrollment.User.ID, conn, "hy2-uri", "")
	if err != nil {
		t.Fatal("HY2 export failed")
	}
	uri, err := url.Parse(profile.Body)
	if err != nil || uri.Host != "test.example.org:443" || uri.Scheme != "hy2" || uri.User == nil || !strings.HasPrefix(uri.User.Username(), conn.String()+":") {
		t.Fatal("unexpected HY2 endpoint")
	}
	if err := exec.CommandContext(ctx, "docker", "cp", os.Getenv("SHOES_GO_CLIENT"), container+":/var/tmp/go-client").Run(); err != nil {
		t.Fatal(err)
	}
	cfg, err := json.Marshal(map[string]any{"server": profile.Body, "tls": map[string]string{"ca": "/var/lib/shoes/acme/production/test.example.org/test.crt"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docker(string(cfg), `umask 077
cat >/var/tmp/profile.yaml
chmod +x /var/tmp/go-client
echo '127.0.0.1 test.example.org' >> /etc/hosts`); err != nil {
		t.Fatal(err)
	}
	if measure {
		meter.measure(t, ctx, st, node, policy.ID, request, docker)
		return
	}
	var expectedBytes int64
	probe := func() {
		t.Helper()
		if _, err := docker("", `timeout 15 /var/tmp/go-client speedtest -c /var/tmp/profile.yaml --data-size 131072 --disable-update-check >/var/tmp/client.log 2>&1
grep -q 'upload test complete' /var/tmp/client.log
grep -q 'download test complete' /var/tmp/client.log`); err != nil {
			t.Fatal("stock Go client failed with exported URI", err)
		}
		// Preserve the last interval before a deliberate restart. Production
		// does not force a telemetry collection on shutdown.
		expectedBytes += 2 * 131072
		until := time.Now().Add(75 * time.Second)
		for {
			now := time.Now()
			totals, err := st.UserTrafficTotalsFor(now.Add(-time.Hour).UnixMilli(), now.UnixMilli(), []util.UUID{enrollment.User.ID})
			if err != nil {
				t.Fatal(err)
			}
			got := totals[enrollment.User.ID].AllTimeBytes
			if got == expectedBytes {
				break
			}
			if got > expectedBytes || now.After(until) {
				t.Fatalf("panel counted %d bytes, expected %d", got, expectedBytes)
			}
			time.Sleep(time.Second)
		}
		t.Log("stock Go verified exported URI in both directions, panel total", expectedBytes)
	}
	probe()
	for _, update := range []bool{true, false} {
		upgrade.Store(update)
		if module != "" {
			browser("update", node)
		} else {
			request("POST", node.String()+"/commands", map[string]string{"type": shoes.UpdateFork}, "", 202, &job)
		}
		if wait() != node {
			t.Fatal("wrong node")
		}
		if update {
			check(replacement)
		} else {
			check(initial)
		}
		probe()
	}
	t.Log("panel upgrade and downgrade verified")

	if module != "" {
		browser("maintenance", node)
	} else {
		request("POST", node.String()+"/maintenance", map[string]string{}, "", 200, nil)
	}
	if _, e := docker("", `for i in $(seq 1 25);do
  if test "$(systemctl show -p ActiveState --value shoes)" = inactive;then exit 0;fi
  sleep 1
 done
 exit 1`); e != nil {
		t.Fatal("maintenance did not stop Shoes", e)
	}
	oldHash, e := docker("", "sha256sum /etc/shoes/config.yaml")
	if e != nil {
		t.Fatal(e)
	}
	if module != "" {
		browser("edit", node)
	} else {
		path := node.String() + "/shoes-settings"
		var settings struct {
			Version  int64                         `json:"config_version_ms"`
			Domain   string                        `json:"endpoint_host"`
			Port     uint16                        `json:"endpoint_port"`
			Obfs     bool                          `json:"obfs_enabled"`
			Settings config.Settings               `json:"settings"`
			Network  *provisioning.NetworkSettings `json:"network"`
		}
		request("GET", path, nil, "", 200, &settings)
		if settings.Settings.Web == nil || settings.Version == 0 {
			t.Fatal("incomplete settings response")
		}
		settings.Settings.Web.Content = "panel-edited"
		var report struct{ OK bool }
		request("POST", path, settings, "", 200, &report)
		if !report.OK {
			t.Fatal("deferred checks failed")
		}
		var saved struct{ Saved bool }
		request("PUT", path, settings, "", 200, &saved)
		if !saved.Saved {
			t.Fatal("not deferred")
		}
	}
	if hash, e := docker("", "sha256sum /etc/shoes/config.yaml"); e != nil || hash != oldHash {
		t.Fatal("settings written in maintenance")
	}
	if module != "" {
		browser("resume", node)
	} else {
		request("POST", node.String()+"/resume", map[string]string{"ssh_ip": "127.0.0.1"}, "", 202, &job)
	}
	if wait() != node {
		t.Fatal("wrong resumed node")
	}
	if out, e := docker("", `curl --cacert /var/lib/shoes/acme/production/test.example.org/test.crt -fsS --resolve test.example.org:443:127.0.0.1 https://test.example.org/`); e != nil || out != "panel-edited" {
		t.Fatal("deferred site not published", e)
	}
	probe()
	t.Log("panel maintenance, saved settings and resume verified")

	authBody, err := json.Marshal(map[string]string{"auth": uri.User.Username()})
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := func() string {
		t.Helper()
		out, err := docker("", `systemctl show -p MainPID --value shoes
sha256sum /etc/shoes/config.yaml`)
		if err != nil || strings.HasPrefix(out, "0\n") {
			t.Fatal("Shoes service unavailable")
		}
		return out
	}
	before := fingerprint()
	if _, err := docker("", "systemctl restart lazgate-shoes-agent"); err != nil {
		t.Fatal(err)
	}
	probe()
	if fingerprint() != before {
		t.Fatal("agent restart affected Shoes")
	}
	t.Log("durable baseline verified across agent restart")
	for _, action := range []string{"hold", "resume", "delete"} {
		request("POST", "/connections/"+conn.String()+"/"+action, map[string]string{}, "", 200, nil)
		until := time.Now().Add(20 * time.Second)
		for {
			reply, err := docker(string(authBody), "curl -fsS --unix-socket /run/lazgate-shoes-agent/auth.sock --data-binary @- http://localhost/auth")
			var auth struct {
				OK *bool
				ID string
			}
			if err != nil || json.Unmarshal([]byte(reply), &auth) != nil || auth.OK == nil {
				t.Fatal("invalid agent auth response", action)
			}
			if *auth.OK == (action == "resume") && (!*auth.OK || auth.ID == conn.String()) {
				break
			}
			if time.Now().After(until) {
				t.Fatal("authorization not synchronized", action)
			}
			time.Sleep(250 * time.Millisecond)
		}
		if action == "resume" {
			probe()
		} else if _, err := docker("", `rc=0
timeout 15 /var/tmp/go-client speedtest -c /var/tmp/profile.yaml --data-size 131072 --disable-update-check >/var/tmp/denied.log 2>&1 || rc=$?
test "$rc" = 1
grep -qi 'auth' /var/tmp/denied.log`); err != nil {
			t.Fatal("expected explicit Go client auth rejection", action)
		}
		if fingerprint() != before {
			t.Fatal("credential change restarted Shoes or changed YAML", action)
		}
		t.Log("verified authorization", action)
	}
}
