package common

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"

	hysteriaproto "laz/generated/nodeproto/hysteria"

	"google.golang.org/grpc"
	"google.golang.org/protobuf/reflect/protoreflect"
)

type testServerMessage struct {
	typ       string
	requestID util.UUID
	refresh   *commonproto.AuthRefresh
	runtime   *commonproto.RuntimeCommand
	config    *testServerConfig
	manifest  *testManifest
	usageAck  *commonproto.UsageAck
}

func (m *testServerMessage) GetType() string { return m.typ }
func (m *testServerMessage) GetRequestId() *commonproto.UUID {
	return protocol.ToProtoUUID(m.requestID)
}
func (m *testServerMessage) ProtoReflect() protoreflect.Message {
	var config *hysteriaproto.EditServerConfig
	if m.config != nil {
		config = &hysteriaproto.EditServerConfig{NodeId: m.config.GetNodeId(), Revision: m.config.revision}
	}
	return (&hysteriaproto.ServerMessage{Type: m.typ, RequestId: m.GetRequestId(), AuthRefresh: m.refresh, RuntimeCommand: m.runtime, EditServerConfig: config, UsageAck: m.usageAck}).ProtoReflect()
}
func (m *testServerMessage) GetAuthRefresh() *commonproto.AuthRefresh {
	return m.refresh
}
func (m *testServerMessage) GetRuntimeCommand() *commonproto.RuntimeCommand {
	return m.runtime
}
func (m *testServerMessage) GetEditServerConfig() *testServerConfig { return m.config }
func (m *testServerMessage) GetAuthManifestResponse() *testManifest { return m.manifest }
func (m *testServerMessage) GetUsageAck() *commonproto.UsageAck     { return m.usageAck }

type testManifest struct {
	value string
}

type testServerConfig struct {
	nodeID   util.UUID
	revision uint64
}

func (c *testServerConfig) GetNodeId() *commonproto.UUID { return protocol.ToProtoUUID(c.nodeID) }
func (c *testServerConfig) GetRevision() uint64          { return c.revision }

type testDelegate struct {
	runtimeExecutions int
	refreshExecutions int
	configExecutions  int
}

func activateTestSession[C ServerConfigCommand, S ServerMessage[C]](t *testing.T, client *GRPCClient[C, S]) *grpcSession[S] {
	t.Helper()
	ctx, cancel := context.WithCancelCause(context.Background())
	session := &grpcSession[S]{ctx: ctx, cancel: cancel, outgoing: make(chan *commonproto.AgentMessage, defaultQueueSize), pending: make(map[util.UUID]chan S)}
	client.activateSession(session)
	t.Cleanup(func() { client.deactivateSession(session, ErrDisconnected) })
	return session
}

func (*testDelegate) OpenStream(context.Context, grpc.ClientConnInterface) (Stream[*testServerMessage], error) {
	return nil, nil
}
func (*testDelegate) Connected(context.Context) {}

func (d *testDelegate) ApplyAuthRefresh(context.Context, *commonproto.AuthRefresh) (int64, error) {
	d.refreshExecutions++
	return 123, nil
}
func (d *testDelegate) ApplyServerConfig(context.Context, *testServerConfig) *commonproto.ServerConfigApplyResult {
	d.configExecutions++
	return &commonproto.ServerConfigApplyResult{Status: "applied"}
}
func (d *testDelegate) ExecuteRuntimeCommand(_ context.Context, command *commonproto.RuntimeCommand) *commonproto.RuntimeCommandResult {
	d.runtimeExecutions++
	return &commonproto.RuntimeCommandResult{CommandId: protocol.ToProtoUUID(protocol.UUIDValue(command.GetId())), Status: "ok", Message: "done"}
}

