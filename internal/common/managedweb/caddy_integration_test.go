package managedweb

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This opt-in test owns fixed system paths and ports in a disposable container.
func TestCaddyIntegration(t *testing.T) {
	if os.Getenv("LAZ_CADDY_INTEGRATION") != "1" {
		t.Skip("requires disposable Docker container and Caddy")
	}
	if _, err := os.Stat("/.dockerenv"); err != nil || os.Getuid() != 0 {
		t.Fatal("run only as root in a disposable Docker container")
	}
	write := func(path, value string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value), mode); err != nil {
			t.Fatal(err)
		}
	}
	run := func(script string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "sh", "-c", script).CombinedOutput()
		return string(out), err
	}
	mustRun := func(script string) string {
		t.Helper()
		out, err := run(script)
		if err != nil {
			t.Fatalf("script: %v\n%s", err, out)
		}
		return out
	}
	if got := strings.TrimSpace(mustRun(ProbeScript)); got != "standalone" {
		t.Fatalf("initial probe: %s", got)
	}
	for port, body := range map[int]string{8088: "panel", 28263: "challenge-token", 28264: "masquerade", 28267: "shoes-site"} {
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if port == 28267 {
				if r.Host != "shoes.localhost" {
					http.Error(w, "wrong Shoes host", 400)
					return
				}
				if r.URL.Path == "/.well-known/acme-challenge/shoes-test" {
					_, _ = io.WriteString(w, "shoes-token")
					return
				}
			}
			if port == 28263 && (r.Host != "vpn.localhost" || r.URL.Path != "/.well-known/acme-challenge/token") {
				http.Error(w, "wrong ACME host/path", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, body)
		}), ReadHeaderTimeout: time.Second}
		go server.Serve(listener)
		t.Cleanup(func() { _ = server.Close() })
	}
	bin, err := os.ReadFile("/usr/bin/caddy")
	if err != nil {
		t.Fatal(err)
	}
	write("/opt/lazgate/bin/caddy", string(bin), 0755)
	write("/opt/lazgate/.lazgate-installation", "native-v1\n", 0600)
	write(RootConfig, `panel.localhost, admin.panel.localhost, client.panel.localhost {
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
`, 0644)
	write("/etc/systemd/system/lazgate-caddy.service", "[Service]\nUser=lazgate-caddy\nExecStart=/opt/lazgate/bin/caddy run --config /opt/lazgate/Caddyfile --adapter caddyfile\nExecReload=/opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile\n", 0644)
	write("/usr/local/bin/systemctl", `#!/bin/sh
case "$1:$3" in
  show:FragmentPath) echo /etc/systemd/system/lazgate-caddy.service; exit 0;;
  show:DropInPaths) exit 0;;
esac
if [ "$1" = reload ]; then
  exec /opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile
fi
exit 1
`, 0755)
	log, err := os.CreateTemp("", "caddy-test-log-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = log.Close()
		if t.Failed() {
			data, _ := os.ReadFile(log.Name())
			t.Log(string(data))
		}
	})
	cmd := exec.Command("/opt/lazgate/bin/caddy", "run", "--config", RootConfig, "--adapter", "caddyfile")
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:2019", time.Second)
		if err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Caddy did not start")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if got := strings.TrimSpace(mustRun(ProbeScript)); got != "managed" {
		t.Fatalf("owned probe: %s", got)
	}
	mustRun(PrepareScript)
	mustRun(PrepareScript)
	udp, err := net.ListenPacket("udp", ":443")
	if err != nil {
		t.Fatalf("Caddy retained UDP 443: %v", err)
	}
	udp.Close()
	apply, err := ApplyScript("vpn.localhost", true)
	if err != nil {
		t.Fatal(err)
	}
	mustRun(apply)
	request := func(scheme, host, path string, code int, body string) {
		t.Helper()
		transport := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			_, port, _ := net.SplitHostPort(addr)
			return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
		}}
		defer transport.CloseIdleConnections()
		client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		response, err := client.Get(scheme + "://" + host + path)
		deadline := time.Now().Add(5 * time.Second)
		for err != nil && time.Now().Before(deadline) {
			time.Sleep(100 * time.Millisecond)
			response, err = client.Get(scheme + "://" + host + path)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		content, _ := io.ReadAll(response.Body)
		if response.StatusCode != code || (body != "" && string(content) != body) {
			t.Fatalf("%s %s: status=%d body=%q", host, path, response.StatusCode, content)
		}
	}
	request("http", "vpn.localhost", "/.well-known/acme-challenge/token", 200, "challenge-token")
	request("http", "vpn.localhost", "/", 301, "")
	request("https", "vpn.localhost", "/", 200, "masquerade")
	request("https", "panel.localhost", "/", 200, "panel")
	shoes, err := ShoesRouteScript("shoes.localhost", "127.0.0.1:28267", true)
	if err != nil {
		t.Fatal(err)
	}
	mustRun(shoes)
	request("http", "shoes.localhost", "/.well-known/acme-challenge/shoes-test", 200, "shoes-token")
	request("http", "shoes.localhost", "/", 301, "")
	request("https", "shoes.localhost", "/", 200, "shoes-site")
	collision, err := ShoesRouteScript("vpn.localhost", "127.0.0.1:28267", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = run(collision); err == nil {
		t.Fatal("Shoes replaced a Hysteria route")
	}
	request("https", "shoes.localhost", "/", 200, "shoes-site")
	request("https", "vpn.localhost", "/", 200, "masquerade")
	disabled, err := ShoesRouteScript("shoes.localhost", "127.0.0.1:28267", false)
	if err != nil {
		t.Fatal(err)
	}
	mustRun(disabled)
	request("http", "shoes.localhost", "/", 404, "")
	request("http", "shoes.localhost", "/.well-known/acme-challenge/shoes-test", 200, "shoes-token")
	snapshot := mustRun(SnapshotScript)
	conflict, _ := ApplyScript("panel.localhost", true)
	if out, err := run(conflict); err == nil {
		t.Fatalf("accepted panel domain: %s", out)
	}
	if now := mustRun(SnapshotScript); now != snapshot {
		t.Fatal("failed apply changed previous route")
	}
	changed, _ := ApplyScript("changed.localhost", false)
	mustRun(changed)
	request("https", "changed.localhost", "/", 404, "")
	mustRun(RestoreScript([]byte(snapshot)))
	request("https", "vpn.localhost", "/", 200, "masquerade")
	mustRun(RemoveScript)
	mustRun(RemoveScript)
	request("https", "panel.localhost", "/", 200, "panel")
}

// Export only launch scripts. The isolated test host runs a Pebble directory
// for Shoes and uses a separate local issuer on the browser-facing Caddy route.
func TestExportShoesCaddyFixture(t *testing.T) {
	dir := os.Getenv("LAZ_SHOES_CADDY_FIXTURE")
	if dir == "" {
		t.Skip("requires disposable Caddy fixture")
	}
	route, err := ShoesRouteScript("next.example.org", "127.0.0.1:28267", true)
	if err != nil {
		t.Fatal(err)
	}
	route = strings.Replace(route, "https://next.example.org {\n", "https://next.example.org {\n  tls internal\n", 1)
	guard := "set -eu\ntest -f /run/shoes-disposable-fixture\n"
	for name, script := range map[string]string{"root.caddy": rootContents, "shoes-web.sh": guard + route} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0644); err != nil {
			t.Fatal(err)
		}
	}
}
