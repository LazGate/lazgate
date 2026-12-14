package installer

import (
	"context"
	"crypto/tls"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"laz/internal/common/security/token"
	"laz/internal/common/util"
)

func TestLauncherPublicGRPC(t *testing.T) {
	source, err := os.ReadFile("../../deploy/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, script, ok := strings.Cut(string(source), "<<'GRPC_RELAY' &\n")
	if !ok {
		t.Fatal("missing launcher relay")
	}
	script, _, ok = strings.Cut(script, "\nGRPC_RELAY\n")
	if !ok {
		t.Fatal("missing launcher relay terminator")
	}
	tlsServer := httptest.NewUnstartedServer(nil)
	tlsServer.EnableHTTP2 = true
	tlsServer.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS13}
	tlsServer.StartTLS()
	defer tlsServer.Close()
	v6, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	v6Server := httptest.NewUnstartedServer(nil)
	v6Server.Listener.Close()
	v6Server.Listener = v6
	v6Server.EnableHTTP2 = true
	v6Server.TLS = tlsServer.TLS.Clone()
	v6Server.StartTLS()
	defer v6Server.Close()
	_, port6, _ := net.SplitHostPort(v6.Addr().String())
	_, tlsPort, _ := net.SplitHostPort(tlsServer.Listener.Addr().String())
	// Use a private ephemeral port so tests can run concurrently.
	closed, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, closedPort, _ := net.SplitHostPort(closed.Addr().String())
	closed.Close()
	secret, err := token.New()
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{dir: t.TempDir(), state: State{Release: Release, ID: util.New(), Status: "done", Result: &Result{URL: "https://admin.example.com/login", GRPCFamilies: []int{4, 6}}}, access: Access{Secret: secret, Expires: time.Now().Add(time.Minute)}}
	cert := filepath.Join(e.dir, "agent-grpc.crt")
	if err = os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: tlsServer.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { e.launcherGRPCWithCertificate(w, r, cert) }))
	defer control.Close()
	_, port, _ := net.SplitHostPort(control.Listener.Addr().String())
	credentials := filepath.Join(e.dir, "curl")
	if err = os.WriteFile(credentials, []byte(fmt.Sprintf("header = \"Authorization: Bearer %s\"\n", secret.String())), 0600); err != nil {
		t.Fatal(err)
	}

	if err := atomicJSON(filepath.Join(e.dir, "state.json"), e.state); err != nil {
		t.Fatal(err)
	}
	session, err := token.New()
	if err != nil {
		t.Fatal(err)
	}
	e.sessions = map[token.Token]time.Time{session: time.Now().Add(time.Minute)}
	retry := func(want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:18089/api/grpc/retry", nil)
		req.Header.Set("Authorization", "Bearer "+session.String())
		req.Header.Set("Origin", "http://"+req.Host)
		result := httptest.NewRecorder()
		e.handler().ServeHTTP(result, req)
		if result.Code != want {
			t.Fatalf("retry status %d, want %d: %s", result.Code, want, result.Body.String())
		}
	}
	for i, tc := range []struct{ family, port, want string }{
		{"4", tlsPort, "verified"}, // dual-stack listener, A-only DNS (including domain=auto)
		{"4", closedPort, "pending"}, {"6", port6, "failed"}, {"4", tlsPort, "pending"}, {"6", port6, "verified"},
	} {
		if i == 1 {
			e.state.ID = util.New()
			if err := atomicJSON(filepath.Join(e.dir, "state.json"), e.state); err != nil {
				t.Fatal(err)
			}
		}
		if i == 3 {
			retry(http.StatusNoContent)
		}
		e.mu.Lock()
		receipt, err := e.prepareGRPCDNS(t.Context(), func(context.Context, string) ([]netip.Addr, error) {
			if i == 0 {
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			}
			return []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("::1")}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		next := e.grpcFamily(receipt)
		e.mu.Unlock()
		if next != tc.family {
			t.Fatalf("next family %s, expected %s", next, tc.family)
		}
		retry(http.StatusConflict)
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "bash", "-s", "--", port, receipt.nextAddress().String(), e.state.ID.String(), credentials, tc.family)
		cmd.Stdin = strings.NewReader(strings.Replace(script, "/9443\"", "/"+tc.port+"\"", 1))
		out, cmdErr := cmd.CombinedOutput()
		for {
			e.mu.Lock()
			status := e.grpcStatus()
			e.mu.Unlock()
			if status == tc.want {
				if i == 2 {
					r := e.grpcReceipt()
					if r.Targets[0].Status != "failed" || r.Targets[1].Status != "verified" {
						t.Fatal(r)
					}
				}
				break
			}
			if status != "checking" || ctx.Err() != nil {
				t.Fatalf("status %s, expected %s, relay %v: %s", status, tc.want, cmdErr, out)
			}
			time.Sleep(time.Millisecond)
		}
	}
	retry(http.StatusConflict)
}

