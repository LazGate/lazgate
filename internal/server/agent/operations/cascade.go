package operations

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

const (
	CascadePrepare         = "cascade.prepare"
	CascadeCredentials     = "cascade.credentials"
	CascadeWaitCredentials = "cascade.wait_credentials"
	CascadeFirewall        = "cascade.ufw_rules"
	CascadeApply           = "cascade.apply"
	CascadeTunnel          = "cascade.tunnel"
	CascadeTunnelVerify    = "cascade.tunnel_verify"
	CascadeRoutingVerify   = "cascade.routing_verify"
	CascadePublish         = "cascade.publish"
	CascadeCleanup         = "cascade.cleanup"
	CascadeRollback        = "cascade.rollback"
)

var CascadeSteps = []string{CascadePrepare, CascadeCredentials, CascadeWaitCredentials, CascadeTunnel, CascadeTunnelVerify, CascadeFirewall, CascadeApply, CascadeRoutingVerify, CascadePublish, CascadeCleanup, CascadeRollback}

var ErrCascadePending = errors.New("waiting for exit server to confirm credential removal")

// CascadeUpdate is carried by the encrypted persistent operation queue. Snapshot
// is protocol-owned restoration data, never a field in a public operation view.
type CascadeUpdate struct {
	Shoes               bool                       `json:"shoes,omitempty"`
	SettingsRecovery    util.UUID                  `json:"settings_recovery,omitempty"`
	ReplacedUpdates     []util.UUID                `json:"replaced_updates,omitempty"`
	RetryID             util.UUID                  `json:"retry_id,omitempty"`
	ExtendRoutingBackup bool                       `json:"extend_routing_backup,omitempty"`
	ExtendTunnelBackup  bool                       `json:"extend_tunnel_backup,omitempty"`
	ReplacesOperationID util.UUID                  `json:"replaces_operation_id,omitempty"`
	ReplacesKind        string                     `json:"replaces_kind,omitempty"`
	ExecutionNodeID     util.UUID                  `json:"execution_node_id,omitempty"`
	Deferred            bool                       `json:"deferred,omitempty"`
	ExitMaintenance     bool                       `json:"exit_maintenance,omitempty"`
	ActiveServices      []string                   `json:"active_services,omitempty"`
	UpdateTunnel        bool                       `json:"update_tunnel"`
	UpdateRouting       bool                       `json:"update_routing"`
	ExitHysteria        *model.Hysteria2NodeConfig `json:"exit_hysteria,omitempty"`
	ExitAmnezia         *model.AmneziaWGNodeConfig `json:"exit_amnezia,omitempty"`
	CascadeID           util.UUID                  `json:"cascade_id"`
	Name                string                     `json:"name"`
	Reapply             bool                       `json:"reapply,omitempty"`
	OperationID         util.UUID                  `json:"operation_id"`
	NodeID              util.UUID                  `json:"node_id"`
	Initiator           util.UUID                  `json:"initiator"`
	Plan                cascade.Plan               `json:"plan"`
	Previous            *cascade.Membership        `json:"previous,omitempty"`
	Detach              bool                       `json:"detach"`
	Rotate              bool                       `json:"rotate"`
	RemoveLink          bool                       `json:"remove_link"`
	Snapshot            []byte                     `json:"snapshot,omitempty"`
	Failure             string                     `json:"failure,omitempty"`
	DeadlineMS          int64                      `json:"deadline_ms"`
}

func (p CascadeUpdate) Message(step string) queue.Message {
	raw, _ := json.Marshal(p)
	return queue.Message{ID: p.OperationID.Derive(step), ActorID: queue.ServerActorID, Type: step, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now().UTC(), ExpirationBase: time.UnixMilli(p.DeadlineMS).Add(-SettingsStepLifetime)}
}

