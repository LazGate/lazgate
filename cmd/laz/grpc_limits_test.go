package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"testing"
	"time"

	cp "laz/generated/nodeproto/agentcommon"
	am "laz/generated/nodeproto/amnezia"
	hy "laz/generated/nodeproto/hysteria"
	ma "laz/generated/nodeproto/masque"
	"laz/internal/common/digest"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	amnezia "laz/internal/server/agent/amnezia"
	common "laz/internal/server/agent/common"
	hysteria "laz/internal/server/agent/hysteria"
	masque "laz/internal/server/agent/masque"
	"laz/internal/server/common/config"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

func TestGRPCLimitsReconnectAndTelemetry(t *testing.T) {
	t.Run("masque", func(t *testing.T) {
		t.Parallel()
		testGRPCTelemetry[ma.ServerMessage](t, "masque", model.NodeTypeNativeMasque,
			func(s *grpc.Server, st *store.SQLStore, q queue.Store, node util.UUID) func() any {
				h := masque.NewHub(st, q)
				ma.RegisterAgentServer(s, h)
				return func() any { return h.Get(node) }
			}, func(ctx context.Context, c *grpc.ClientConn) (grpc.BidiStreamingClient[cp.AgentMessage, ma.ServerMessage], error) {
				return ma.NewAgentClient(c).Connect(ctx)
			})
	})
	t.Run("hysteria", func(t *testing.T) {
		t.Parallel()
		testGRPCTelemetry[hy.ServerMessage](t, "hysteria2", model.NodeTypeNativeHy2,
			func(s *grpc.Server, st *store.SQLStore, q queue.Store, node util.UUID) func() any {
				h := hysteria.NewHub(st, "hysteria2", q)
				hy.RegisterAgentServer(s, h)
				return func() any { return h.Get(node) }
			}, func(ctx context.Context, c *grpc.ClientConn) (grpc.BidiStreamingClient[cp.AgentMessage, hy.ServerMessage], error) {
				return hy.NewAgentClient(c).Connect(ctx)
			})
	})
	t.Run("amnezia", func(t *testing.T) {
		t.Parallel()
		testGRPCTelemetry[am.ServerMessage](t, "amneziawg", model.NodeTypeNativeAmneziaWG,
			func(s *grpc.Server, st *store.SQLStore, q queue.Store, node util.UUID) func() any {
				h := amnezia.NewHub(st, "amneziawg", q)
				am.RegisterAgentServer(s, h)
				return func() any { return h.Get(node) }
			}, func(ctx context.Context, c *grpc.ClientConn) (grpc.BidiStreamingClient[cp.AgentMessage, am.ServerMessage], error) {
				return am.NewAgentClient(c).Connect(ctx)
			})
	})
}