func TestGRPCRecordsEveryAddress(t *testing.T) {
	receipt := grpcProbeReceipt{}
	for _, s := range []string{"192.0.2.1", "192.0.2.2", "2001:db8::1", "2001:db8::2"} {
		receipt.Targets = append(receipt.Targets, grpcAddressCheck{netip.MustParseAddr(s), "pending"})
	}
	for i, want := range []string{"failed", "verified", "verified", "failed"} {
		receipt.record(receipt.nextAddress(), want)
		if receipt.Targets[i].Status != want || (i < 3) != (receipt.Status == "pending") {
			t.Fatal(receipt)
		}
	}
	if receipt.Status != "failed" || receipt.nextAddress().IsValid() {
		t.Fatal(receipt)
	}
}

func TestGRPCRecoveryAndFinishGuards(t *testing.T) {
	e := testEngine(t)
	e.state.Status = "done"
	e.state.Result = &Result{URL: "https://admin.panel.example/login", GRPCFamilies: []int{4, 6}}
	e.finished = time.Now().Add(-2 * ResultTimeout)
	if err := atomicJSON(filepath.Join(e.dir, "state.json"), e.state); err != nil {
		t.Fatal(err)
	}
	session, err := token.New()
	if err != nil {
		t.Fatal(err)
	}
	e.sessions[session] = time.Now().Add(time.Hour)
	post := func(path string) int {
		return request(e, "POST", path, "127.0.0.1:23456", "http://127.0.0.1:23456", session.String(), "{}").Code
	}
	if !e.expired() {
		t.Fatal("offline launcher should not hold the installer open")
	}
	e.launcherSeen = time.Now()
	if e.expired() || post("/api/finish") != http.StatusConflict {
		t.Fatal("closed between address checks")
	}
	e.launcherSeen = time.Time{}
	e.grpcInProgress = true
	if e.expired() || post("/api/finish") != http.StatusConflict {
		t.Fatal("closed during handshake")
	}
	e.grpcInProgress = false
	target := netip.MustParseAddr("192.0.2.1")
	r := e.grpcReceipt()
	r.Targets = []grpcAddressCheck{{Address: target, Status: "verified"}}
	r.Status = "verified"
	// A directory at the destination prevents the final atomic rename.
	path := filepath.Join(e.dir, "grpc-check.json")
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if err = e.saveGRPCReceipt(r); err == nil {
		t.Fatal("wanted a storage error")
	}
	state := request(e, "GET", "/api/state", "127.0.0.1:23456", "", session.String(), "").Body.String()
	if e.grpcStatus() != "failed" || !strings.Contains(state, `"grpc_save_error"`) || !strings.Contains(state, target.String()) {
		t.Fatal(state)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if post("/api/grpc/retry") != http.StatusNoContent || e.grpcStatus() != "pending" || e.expired() {
		t.Fatal("retry did not reset the deadline and storage failure")
	}
}

func TestGRPCEndpointHosts(t *testing.T) {
	for input, want := range map[string]string{
		"https://admin.Panel.Example.test/path/login": "panel.example.test",
		"https://admin.admin.example.test/path/login": "admin.example.test",
		"https://panel.example.test/login":            "",
		"https://client.panel.example.test/login":     "",
		"https://admin.bad..example/login":            "",
		"https://name@admin.panel.example/":           "",
		"http://admin.panel.example/":                 "",
	} {
		e := Engine{state: State{Status: "done", Result: &Result{URL: input}}}
		if got := e.grpcEndpoint(); got != want {
			t.Errorf("%s host=%q, want %q", input, got, want)
		}
	}
}
