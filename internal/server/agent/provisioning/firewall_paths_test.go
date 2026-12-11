package provisioning

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"laz/internal/common/hostfirewall"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestVerifyActivationEgressChecksRedirectsAndReleaseHealth(t *testing.T) {
	var fail atomic.Bool
	var hits atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/directory":
			w.WriteHeader(http.StatusOK)
		case "/release.json":
			http.Redirect(w, r, "/artifact", http.StatusFound)
		case "/artifact":
			hits.Add(1)
			if fail.Load() {
				w.WriteHeader(http.StatusNotFound)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(ctx context.Context, script string) (string, error) {
		switch {
		case strings.Contains(script, "/etc/letsencrypt/cli.ini"):
			return server.URL + "/directory", nil

		}
		cmd := exec.CommandContext(ctx, "sh", "-s")
		cmd.Env = append(os.Environ(), "CURL_CA_BUNDLE="+ca)
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%w: %s", err, out)
		}
		return string(out), nil
	}
	if err := hostfirewall.VerifyActivationEgress(t.Context(), run, server.URL+"/release.json"); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	if err := hostfirewall.VerifyActivationEgress(t.Context(), run, server.URL+"/release.json"); err == nil {
		t.Fatal("unreachable redirected release artifact was accepted")
	}
	if hits.Load() != 2 {
		t.Fatalf("expected two checks of the redirect destination, got %d", hits.Load())
	}
}

func TestAgentExchangeAndNewMTLSConnection(t *testing.T) {
	agentTLS := httptest.NewUnstartedServer(nil)
	agentTLS.EnableHTTP2 = true
	agentTLS.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert, MinVersion: tls.VersionTLS12}
	agentTLS.StartTLS()
	defer agentTLS.Close()
	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "leaf.pem"), filepath.Join(dir, "private.pem")
	pair := agentTLS.TLS.Certificates[0]
	private, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]}), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}), 0600); err != nil {
		t.Fatal(err)
	}
	node, installation := util.New(), util.New()
	cfg := agentManagementConfig{Node: node, Installation: installation, HTTP: plain.URL, GRPC: agentTLS.Listener.Addr().String()}
	cfg.MTLS.CA, cfg.MTLS.Cert, cfg.MTLS.Key = cert, cert, key
	exchange := func(_ context.Context, profile string, n, id util.UUID) error {
		if profile != "hysteria" || n != node || id != installation {
			t.Fatal("wrong installation")
		}
		return nil
	}
	run := func(ctx context.Context, s string) (string, error) {
		prefix := "set -eu\naccount=$(systemctl show -p User --value 'lazgate-hysteria-agent.service')\nrunuser -u \"${account:-root}\" -- "
		if !strings.HasPrefix(s, prefix) {
			t.Fatal("transport probe did not select the agent account")
		}
		// The workstation runs the probe as the current unprivileged user.
		cmd := exec.CommandContext(ctx, "sh", "-c", strings.TrimPrefix(s, prefix))
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%w: %s", err, out)
		}
		return "", nil
	}
	if err := verifyAgentConnection(t.Context(), run, exchange, "hysteria", cfg); err != nil {
		t.Fatal(err)
	}
	rejected := func(context.Context, string, util.UUID, util.UUID) error {
		return errors.New("no reply to fresh request")
	}
	if err := verifyAgentConnection(t.Context(), run, rejected, "hysteria", cfg); err == nil {
		t.Fatal("accepted missing agent reply")
	}
	cfg.GRPC = plain.Listener.Addr().String()
	if err := verifyAgentConnection(t.Context(), run, exchange, "hysteria", cfg); err == nil {
		t.Fatal("accepted an unrelated TCP listener")
	}
}

func TestThreeAgentsVerifyInParallel(t *testing.T) {
	node, installation := util.New(), util.New()
	cfg := fmt.Sprintf("node_id: %s\ninstallation_id: %s\nserver_url: https://panel.test\nagent_grpc_target: panel.test:9443", node, installation)
	run := func(_ context.Context, script string) (string, error) {
		if strings.Contains(script, "Network configuration changed") {
			return cfg, nil
		}
		return "", nil
	}
	var arrived atomic.Int32
	ready := make(chan struct{})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	err := VerifyAgentEgress(ctx, run, func(ctx context.Context, _ string, _, _ util.UUID) error {
		if arrived.Add(1) == 3 {
			close(ready)
		}
		select {
		case <-ready:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	if err != nil || arrived.Load() != 3 {
		t.Fatal(arrived.Load(), err)
	}
}
