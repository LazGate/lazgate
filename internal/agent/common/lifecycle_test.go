package common

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	cp "laz/generated/nodeproto/agentcommon"
	am "laz/generated/nodeproto/amnezia"
	hy "laz/generated/nodeproto/hysteria"
	ma "laz/generated/nodeproto/masque"
	st "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
)

func lifecycleScenario[C ServerConfigCommand, S ServerMessage[C]](t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	state, err := st.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { state.Close() }()
	var calls []bool
	d := NewDelegate(DelegateConfig[C, S]{SetVPNRunning: func(_ context.Context, v bool) error { calls = append(calls, v); return nil }})
	p := NewProcessor[C, S](ProcessorConfig{}, nil, d, state, queue.NopStore{})
	if err = p.initializeLifecycle(ctx); err != nil || len(calls) != 0 {
		t.Fatal("new agent must not stop VPN", err, calls)
	}
	if err = p.ApplyLifecycle(ctx, protocol.NodeMaintenance); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0] {
		t.Fatal(calls)
	}
	if _, err = p.syncCredentials(ctx, SyncRequest{}); !errors.Is(err, ErrMaintenance) {
		t.Fatal(err)
	}
	var command C
	if got := p.ApplyServerConfig(ctx, command); got.GetStatus() != "failed" {
		t.Fatal(got)
	}
	if got := p.ExecuteRuntimeCommand(ctx, &cp.RuntimeCommand{}); got.GetError() != protocol.ServerInMaintenance {
		t.Fatal(got)
	}
	state.Close()
	state, err = st.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p = NewProcessor[C, S](ProcessorConfig{}, nil, d, state, queue.NopStore{})
	if err = p.initializeLifecycle(ctx); err != nil || !p.maintenance.Load() || len(calls) != 2 || calls[1] {
		t.Fatal("maintenance did not survive restart", err, calls)
	}
	if err = p.ApplyLifecycle(ctx, protocol.NodeResuming); err != nil || p.maintenance.Load() || !calls[2] {
		t.Fatal(err, calls)
	}
	if err = p.ApplyLifecycle(ctx, protocol.NodeActive); err != nil || len(calls) != 3 {
		t.Fatal("active handshake must not restart VPN", err, calls)
	}
	if err = p.ApplyLifecycle(ctx, "invalid"); err == nil {
		t.Fatal("invalid lifecycle accepted")
	}
	if v, err := state.GetState(ctx, lifecycleKey); err != nil || v != protocol.NodeActive {
		t.Fatal(v, err)
	}
}

func TestLifecycleAllProtocols(t *testing.T) {
	t.Run("hysteria", lifecycleScenario[*hy.EditServerConfig, *hy.ServerMessage])
	t.Run("amnezia", lifecycleScenario[*am.EditServerConfig, *am.ServerMessage])
	t.Run("masque", lifecycleScenario[*ma.EditServerConfig, *ma.ServerMessage])
}