func testGRPCTelemetry[R any](t *testing.T, agentType string, nodeType model.NodeType,
	register func(*grpc.Server, *store.SQLStore, queue.Store, util.UUID) func() any,
	open func(context.Context, *grpc.ClientConn) (grpc.BidiStreamingClient[cp.AgentMessage, R], error)) {
	t.Helper()
	st, err := store.OpenSQLite(t.TempDir() + "/data.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	q, err := queue.OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	cert, key := testCertificate(t, "server", false)
	clientCert, clientKey := testCertificate(t, "installation", true)
	clientPair, err := tls.X509KeyPair(clientCert, clientKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(clientPair.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	node, _, installation, err := st.CreateNodeWithInstanceAndAgentInstallation(
		model.Node{ID: util.New(), Name: "limits", Type: nodeType},
		model.NodeInstance{ID: util.New(), Host: "127.0.0.1"},
		model.AgentInstallation{ID: util.New(), AgentType: agentType, CertificateFingerprintSHA256: digest.Sum256(leaf.Raw), CertificateSerial: leaf.SerialNumber.String(), CertificateNotBefore: leaf.NotBefore, CertificateNotAfter: leaf.NotAfter})
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser(model.User{Username: "limits", DisplayName: "Limits"})
	if err != nil {
		t.Fatal(err)
	}
	bundle := model.ConnectionBundle{Connection: model.Connection{UserID: u.ID, NodeID: node.ID, Name: "test", Protocol: model.ProtocolHysteria2}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "test-password", PasswordHash: "test-hash"}, Configs: []model.IssuedConfig{{Kind: model.ConfigHy2URI, Name: "test", Config: "hy2://test"}}}
	if agentType == "amneziawg" {
		bundle.Connection.Protocol = model.ProtocolAmneziaWG
		bundle.Hysteria2Material = nil
		bundle.AmneziaWGMaterial = &model.AmneziaWGConnectionMaterial{ClientPublicKey: "public", ClientPrivateKey: "private", PresharedKey: "psk", AssignedIPv4: "10.8.1.2"}
		bundle.Configs[0].Kind = model.ConfigAmneziaConf
	}
	if agentType == "masque" {
		bundle.Connection.Protocol = model.ProtocolMasque
		bundle.Hysteria2Material = nil
		bundle.MasqueMaterial = &model.MasqueConnectionMaterial{Password: "test-password", PasswordHash: "test-hash"}
		bundle.Configs[0].Kind = "masque"
		bundle.Configs[0].Config = "test-masque-config"
	}
	bundle, err = st.CreateConnectionBundle(bundle)
	if err != nil {
		t.Fatal(err)
	}
	tlsConfig, err := agentGRPCTLSConfig(config.Config{AgentGRPCCertFile: writePEMFile(t, "server.crt", cert), AgentGRPCKeyFile: writePEMFile(t, "server.key", key)}, st)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener, err := common.LimitGRPCConnections(raw, 8)
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer(append(common.GRPCResourceOptions(), grpc.Creds(credentials.NewTLS(tlsConfig)))...)
	current := register(server, st, q, node.ID)
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	defer func() { server.Stop(); <-served }()
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	dial := func() *grpc.ClientConn {
		t.Helper()
		// Test certificates are self-signed; server-side mTLS is the real verifier.
		c, err := grpc.NewClient(raw.Addr().String(), grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{InsecureSkipVerify: true, Certificates: []tls.Certificate{clientPair}})))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	connection := dial()
	silent, err := open(ctx, connection)
	if err != nil {
		t.Fatal(err)
	}
	// The remaining HTTP/2 slots can coexist with an idle Connect stream.
	var releaseStreams []context.CancelFunc
	for i := 1; i < common.GRPCMaxConcurrentStreams; i++ {
		streamCtx, stop := context.WithCancel(ctx)
		defer stop()
		releaseStreams = append(releaseStreams, stop)
		if _, err := open(streamCtx, connection); err != nil {
			t.Fatal(err)
		}
	}
	blockedCtx, stopBlocked := context.WithTimeout(ctx, 200*time.Millisecond)
	defer stopBlocked()
	if _, err := open(blockedCtx, connection); status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("concurrent stream limit not enforced: %v", err)
	}
	for _, stop := range releaseStreams {
		stop()
	}
	// A TCP peer that sends no TLS bytes must also be disconnected.
	stalled, err := net.Dial("tcp", raw.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer stalled.Close()
	start := time.Now()
	if _, err := silent.Recv(); status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("silent stream: %v", err)
	}
	if time.Since(start) > 15*time.Second {
		t.Fatal("hello timeout exceeded")
	}
	_ = stalled.SetReadDeadline(time.Now().Add(3 * time.Second))
	var byteBuffer [1]byte
	if _, err := stalled.Read(byteBuffer[:]); err == nil {
		t.Fatal("stalled handshake survived")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("stalled handshake not closed")
	}
	connect := func(c *grpc.ClientConn) grpc.BidiStreamingClient[cp.AgentMessage, R] {
		t.Helper()
		s, err := open(ctx, c)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Send(&cp.AgentMessage{Type: "hello", Hello: &cp.AgentHello{NodeId: protocol.ToProtoUUID(node.ID), InstallationId: protocol.ToProtoUUID(installation.ID), AgentType: agentType}}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	const reports = 120
	backlog := make([]*cp.AgentMessage, reports)
	from := time.Now().Add(-13 * 24 * time.Hour).UnixMilli()
	for i := range backlog {
		backlog[i] = &cp.AgentMessage{Type: "usage_batch", RequestId: protocol.ToProtoUUID(util.New()), UsageBatch: &cp.UsageBatch{NodeId: protocol.ToProtoUUID(node.ID), FromMs: from + int64(i)*30000, ToMs: from + int64(i+1)*30000, Records: []*cp.UsageRecord{{ConnectionId: protocol.ToProtoUUID(bundle.Connection.ID), RxBytes: 3, TxBytes: 7}}}}
	}
	exchange := func(s grpc.BidiStreamingClient[cp.AgentMessage, R], m *cp.AgentMessage) {
		t.Helper()
		if err := s.Send(m); err != nil {
			t.Fatal(err)
		}
		r, err := s.Recv()
		if err != nil {
			t.Fatal(err)
		}
		response := any(r).(interface {
			GetUsageAck() *cp.UsageAck
			GetRequestId() *cp.UUID
		})
		if !response.GetUsageAck().GetOk() || protocol.UUIDValue(response.GetRequestId()) != protocol.UUIDValue(m.RequestId) {
			t.Fatal("missing/mismatched ACK")
		}
	}
	first := connect(connection)
	exchange(first, backlog[0])
	state := &cp.AgentMessage{Type: "vpn_state", RequestId: protocol.ToProtoUUID(util.New()), VpnState: &cp.VPNState{NodeId: protocol.ToProtoUUID(node.ID), FromMs: from, ToMs: from + 30000, Status: "active"}}
	exchange(first, state)
	old := current()
	second := connect(connection) // Replacement on the same HTTP/2 connection.
	exchange(second, backlog[0])  // Resend a report whose ACK could have been lost.
	if _, err := first.Recv(); err == nil {
		t.Fatal("replaced stream stayed open")
	}
	if current() == old {
		t.Fatal("replacement not registered")
	}
	for _, msg := range backlog[1:60] {
		exchange(second, msg)
	}
	connection.Close()
	third := connect(dial()) // Reconnect with a fresh TCP/TLS connection.
	exchange(third, state)
	for _, msg := range backlog {
		exchange(third, msg)
	}
	// Hello's timeout must not become a deadline for the working stream.
	time.Sleep(common.AgentHelloTimeout + 50*time.Millisecond)
	exchange(third, backlog[0])
	totals, err := st.UserTrafficTotals(time.Now().Add(-24*time.Hour).UnixMilli(), time.Now().UnixMilli())
	if err != nil || totals[u.ID].AllTimeBytes != reports*10 {
		t.Fatalf("lost/duplicated backlog: %+v %v", totals, err)
	}
}

func TestGRPCRejectsInvalidConnectionLimit(t *testing.T) {
	for _, limit := range []int{0, -1} {
		if _, _, err := newAgentGRPC(config.Config{AgentGRPCMaxConnections: limit}, nil); err == nil {
			t.Fatal("invalid connection limit accepted")
		}
	}
}
