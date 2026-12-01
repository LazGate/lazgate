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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	pb "laz/generated/nodeproto/masque"
	"laz/internal/common/digest"
	cfg "laz/internal/common/protocol/masque/config"
	"laz/internal/common/queue"
	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	store "laz/internal/server/storage"
)

// Opt-in: a disposable systemd/SSH Docker target and a Pebble ACME service.
// The production installer, agent binary, release and certificate scripts run unchanged.
func TestInstallDocker(t *testing.T) {
	container := os.Getenv("MASQUE_INSTALL_CONTAINER")
	if container == "" {
		t.Skip("set MASQUE_INSTALL_CONTAINER for a disposable SSH target on localhost:2299")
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
	key, err := provisioning.ProbeSSHHostKey(ctx, "127.0.0.1", 2299)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.ConfirmSSHHostKey(ctx, "127.0.0.1", 2299, "", key); err != nil {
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
	if err = os.WriteFile(filepath.Join(assetDir, "checksums.txt"), []byte(fmt.Sprintf("%s  %s\n", digest.Sum256(binary), asset)), 0600); err != nil {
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
	command := InstallCommand{Request: InstallRequest{NodeName: "Docker-MASQUE", SSHHost: "127.0.0.1", SSHPort: 2299, BootstrapUser: "root", BootstrapPassword: password.String(), PublicDomain: "vpn.example.com", OutgoingIPv6: provisioning.IPv6Off, Settings: cfg.Defaults()}, ServerURL: "http://host.docker.internal:18088", AgentGRPCTarget: fmt.Sprintf("host.docker.internal:%d", listener.Addr().(*net.TCPAddr).Port), AgentDownloadBase: fmt.Sprintf("http://host.docker.internal:%d", assets.Addr().(*net.TCPAddr).Port)}
	state, err := installer.bootstrap(ctx, util.New(), command)
	if err != nil {
		t.Fatal(err)
	}
	message := state.message(InstallSteps[0])
	for _, step := range InstallSteps {
		t.Log("install", step)
		if message.Type != step {
			t.Fatal("incorrect next step", message.Type, step)
		}
		result, e := installer.Handle(ctx, message)
		if e != nil || result.Status != queue.StatusApplied {
			t.Fatalf("%s: %+v %v\n%s", step, result, e, docker("", "journalctl", "-u", "laz-masque", "-u", "lazgate-masque-agent", "--no-pager", "-n", "30"))
		}
		if len(result.Next) > 0 {
			message = result.Next[0]
		}
	}
	current, err := st.GetMasqueNodeConfig(state.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	adapter := SettingsOperation{Store: st, Hub: hub, Certificate: installer.EnsureCertificate}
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
	settings := cfg.Defaults()
	settings.Listeners = []cfg.Listener{{Transport: cfg.HTTP2, Port: 22}}
	b, _ := json.Marshal(settings)
	next.SettingsJSON = string(b)
	next.ConfigVersionMS++
	p := operations.SettingsUpdate{OperationID: util.New(), NodeID: state.NodeID, Masque: &next, PreviousMasque: &current}
	reason, e := adapter.Apply(ctx, util.New(), p, false)
	if e != nil || reason == "" {
		t.Fatal("expected rejected apply", reason, e)
	}
	if reason, e = adapter.Apply(ctx, util.New(), p, true); e != nil || reason != "" {
		t.Fatal("rollback", reason, e)
	}
	if got := strings.TrimSpace(docker("", "systemctl", "is-active", "laz-masque.service", "lazgate-masque-agent.service")); got != "active\nactive" {
		t.Fatal(got)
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
