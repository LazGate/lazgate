package common

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
)

func TestConcurrentCommandsExecuteOnce(t *testing.T) {
	st, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{Identity: Identity{NodeID: util.New()}}, st)
	session := activateTestSession(t, client)
	delegate := &testDelegate{}
	id := util.New()
	msg := &testServerMessage{typ: "runtime_command", requestID: id, runtime: &cp.RuntimeCommand{Id: protocol.ToProtoUUID(id)}}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); client.HandleIncoming(context.Background(), delegate, msg) }()
	}
	wg.Wait()
	if delegate.runtimeExecutions != 1 || len(session.outgoing) != 12 {
		t.Fatal(delegate.runtimeExecutions, len(session.outgoing))
	}
}

func TestAgentResponseWithoutWaiterCanBeRetried(t *testing.T) {
	st, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	node := util.New()
	client := NewGRPCClient[*testServerConfig, *testServerMessage](GRPCClientConfig{Identity: Identity{NodeID: node}}, st)
	session := activateTestSession(t, client)
	for _, typ := range []string{"usage_ack", "auth_manifest_response"} {
		id := util.New()
		msg := &testServerMessage{typ: typ, requestID: id, usageAck: &cp.UsageAck{Ok: false}}
		ctx := context.Background()
		client.receiveResponse(ctx, session, msg)
		saved, _, err := st.GetProcessedResult(ctx, node, id)
		if err != nil || saved.Status != queue.StatusUnprocessed {
			t.Fatal(saved, err)
		}
		ch := make(chan *testServerMessage, 1)
		session.registerPending(id, ch)
		client.receiveResponse(ctx, session, msg)
		if len(ch) != 1 {
			t.Fatal("retry not delivered")
		}
		<-ch
		saved, _, err = st.GetProcessedResult(ctx, node, id)
		if err != nil || saved.Status != queue.StatusSucceeded || len(saved.Result) != 0 || saved.Error != "" {
			t.Fatal(saved, err)
		}
		client.receiveResponse(ctx, session, msg)
		if len(ch) != 0 {
			t.Fatal("terminal response delivered twice")
		}
	}
}

func TestOpenStoresRecoversInterruptedProcessing(t *testing.T) {
	dir := t.TempDir()
	state, transport := filepath.Join(dir, "state.db"), filepath.Join(dir, "transport.db")
	_, st, closeStores, err := OpenStores(state, transport)
	if err != nil {
		t.Fatal(err)
	}
	actor, id := util.New(), util.New()
	if claimed, err := st.BeginProcessing(context.Background(), actor, id, "command"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	closeStores()
	_, st, closeStores, err = OpenStores(state, transport)
	if err != nil {
		t.Fatal(err)
	}
	defer closeStores()
	saved, _, err := st.GetProcessedResult(context.Background(), actor, id)
	if err != nil || saved.Status != queue.StatusUnprocessed {
		t.Fatal(saved, err)
	}
}
