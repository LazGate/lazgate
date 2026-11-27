package common

import (
	"context"
	"crypto/tls"
	"errors"
	"google.golang.org/grpc"
	cp "laz/generated/nodeproto/agentcommon"
	am "laz/generated/nodeproto/amnezia"
	hy "laz/generated/nodeproto/hysteria"
	st "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"path/filepath"
	"testing"
	"time"
)

type settingsStream[S any] struct {
	ctx      context.Context
	incoming chan S
	outgoing chan *cp.AgentMessage
}

func (s *settingsStream[S]) Send(v *cp.AgentMessage) error {
	select {
	case s.outgoing <- v:
		return nil
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}
func (s *settingsStream[S]) Recv() (S, error) {
	select {
	case v := <-s.incoming:
		return v, nil
	case <-s.ctx.Done():
		var zero S
		return zero, s.ctx.Err()
	}
}

type settingsStreamDelegate[C ServerConfigCommand, S ServerMessage[C]] struct {
	GRPCDelegate[C, S]
	processor *Processor[C, S]
	stream    *settingsStream[S]
	connected chan struct{}
}

func (d *settingsStreamDelegate[C, S]) OpenStream(ctx context.Context, _ grpc.ClientConnInterface) (Stream[S], error) {
	d.stream.ctx = ctx
	return d.stream, nil
}
func (d *settingsStreamDelegate[C, S]) Connected(context.Context) { close(d.connected) }
func (d *settingsStreamDelegate[C, S]) ApplyAgentSettings(ctx context.Context, v *cp.AgentSettings) error {
	return d.processor.ApplyAgentSettings(ctx, v)
}
func (d *settingsStreamDelegate[C, S]) ExecuteRuntimeCommand(_ context.Context, c *cp.RuntimeCommand) *cp.RuntimeCommandResult {
	return &cp.RuntimeCommandResult{CommandId: c.Id, Status: "ok"}
}

type failSettingsState struct{ *st.DB }

func (failSettingsState) SaveAgentSettings(context.Context, *cp.AgentSettings) error {
	return errors.New("private database path must not escape")
}
func testAgentSettingsStream[C ServerConfigCommand, S ServerMessage[C]](t *testing.T, envelope func(util.UUID, *cp.ApplyAgentSettings, *cp.RuntimeCommand) S) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state, err := st.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	tr, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	identity := Identity{NodeID: util.New(), InstallationID: util.New()}
	p := NewProcessor[C, S](ProcessorConfig{Identity: identity, AgentSettings: protocol.DefaultAgentSettings()}, nil, nil, state, tr)
	if err = p.initializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	client := NewGRPCClient[C, S](GRPCClientConfig{Target: "localhost:1", Identity: identity, TLSConfig: func() (*tls.Config, error) { return &tls.Config{}, nil }}, tr)
	stream := &settingsStream[S]{incoming: make(chan S, 10), outgoing: make(chan *cp.AgentMessage, 10)}
	d := &settingsStreamDelegate[C, S]{processor: p, stream: stream, connected: make(chan struct{})}
	// A normal command can be first, immediately after hello.
	runtimeID := util.New()
	stream.incoming <- envelope(runtimeID, nil, &cp.RuntimeCommand{Id: protocol.ToProtoUUID(runtimeID), Type: "restart", ExpiresMs: time.Now().Add(time.Minute).UnixMilli()})
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, d) }()
	receive := func() *cp.AgentMessage {
		t.Helper()
		select {
		case m := <-stream.outgoing:
			return m
		case <-time.After(3 * time.Second):
			t.Fatal("stream response missing")
			return nil
		}
	}
	if receive().Type != "hello" {
		t.Fatal("missing hello")
	}
	if receive().GetRuntimeCommandResult().GetStatus() != "ok" {
		t.Fatal("first command disconnected session")
	}
	<-d.connected
	// Backlog can be sent without ever receiving a settings command.
	if err = client.Send(ctx, &cp.AgentMessage{Type: "vpn_state", RequestId: protocol.ToProtoUUID(util.New()), VpnState: &cp.VPNState{NodeId: protocol.ToProtoUUID(identity.NodeID)}}); err != nil {
		t.Fatal(err)
	}
	if receive().Type != "vpn_state" {
		t.Fatal("backlog blocked")
	}
	v := protocol.DefaultAgentSettings()
	v.Revision = 2
	v.Telemetry.CollectionIntervalSeconds = 300
	id := util.New()
	command := &cp.ApplyAgentSettings{InstallationId: protocol.ToProtoUUID(identity.InstallationID), Settings: v, ExpiresAtMs: time.Now().Add(time.Minute).UnixMilli()}
	send := func() *cp.AgentSettingsResult {
		t.Helper()
		stream.incoming <- envelope(id, command, nil)
		m := receive()
		if m.Type != "agent_settings_result" {
			t.Fatal(m)
		}
		return m.AgentSettingsResult
	}
	p.state = failSettingsState{state}
	if result := send(); result.Status != "error" || result.Error != "cannot save agent settings" {
		t.Fatal(result)
	}
	p.state = state
	if result := send(); result.Status != "error" || result.Error != "cannot save agent settings" {
		t.Fatal("failure was not replayed", result)
	}
	id = util.New()
	if result := send(); result.Status != "applied" || result.AppliedRevision != 2 {
		t.Fatal(result)
	}
	if result := send(); result.Status != "applied" {
		t.Fatal("duplicate", result)
	}
	if p.telemetryInterval() != 300*time.Second {
		t.Fatal("settings not applied")
	}
	id = util.New()
	command.Settings = protocol.DefaultAgentSettings()
	if result := send(); result.Status != "error" {
		t.Fatal("late revision", result)
	}
	id = util.New()
	command.ExpiresAtMs = time.Now().Add(-time.Second).UnixMilli()
	if result := send(); result.Status != "expired" {
		t.Fatal("expired command", result)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stream leaked")
	}
}
func TestAgentSettingsStreamBothProtocols(t *testing.T) {
	t.Run("hysteria", func(t *testing.T) {
		testAgentSettingsStream[*hy.EditServerConfig, *hy.ServerMessage](t, func(id util.UUID, s *cp.ApplyAgentSettings, r *cp.RuntimeCommand) *hy.ServerMessage {
			typ := "apply_agent_settings"
			if r != nil {
				typ = "runtime_command"
			}
			return &hy.ServerMessage{Type: typ, RequestId: protocol.ToProtoUUID(id), ApplyAgentSettings: s, RuntimeCommand: r}
		})
	})
	t.Run("amnezia", func(t *testing.T) {
		testAgentSettingsStream[*am.EditServerConfig, *am.ServerMessage](t, func(id util.UUID, s *cp.ApplyAgentSettings, r *cp.RuntimeCommand) *am.ServerMessage {
			typ := "apply_agent_settings"
			if r != nil {
				typ = "runtime_command"
			}
			return &am.ServerMessage{Type: typ, RequestId: protocol.ToProtoUUID(id), ApplyAgentSettings: s, RuntimeCommand: r}
		})
	})
}
