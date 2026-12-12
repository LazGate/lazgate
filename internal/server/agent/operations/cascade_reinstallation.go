package operations

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/queue"
)

const (
	CascadeReinstallPrepare  = "cascade.reinstall.prepare"
	CascadeReinstallRouting  = "cascade.reinstall.cleanup_routing"
	CascadeReinstallFirewall = "cascade.reinstall.cleanup_ufw"
	CascadeReinstallTunnel   = "cascade.reinstall.cleanup_tunnel"
)

var CascadeReinstallSteps = []string{CascadeReinstallPrepare, CascadeReinstallRouting, CascadeReinstallFirewall, CascadeReinstallTunnel}

// Cleanup removes only this membership's local resources. Shared tunnels stay
// when the prepared plan has another consumer; registrations and keys survive.
type CascadeReinstallationHandler struct{ Runtime CascadeRuntime }

func (h CascadeReinstallationHandler) Handle(ctx context.Context, m queue.Message) (Result, error) {
	var p CascadeUpdate
	if err := json.Unmarshal(m.Payload, &p); err != nil {
		return Result{}, err
	}
	var err error
	next := ""
	switch m.Type {
	case CascadeReinstallPrepare:
		runtime, ok := h.Runtime.(interface {
			PrepareReinstallation(context.Context, *CascadeUpdate) error
		})
		if !ok {
			return Result{}, errors.New("cascade reinstallation preparation unavailable")
		}
		err = runtime.PrepareReinstallation(ctx, &p)
		next = CascadeReinstallRouting
	case CascadeReinstallRouting:
		detached := p
		detached.Detach = true
		err = h.Runtime.ApplyRouting(ctx, detached)
		next = CascadeReinstallFirewall
	case CascadeReinstallFirewall:
		detached := p
		detached.Detach = true
		err = h.Runtime.ApplyFirewall(ctx, detached)
		next = CascadeReinstallTunnel
	case CascadeReinstallTunnel:
		detached := p
		detached.Detach = true
		// Prepare's snapshot and link plan decide whether a shared tunnel may go.
		detached.RemoveLink = p.RemoveLink
		err = h.Runtime.ApplyTunnel(ctx, detached)
		next = CascadeCredentials
	default:
		return Result{}, errors.New("unknown cascade reinstallation stage")
	}
	if err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: err.Error(), KeepOperationLock: true}, nil
	}
	p.UpdateTunnel, p.UpdateRouting = true, true
	p.Detach = false
	p.Reapply = false
	r := Result{Status: queue.StatusApplied, Next: []queue.Message{p.Message(next)}}
	if m.Type == CascadeReinstallRouting || m.Type == CascadeReinstallTunnel {
		r.ConfigurationEvidence = map[string]any{m.Type: "done"}
	}
	return r, nil
}

func MarkerSource(m queue.Message) (queue.Message, error) {
	if m.Type != FinishOperationMarker {
		return m, nil
	}
	var p markerFinish
	if err := json.Unmarshal(m.Payload, &p); err != nil {
		return m, err
	}
	return p.Source, nil
}

func (h CascadeReinstallationHandler) HandleCancellation(ctx context.Context, m queue.Message) (Result, error) {
	return (CascadeHandler{Runtime: h.Runtime}).HandleCancellation(ctx, m)
}
