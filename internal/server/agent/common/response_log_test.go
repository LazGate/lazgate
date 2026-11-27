package common

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	cp "laz/generated/nodeproto/agentcommon"
	am "laz/generated/nodeproto/amnezia"
	hy "laz/generated/nodeproto/hysteria"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
)

func responseFor(typ string, node, id util.UUID) *cp.AgentMessage {
	m := &cp.AgentMessage{Type: typ, RequestId: protocol.ToProtoUUID(id)}
	switch typ {
	case "server_config_apply_result":
		m.ServerConfigApplyResult = &cp.ServerConfigApplyResult{NodeId: protocol.ToProtoUUID(node), CorrelationId: protocol.ToProtoUUID(id), DesiredRevision: 7, AppliedRevision: 7, Status: "applied"}
	case "agent_settings_result":
		m.AgentSettingsResult = &cp.AgentSettingsResult{AppliedRevision: 7, Status: "applied"}
	case "runtime_command_result":
		m.RuntimeCommandResult = &cp.RuntimeCommandResult{CommandId: protocol.ToProtoUUID(id), Status: "ok", Message: "restarted"}
	case "auth_refresh_result":
		m.AuthRefreshResult = &cp.AuthRefreshResult{NodeId: protocol.ToProtoUUID(node), UserId: protocol.ToProtoUUID(util.New()), Status: "applied", AppliedSnapshotVersionMs: 123}
	}
	return m
}

func TestResponseProcessingBothProtocols(t *testing.T) {
	t.Run("hysteria", func(t *testing.T) { testResponseProcessing[hy.ServerMessage](t) })
	t.Run("amnezia", func(t *testing.T) { testResponseProcessing[am.ServerMessage](t) })
}
func testResponseProcessing[R any](t *testing.T) {
	for _, typ := range []string{"server_config_apply_result", "agent_settings_result", "runtime_command_result", "auth_refresh_result"} {
		t.Run(typ, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "transport.db")
			raw, err := queue.OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			nodeID, installation, id := util.New(), util.New(), util.New()
			s := NewAgentServer[R, any](nil, nil, nil, "test", nil, raw)
			node := NewStreamNode[*cp.AgentMessage, *R](nodeID, installation, nil, 1, 1)
			msg := responseFor(typ, nodeID, id)
			s.HandleIncoming(ctx, node, msg)
			saved, ok, err := raw.GetProcessedResult(ctx, installation, id)
			if err != nil || !ok || saved.Status != queue.StatusUnprocessed || len(saved.Result) != 0 || saved.Error != "" {
				t.Fatal(saved, err)
			}
			raw.Close()
			raw, err = queue.OpenSQLite(path)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			if err := raw.ResetProcessing(ctx); err != nil {
				t.Fatal(err)
			}
			s = NewAgentServer[R, any](nil, nil, nil, "test", nil, raw)
			node = NewStreamNode[*cp.AgentMessage, *R](nodeID, installation, nil, 1, 1)
			ch := make(chan *cp.AgentMessage, 1)
			node.pending[id] = ch
			s.HandleIncoming(ctx, node, msg)
			select {
			case got := <-ch:
				if !proto.Equal(got, msg) {
					t.Fatal(got)
				}
			default:
				t.Fatal("retry was not delivered")
			}
			saved, ok, err = raw.GetProcessedResult(ctx, installation, id)
			if err != nil || !ok || saved.Status != queue.StatusSucceeded || len(saved.Result) != 0 || saved.Error != "" {
				t.Fatal(saved, err)
			}
			// A terminal duplicate does not notify even a still-registered waiter.
			for i := 0; i < 4; i++ {
				s.HandleIncoming(ctx, node, msg)
			}
			if len(ch) != 0 {
				t.Fatal("terminal duplicate delivered")
			}
			repeated, _, _ := raw.GetProcessedResult(ctx, installation, id)
			if !repeated.ProcessedAt.Equal(saved.ProcessedAt) {
				t.Fatal("duplicate changed terminal record")
			}
			replacement := NewStreamNode[*cp.AgentMessage, *R](nodeID, util.New(), nil, 1, 1)
			s.HandleIncoming(ctx, replacement, msg)
			separate, _, _ := raw.GetProcessedResult(ctx, replacement.InstallationID(), id)
			if separate.Status != queue.StatusUnprocessed {
				t.Fatal("installations share processing state")
			}
		})
	}
}

func TestAgentFailureIsSuccessfullyProcessedByServer(t *testing.T) {
	st, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := NewAgentServer[hy.ServerMessage, any](nil, nil, nil, "test", nil, st)
	node := NewStreamNode[*cp.AgentMessage, *hy.ServerMessage](util.New(), util.New(), nil, 1, 1)
	id := util.New()
	ch := make(chan *cp.AgentMessage, 1)
	node.pending[id] = ch
	msg := &cp.AgentMessage{Type: "agent_settings_result", RequestId: protocol.ToProtoUUID(id), AgentSettingsResult: &cp.AgentSettingsResult{Status: "error", Error: "cannot save settings"}}
	s.HandleIncoming(context.Background(), node, msg)
	saved, _, err := st.GetProcessedResult(context.Background(), node.InstallationID(), id)
	if err != nil || saved.Status != queue.StatusSucceeded || saved.Error != "" || len(saved.Result) != 0 {
		t.Fatal(saved, err)
	}
	if (<-ch).GetAgentSettingsResult().GetError() != "cannot save settings" {
		t.Fatal("lost agent payload")
	}
}

func TestResponseProcessingWaitsForOwner(t *testing.T) {
	st, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := NewAgentServer[hy.ServerMessage, any](nil, nil, nil, "test", nil, st)
	node := NewStreamNode[*cp.AgentMessage, *hy.ServerMessage](util.New(), util.New(), nil, 1, 1)
	id := util.New()
	msg := responseFor("runtime_command_result", node.NodeID(), id)
	if ok, err := st.BeginProcessing(context.Background(), node.InstallationID(), id, msg.Type); err != nil || !ok {
		t.Fatal(ok, err)
	}
	done := make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() { s.HandleIncoming(ctx, node, msg); close(done) }()
	select {
	case <-done:
		t.Fatal("did not wait for processing")
	case <-time.After(30 * time.Millisecond):
	}
	if err := st.CompleteProcessing(ctx, node.InstallationID(), id, msg.Type, queue.StatusSucceeded, nil, ""); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("duplicate wait did not finish")
	}
}

func TestResponseLogRejectsForeignIdentity(t *testing.T) {
	st, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := NewAgentServer[hy.ServerMessage, any](nil, nil, nil, "test", nil, st)
	node := NewStreamNode[*cp.AgentMessage, *hy.ServerMessage](util.New(), util.New(), nil, 1, 1)
	id := util.New()
	msg := responseFor("server_config_apply_result", util.New(), id)
	s.HandleIncoming(context.Background(), node, msg)
	if _, found, err := st.GetProcessedResult(context.Background(), node.InstallationID(), id); err != nil || found {
		t.Fatal("foreign response recorded", err)
	}
}