// Each method is idempotent: a worker may repeat it after a lost acknowledgement.
// Prepare must persist enough restoration data before Apply can mutate a host.
// Cleanup runs only after publication; it must not revoke the live credential.
type CascadeRuntime interface {
	Prepare(context.Context, *CascadeUpdate) error
	Credentials(context.Context, CascadeUpdate) error
	CredentialsReady(context.Context, CascadeUpdate) (bool, error)
	Apply(context.Context, CascadeUpdate) error
	ApplyTunnel(context.Context, CascadeUpdate) error
	ApplyFirewall(context.Context, CascadeUpdate) error
	ApplyRouting(context.Context, CascadeUpdate) error
	VerifyRouting(context.Context, CascadeUpdate) error
	Verify(context.Context, CascadeUpdate) error
	Publish(context.Context, CascadeUpdate) error
	Cleanup(context.Context, CascadeUpdate) error
	Rollback(context.Context, CascadeUpdate) error
}

type CascadeHandler struct {
	Runtime CascadeRuntime
	Now     func() time.Time
}

func (h CascadeHandler) Handle(ctx context.Context, msg queue.Message) (Result, error) {
	var p CascadeUpdate
	if err := json.Unmarshal(msg.Payload, &p); err != nil || p.OperationID.IsZero() || p.NodeID.IsZero() || p.DeadlineMS == 0 {
		return Result{Status: queue.StatusFailed, PublicReason: "Invalid cascade operation payload"}, nil
	}
	if h.Runtime == nil {
		return Result{}, errors.New("cascade runtime is unavailable")
	}
	if p.ExtendRoutingBackup || p.ExtendTunnelBackup {
		runtime, ok := h.Runtime.(interface {
			ExtendBackup(context.Context, CascadeUpdate) error
		})
		if !ok {
			return Result{Status: queue.StatusFailed, KeepOperationLock: true, PublicReason: "Cascade backup extension unavailable"}, nil
		}
		if err := runtime.ExtendBackup(ctx, p); err != nil {
			return Result{Status: queue.StatusFailed, KeepOperationLock: true, PublicReason: err.Error()}, nil
		}
	}
	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}
	var err error
	var next string
	remote := func(run func(context.Context, CascadeUpdate) error) error {
		if p.Deferred {
			return nil
		}
		return run(ctx, p)
	}
	switch msg.Type {
	case CascadePrepare:
		err = h.Runtime.Prepare(ctx, &p)
		next = CascadePublish
		if p.UpdateRouting {
			next = CascadeFirewall
		}
		if p.UpdateTunnel {
			next = CascadeCredentials
		}
		if p.Detach {
			next = CascadeApply
		}
	case CascadeCredentials:
		err = h.Runtime.Credentials(ctx, p)
		next = CascadeWaitCredentials
	case CascadeWaitCredentials:
		var ready bool
		ready, err = h.Runtime.CredentialsReady(ctx, p)
		if err == nil && !ready {
			if now.UnixMilli() < p.DeadlineMS {
				return Result{RetryAt: now.Add(5 * time.Second)}, nil
			}
			err = errors.New("exit server has not confirmed the cascade credential")
		}
		next = CascadeTunnel
	case CascadeTunnel:
		err = remote(h.Runtime.ApplyTunnel)
		next = CascadeTunnelVerify
		if p.Detach {
			next = CascadeRoutingVerify
		}
	case CascadeFirewall:
		err = remote(h.Runtime.ApplyFirewall)
		next = CascadeApply
		if p.Detach {
			next = CascadeRoutingVerify
			if p.RemoveLink {
				next = CascadeTunnel
			}
		}
	case CascadeApply:
		err = remote(h.Runtime.ApplyRouting)
		next = CascadeRoutingVerify
		if p.Detach {
			next = CascadeFirewall
		}
	case CascadeTunnelVerify:
		err = remote(h.Runtime.Verify)
		next = CascadePublish
		if p.UpdateRouting {
			next = CascadeFirewall
		}
	case CascadeRoutingVerify:
		err = remote(h.Runtime.VerifyRouting)
		next = CascadePublish
	case CascadePublish:
		err = h.Runtime.Publish(ctx, p)
		next = CascadeCleanup
	case CascadeCleanup:
		err = h.Runtime.Cleanup(ctx, p)
		if errors.Is(err, ErrCascadePending) {
			return Result{RetryAt: now.Add(5 * time.Second)}, nil
		}
		// The new route is already published. Do not restore a credential that
		// cleanup might have revoked; keep retrying this idempotent final step.
		if err != nil {
			return Result{RetryAt: now.Add(15 * time.Second), PublicReason: diagnostics.Text(err.Error())}, err
		}
	case CascadeRollback:
		err = h.Runtime.Rollback(ctx, p)
		if errors.Is(err, ErrCascadePending) {
			return Result{RetryAt: now.Add(5 * time.Second)}, nil
		}
	default:
		return Result{Status: queue.StatusFailed, PublicReason: "Unknown cascade operation step"}, nil
	}
	result := Result{Status: queue.StatusApplied}
	if p.Deferred && (msg.Type == CascadeTunnel || msg.Type == CascadeApply || msg.Type == CascadeTunnelVerify || msg.Type == CascadeRoutingVerify) {
		result.PublicReason = "На обслуживании: изменения сохранены для возвращения в работу"
	}
	if p.ExitMaintenance && msg.Type == CascadeTunnelVerify {
		result.PublicReason = "Проверка соединения отложена до возвращения выходного сервера в работу"
	}
	if p.ExitMaintenance && msg.Type == CascadeWaitCredentials {
		result.PublicReason = "На обслуживании: изменения сохранены для возвращения в работу"
	}
	if err != nil {
		result.Status = queue.StatusFailed
		result.PublicReason = diagnostics.Text(err.Error())
		p.Failure = result.PublicReason
		next = CascadeRollback
		if msg.Type == CascadePrepare {
			next = ""
		}
	}
	if msg.Type == CascadeRollback {
		next = ""
		result.OperationState = "restored"
		if err != nil {
			result.OperationState = "restore_failed"
			result.KeepOperationLock = true
		}
	}
	if next != "" {
		if next == CascadeRollback {
			p.DeadlineMS = now.Add(SettingsStepLifetime).UnixMilli()
		}
		result.Next = []queue.Message{p.Message(next)}
	}
	if err == nil {
		switch msg.Type {
		case CascadePublish:
			result.ConfigurationEvidence = map[string]any{"published_policy": p.Plan.Membership.Policy, "deferred": p.Deferred, "detached": p.Detach}
		case CascadeRollback:
			if p.Previous != nil {
				result.ConfigurationEvidence = map[string]any{"restored_policy": p.Previous.Policy}
			}
		}
	}
	result.Events = []model.Event{{Topic: events.AdminTopic(p.Initiator), Type: "cascade.operation.changed", EntityType: "node", EntityID: p.NodeID, PayloadJSON: MustJSON(map[string]any{"operation_id": p.OperationID, "step_type": msg.Type, "status": result.Status})}}
	return result, nil
}

func (h CascadeHandler) HandleCancellation(ctx context.Context, m queue.Message) (Result, error) {
	var p CascadeUpdate
	if err := json.Unmarshal(m.Payload, &p); err != nil {
		return Result{}, err
	}
	runtime, ok := h.Runtime.(interface {
		CancelStages(context.Context, CascadeUpdate) (bool, error)
	})
	if !ok {
		return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(10 * time.Second), KeepOperationLock: true, PublicReason: "Remote cancellation unavailable; reservation retained"}, nil
	}
	running, err := runtime.CancelStages(ctx, p)
	if err != nil || running {
		return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(10 * time.Second), KeepOperationLock: true, PublicReason: "Waiting for remote cascade work to stop"}, err
	}
	return Result{Status: queue.StatusFailed, OperationState: "cancelled", PublicReason: "Cascade operation cancelled"}, nil
}