func TestRequestResolvesTypedResponse(t *testing.T) {
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{RequestTimeout: time.Second}, nil)
	session := activateTestSession(t, client)
	done := make(chan *testServerMessage, 1)
	go func() {
		response, _ := client.Request(context.Background(), &commonproto.AgentMessage{Type: "request", RequestId: protocol.ToProtoUUID(util.MustParse("72657175-6573-742d-3100-000000000000"))})
		done <- response
	}()

	response := &testServerMessage{typ: "response", requestID: util.MustParse("72657175-6573-742d-3100-000000000000")}
	deadline := time.Now().Add(time.Second)
	for !session.resolvePending(response) {
		if time.Now().After(deadline) {
			t.Fatal("request was not registered")
		}
		time.Sleep(time.Millisecond)
	}
	if got := <-done; got != response {
		t.Fatalf("response = %p, want %p", got, response)
	}
}

func TestProtocolClientRequestsAuthManifest(t *testing.T) {
	client := NewProtocolClient[*testServerConfig, *testManifest, *testServerMessage](Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000")}, Config{}, "test", "test-v1", nil)
	session := activateTestSession(t, client.GRPCClient)
	want := &testManifest{value: "manifest"}
	done := make(chan *testManifest, 1)
	go func() {
		manifest, _ := client.AuthManifest(context.Background(), protocol.Request{
			Full:                     true,
			SinceManifestStartedAtMS: 12,
			PageSize:                 100,
			FromConnectionID:         util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000"),
		})
		done <- manifest
	}()

	request := <-session.outgoing
	manifestRequest := request.GetAuthManifestRequest()
	if request.GetType() != "auth_manifest_request" || protocol.UUIDValue(manifestRequest.GetNodeId()) != util.MustParse("6e6f6465-2d31-0000-0000-000000000000") || !manifestRequest.GetFull() || manifestRequest.GetSinceManifestStartedAt() != 12 || manifestRequest.GetPageSize() != 100 || protocol.UUIDValue(manifestRequest.GetFromConnectionId()) != util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000") {
		t.Fatalf("unexpected auth manifest request: %+v", request)
	}
	session.resolvePending(&testServerMessage{requestID: protocol.UUIDValue(request.GetRequestId()), manifest: want})
	if got := <-done; got != want {
		t.Fatalf("manifest = %p, want %p", got, want)
	}
}

