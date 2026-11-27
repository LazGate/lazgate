package common

import (
	"context"
	"errors"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"time"
)

const lifecycleKey = "node_lifecycle"

var ErrMaintenance = errors.New(protocol.ServerInMaintenance)

type lifecycleStore interface {
	GetState(context.Context, string) (string, error)
	SetState(context.Context, string, string) error
}

func StoredMaintenance(ctx context.Context, st lifecycleStore) (bool, error) {
	v, err := st.GetState(ctx, lifecycleKey)
	if errors.Is(err, agentstore.ErrNotFound) {
		return false, nil
	}
	return v == protocol.NodeMaintenance, err
}

func (p *Processor[C, S]) initializeLifecycle(ctx context.Context) error {
	st, ok := p.state.(lifecycleStore)
	if !ok {
		return nil
	}
	v, err := st.GetState(ctx, lifecycleKey)
	if errors.Is(err, agentstore.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// Never start VPN from a stored resuming status without a fresh server handshake.
	if v == protocol.NodeMaintenance {
		return p.ApplyLifecycle(ctx, v)
	}
	return nil
}

func (p *Processor[C, S]) ApplyLifecycle(ctx context.Context, mode string) error {
	if !protocol.ValidNodeLifecycle(mode) {
		return errors.New("invalid server lifecycle")
	}
	p.syncMu.Lock()
	defer p.syncMu.Unlock()
	st, ok := p.state.(lifecycleStore)
	if !ok {
		return errors.New("lifecycle storage unavailable")
	}
	if err := st.SetState(ctx, lifecycleKey, mode); err != nil {
		return err
	}
	p.maintenance.Store(mode == protocol.NodeMaintenance)
	if mode == protocol.NodeMaintenance || mode == protocol.NodeResuming {
		if control, ok := p.delegate.(interface {
			SetVPNRunning(context.Context, bool) error
		}); ok {
			bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if err := control.SetVPNRunning(bounded, mode == protocol.NodeResuming); err != nil {
				// Keep telemetry available even when stopping/starting VPN fails.
				p.logger.Warn("cannot enforce server lifecycle", "mode", mode, "error", err)
			}
		}
	}
	return nil
}

func (p *Processor[C, S]) enforceMaintenance(ctx context.Context) {
	p.syncMu.Lock()
	defer p.syncMu.Unlock()
	if !p.maintenance.Load() {
		return
	}
	if control, ok := p.delegate.(interface {
		SetVPNRunning(context.Context, bool) error
	}); ok {
		if err := control.SetVPNRunning(ctx, false); err != nil {
			p.logger.Warn("cannot stop VPN in maintenance", "error", err)
		}
	}
}
