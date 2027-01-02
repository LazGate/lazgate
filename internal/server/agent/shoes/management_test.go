package shoes

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	pb "laz/generated/nodeproto/shoes"
	agent "laz/internal/agent/shoes"
	agentconfig "laz/internal/agent/shoes/config"
	"laz/internal/common/digest"
	"laz/internal/common/protocol"
	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

// Exercise registration, mTLS, manifest delivery and the actual Unix auth handler.
// The VPN is deliberately absent. First login cannot be gated on /health.
func TestPanelToAgent(t *testing.T) {
	dir := t.TempDir()
	socketDir, err := os.MkdirTemp("/tmp", "sh-auth-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(socketDir)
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
	bootstrap := httptest.NewTLSServer(http.NotFoundHandler())
	pair := bootstrap.TLS.Certificates[0]
	bootstrap.Close()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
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
	state := installState{NodeID: util.New(), InstanceID: util.New(), InstallationID: util.New(), SSHKey: "fixture", Input: InstallRequest{Settings: config.Defaults(), NodeName: "Shoes", PublicDomain: "test.example.org", Region: "FI", SSHHost: "192.0.2.1", SSHPort: 22, OutgoingIPv6: provisioning.IPv6Auto}}
	state.MTLS, err = provisioning.GenerateMTLSFiles(state.InstallationID)
	if err != nil {
		t.Fatal(err)
	}
	installer := NewInstaller(st)
	if err = installer.execute(t.Context(), "shoes.install.register", &state); err != nil {
		t.Fatal(err)
	}
	if err = installer.execute(t.Context(), "shoes.install.register", &state); err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(model.User{Username: "client"})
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
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if e := os.WriteFile(path, data, 0600); e != nil {
			t.Fatal(e)
		}
		return path
	}
	var c agentconfig.Config
	c.NodeID = state.NodeID
	c.InstallationID = state.InstallationID
	c.AgentGRPCTarget = listener.Addr().String()
	c.ServerURL = "https://127.0.0.1"
	c.MTLS.CAFile = write("ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]}))
	c.MTLS.CertFile = write("agent.pem", []byte(state.MTLS.NodeCertPEM))
	c.MTLS.KeyFile = write("agent.key", []byte(state.MTLS.NodeKeyPEM))
	c.Shoes.AuthSocket = filepath.Join(socketDir, "auth.sock")
	c.Shoes.ManagementSocket = filepath.Join(socketDir, "manage.sock")
	c.Shoes.ConfigPath = filepath.Join(dir, "service.yaml")
	c.StatePath = filepath.Join(dir, "state.db")
	c.TransportPath = filepath.Join(dir, "transport.db")
	c.AgentSettings.Value, err = protocol.DecodeAgentSettings([]byte(`{"telemetry":{"collection_interval_seconds":5,"retention_days":14,"heartbeat_interval_seconds":10}}`))
	if err != nil {
		t.Fatal(err)
	}
	c = agentconfig.WithDefaults(c)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- agent.Run(ctx, c, "test") }()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", c.Shoes.AuthSocket)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: time.Second}
	auth := func(secret string) bool {
		r, err := client.Post("http://localhost/auth", "application/json", strings.NewReader(fmt.Sprintf(`{"auth":"%s:%s"}`, bundle.Connection.ID, secret)))
		if err != nil {
			return false
		}
		defer r.Body.Close()
		var resp struct {
			OK bool
			ID string
		}
		return json.NewDecoder(r.Body).Decode(&resp) == nil && resp.OK && resp.ID == bundle.Connection.ID.String()
	}
	for !auth("secret") {
		select {
		case e := <-finished:
			t.Fatal(e)
		case <-ctx.Done():
			t.Fatal("agent failed to receive the manifest")
		case <-time.After(100 * time.Millisecond):
		}
	}
	if auth("incorrect") {
		t.Fatal("wrong password accepted")
	}
	cancel()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("agent did not stop")
	}
}