func TestProtocolClientSendsUsageBatchAndValidatesAck(t *testing.T) {
	client := NewProtocolClient[*testServerConfig, *testManifest, *testServerMessage](Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000")}, Config{}, "test", "test-v1", nil)
	session := activateTestSession(t, client.GRPCClient)
	done := make(chan error, 1)
	go func() {
		_, err := client.SendUsageBatch(context.Background(), util.MustParse("72657175-6573-742d-3100-000000000000"), &commonproto.UsageBatch{
			NodeId: protocol.ToProtoUUID(util.MustParse("6e6f6465-2d31-0000-0000-000000000000")),
			FromMs: 10, ToMs: 20,
			Records: []*commonproto.UsageRecord{{ConnectionId: protocol.ToProtoUUID(util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000")), TxBytes: 30, RxBytes: 40}},
		})
		done <- err
	}()

	request := <-session.outgoing
	batch := request.GetUsageBatch()
	if request.GetType() != "usage_batch" || protocol.UUIDValue(request.GetRequestId()) != util.MustParse("72657175-6573-742d-3100-000000000000") || len(batch.GetRecords()) != 1 || protocol.UUIDValue(batch.GetRecords()[0].GetConnectionId()) != util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000") {
		t.Fatalf("unexpected usage batch: %+v", request)
	}
	session.resolvePending(&testServerMessage{
		requestID: protocol.UUIDValue(request.GetRequestId()),
		usageAck:  &commonproto.UsageAck{Ok: true},
	})
	if err := <-done; err != nil {
		t.Fatalf("SendUsageBatch() error = %v", err)
	}
}

func TestHandleIncomingRecordsAuthRefresh(t *testing.T) {
	store := newTestStore()
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{Identity: Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000")}}, store)
	session := activateTestSession(t, client)
	delegate := &testDelegate{}
	refresh := &commonproto.AuthRefresh{NodeId: protocol.ToProtoUUID(util.MustParse("6e6f6465-2d31-0000-0000-000000000000")), UserId: protocol.ToProtoUUID(util.MustParse("75736572-2d31-0000-0000-000000000000"))}

	client.HandleIncoming(context.Background(), delegate, &testServerMessage{typ: "auth_refresh", requestID: util.MustParse("72657175-6573-742d-3100-000000000000"), refresh: refresh})

	if delegate.refreshExecutions != 1 {
		t.Fatalf("refresh executions = %d, want 1", delegate.refreshExecutions)
	}
	processed, ok, err := store.GetProcessedResult(context.Background(), util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), util.MustParse("72657175-6573-742d-3100-000000000000"))
	if err != nil || !ok || processed.Status != transportstore.StatusSucceeded {
		t.Fatalf("processed=%+v ok=%v err=%v", processed, ok, err)
	}
	if ack := (<-session.outgoing).GetAuthRefreshResult(); ack.GetAppliedSnapshotVersionMs() != 123 {
		t.Fatalf("not actual cursor: %v", ack)
	}
	client.HandleIncoming(context.Background(), delegate, &testServerMessage{typ: "auth_refresh", requestID: util.MustParse("72657175-6573-742d-3100-000000000000"), refresh: refresh})
	if ack := (<-session.outgoing).GetAuthRefreshResult(); ack.GetAppliedSnapshotVersionMs() != 123 || delegate.refreshExecutions != 1 {
		t.Fatalf("invalid replay: %v", ack)
	}
}

func TestHandleIncomingRejectsServerConfigForAnotherNode(t *testing.T) {
	store := newTestStore()
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{Identity: Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000")}}, store)
	activateTestSession(t, client)
	delegate := &testDelegate{}

	client.HandleIncoming(context.Background(), delegate, &testServerMessage{
		typ:       "edit_server_config",
		requestID: util.MustParse("72657175-6573-742d-3100-000000000000"),
		config:    &testServerConfig{nodeID: util.MustParse("6e6f6465-2d32-0000-0000-000000000000"), revision: 7},
	})

	if delegate.configExecutions != 0 {
		t.Fatalf("config executions = %d, want 0", delegate.configExecutions)
	}
	processed, ok, err := store.GetProcessedResult(context.Background(), util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), util.MustParse("72657175-6573-742d-3100-000000000000"))
	if err != nil || !ok || processed.Status != transportstore.StatusFailed {
		t.Fatalf("processed=%+v ok=%v err=%v", processed, ok, err)
	}
}

func TestAuthRefreshRejectsInvalidIdentity(t *testing.T) {
	for _, refresh := range []*commonproto.AuthRefresh{
		{NodeId: protocol.ToProtoUUID(util.MustParse("6f746865-7200-0000-0000-000000000000")), UserId: protocol.ToProtoUUID(util.MustParse("75736572-0000-0000-0000-000000000000"))},
		{NodeId: protocol.ToProtoUUID(util.MustParse("6e6f6465-2d31-0000-0000-000000000000"))},
		nil,
	} {
		store := newTestStore()
		client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{Identity: Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000")}}, store)
		activateTestSession(t, client)
		delegate := &testDelegate{}
		client.HandleIncoming(context.Background(), delegate, &testServerMessage{typ: "auth_refresh", requestID: util.MustParse("696e7661-6c69-6400-0000-000000000000"), refresh: refresh})
		processed, ok, err := store.GetProcessedResult(context.Background(), util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), util.MustParse("696e7661-6c69-6400-0000-000000000000"))
		if refresh == nil || refresh.GetUserId() == nil {
			if err != nil || ok || delegate.refreshExecutions != 0 {
				t.Fatal("absent required identity reached processing")
			}
			continue
		}
		if err != nil || !ok || processed.Status != transportstore.StatusFailed || delegate.refreshExecutions != 0 {
			t.Fatalf("%+v %v %v", processed, ok, err)
		}
	}
}

func TestHandleIncomingRecordsAndReplaysProcessedMessage(t *testing.T) {
	store := newTestStore()
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{Identity: Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000")}}, store)
	session := activateTestSession(t, client)
	delegate := &testDelegate{}
	msg := &testServerMessage{typ: "runtime_command", requestID: util.MustParse("72657175-6573-742d-3100-000000000000"), runtime: &commonproto.RuntimeCommand{Id: protocol.ToProtoUUID(util.MustParse("636f6d6d-616e-642d-3100-000000000000"))}}

	client.HandleIncoming(context.Background(), delegate, msg)
	client.HandleIncoming(context.Background(), delegate, msg)

	if delegate.runtimeExecutions != 1 {
		t.Fatalf("runtime executions=%d, want 1", delegate.runtimeExecutions)
	}
	processed, ok, err := store.GetProcessedResult(context.Background(), util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), util.MustParse("72657175-6573-742d-3100-000000000000"))
	if err != nil || !ok || processed.Type != "runtime_command" || processed.Status != transportstore.StatusSucceeded {
		t.Fatalf("processed=%+v ok=%v err=%v", processed, ok, err)
	}
	first := <-session.outgoing
	second := <-session.outgoing
	if first.GetRuntimeCommandResult().GetMessage() != "done" || second.GetRuntimeCommandResult().GetMessage() != "done" {
		t.Fatalf("initial=%+v replay=%+v", first, second)
	}
}

func TestDiagnosticReplyDoesNotUsePersistentCommandStore(t *testing.T) {
	store := newTestStore()
	store.writeError = errors.New("diagnostics must not write")
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{Identity: Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000")}}, store)
	session := activateTestSession(t, client)
	delegate := &testDelegate{}
	msg := &testServerMessage{typ: protocol.RuntimeDiagnostic, requestID: util.MustParse("64696167-6e6f-7374-6963-000000000000"), runtime: &commonproto.RuntimeCommand{Id: protocol.ToProtoUUID(util.MustParse("64696167-6e6f-7374-6963-000000000000")), Type: "CollectLogs", ExpiresMs: time.Now().Add(time.Second).UnixMilli()}}
	for i := 0; i < 2; i++ {
		client.HandleIncoming(context.Background(), delegate, msg)
		select {
		case reply := <-session.outgoing:
			if reply.GetType() != protocol.RuntimeDiagnosticResult || reply.GetRuntimeCommandResult().GetMessage() != "done" {
				t.Fatalf("unexpected reply: %v", reply)
			}
		default:
			t.Fatal("diagnostic did not reply immediately")
		}
	}
	if delegate.runtimeExecutions != 2 {
		t.Fatalf("executions: %d", delegate.runtimeExecutions)
	}
	if _, found, _ := store.GetProcessedResult(context.Background(), util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), msg.requestID); found {
		t.Fatal("diagnostic persisted")
	}
	msg.runtime.Type = "RestartVPN"
	client.HandleIncoming(context.Background(), delegate, msg)
	if delegate.runtimeExecutions != 2 {
		t.Fatal("mutating command executed as a diagnostic")
	}
}

func TestHandleIncomingDoesNotAcknowledgeAnUnstoredResult(t *testing.T) {
	store := newTestStore()
	store.writeError = errors.New("database unavailable")
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{Identity: Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000")}}, store)
	session := activateTestSession(t, client)
	delegate := &testDelegate{}
	client.HandleIncoming(context.Background(), delegate, &testServerMessage{
		typ: "edit_server_config", requestID: util.MustParse("72657175-6573-742d-3100-000000000000"),
		config: &testServerConfig{nodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), revision: 7},
	})
	if delegate.configExecutions != 1 {
		t.Fatalf("config executions = %d, want 1", delegate.configExecutions)
	}
	select {
	case <-session.outgoing:
		t.Fatal("agent acknowledged an unstored result")
	default:
	}
}

func TestSendRejectsDisconnectedClient(t *testing.T) {
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{}, nil)
	if err := client.Send(context.Background(), &commonproto.AgentMessage{Type: "heartbeat", Heartbeat: &commonproto.Heartbeat{NodeId: protocol.ToProtoUUID(util.New())}}); !errors.Is(err, ErrDisconnected) {
		t.Fatalf("Send() error = %v, want %v", err, ErrDisconnected)
	}
}

func TestDisconnectFailsPendingRequestAndDropsSessionQueue(t *testing.T) {
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{RequestTimeout: time.Hour}, nil)
	first := activateTestSession(t, client)
	result := make(chan error, 1)
	go func() {
		_, err := client.Request(context.Background(), &commonproto.AgentMessage{Type: "request", RequestId: protocol.ToProtoUUID(util.MustParse("72657175-6573-742d-3100-000000000000"))})
		result <- err
	}()

	<-first.outgoing
	if err := first.send(context.Background(), &commonproto.AgentMessage{Type: "heartbeat"}); err != nil {
		t.Fatalf("queue stale message: %v", err)
	}
	client.deactivateSession(first, ErrDisconnected)

	select {
	case err := <-result:
		if !errors.Is(err, ErrDisconnected) {
			t.Fatalf("Request() error = %v, want %v", err, ErrDisconnected)
		}
	case <-time.After(time.Second):
		t.Fatal("pending request was not interrupted by disconnect")
	}

	second := activateTestSession(t, client)
	if len(second.outgoing) != 0 {
		t.Fatalf("new session inherited %d queued messages", len(second.outgoing))
	}
	if len(second.pending) != 0 {
		t.Fatalf("new session inherited %d pending requests", len(second.pending))
	}
}

type testStore struct {
	transportstore.NopStore
	mu         sync.Mutex
	processed  map[[2]util.UUID]transportstore.ProcessedMessage
	writeError error
}

func newTestStore() *testStore {
	return &testStore{processed: make(map[[2]util.UUID]transportstore.ProcessedMessage)}
}

func (s *testStore) GetProcessedResult(_ context.Context, actorID util.UUID, messageID util.UUID) (transportstore.ProcessedMessage, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	message, ok := s.processed[[2]util.UUID{actorID, messageID}]
	return message, ok, nil
}

func (s *testStore) CompleteProcessing(_ context.Context, actorID util.UUID, messageID util.UUID, typ string, status transportstore.Status, result []byte, errMsg string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.writeError != nil {
		return s.writeError
	}
	key := [2]util.UUID{actorID, messageID}
	if m, ok := s.processed[key]; !ok || m.Status != transportstore.StatusProcessing || m.Type != typ {
		return transportstore.ErrMessageNotProcessing
	}
	if status != transportstore.StatusSucceeded && status != transportstore.StatusFailed {
		return errors.New("invalid terminal status")
	}
	s.processed[[2]util.UUID{actorID, messageID}] = transportstore.ProcessedMessage{ActorID: actorID, MessageID: messageID, Type: typ, Status: status, Result: result, Error: errMsg}
	return nil
}

func (s *testStore) BeginProcessing(_ context.Context, actor, id util.UUID, typ string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := [2]util.UUID{actor, id}
	if m, ok := s.processed[key]; ok && m.Status != transportstore.StatusUnprocessed {
		return false, nil
	}
	s.processed[key] = transportstore.ProcessedMessage{ActorID: actor, MessageID: id, Type: typ, Status: transportstore.StatusProcessing}
	return true, nil
}
func (s *testStore) ReleaseProcessing(_ context.Context, actor, id util.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := [2]util.UUID{actor, id}
	m := s.processed[key]
	if m.Status == transportstore.StatusProcessing {
		m.Status = transportstore.StatusUnprocessed
		s.processed[key] = m
	}
	return nil
}
