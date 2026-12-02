package operations

import (
	"context"
	"encoding/json"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

const (
	SettingsCascadePrepare = "settings.cascade_prepare"
	SettingsTunnelApply    = "settings.tunnel_apply"
	SettingsTunnelVerify   = "settings.tunnel_verify"
	SettingsRoutingApply   = "settings.routing_apply"
	SettingsRoutingVerify  = "settings.routing_verify"
	SettingsCascadeCleanup = "settings.cascade_cleanup"
	SettingsCheck          = "settings.check"
	SettingsNetwork        = "settings.network"
	SettingsDNS            = "settings.dns"
	SettingsDNSWait        = "settings.dns_wait"
	SettingsCleanup        = "settings.cleanup_dns"
	SettingsApply          = "settings.apply"
	SettingsPublish        = "settings.publish"
	SettingsRollback       = "settings.rollback"
)

var SettingsSteps = []string{SettingsCheck, SettingsNetwork, SettingsDNS, SettingsDNSWait, SettingsCascadePrepare, SettingsApply, SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingApply, SettingsRoutingVerify, SettingsCleanup, SettingsPublish, SettingsCascadeCleanup, SettingsRollback}

type SettingsUpdate struct {
	Related          []CascadeUpdate               `json:"related,omitempty"`
	TemporarySSHIP   string                        `json:"temporary_ssh_ip,omitempty"`
	Resuming         bool                          `json:"resuming,omitempty"`
	Masque           *model.MasqueNodeConfig       `json:"masque,omitempty"`
	PreviousMasque   *model.MasqueNodeConfig       `json:"previous_masque,omitempty"`
	AddressChange    *AddressChange                `json:"address_change,omitempty"`
	Network          *provisioning.NetworkSettings `json:"network,omitempty"`
	ResolvedDDNS     *ddns.Installation            `json:"resolved_ddns,omitempty"`
	PreviousDDNS     *ddns.Installation            `json:"previous_ddns,omitempty"`
	DNSDeadlineMS    int64                         `json:"dns_deadline_ms,omitempty"`
	OperationID      util.UUID                     `json:"operation_id"`
	NodeID           util.UUID                     `json:"node_id"`
	Initiator        util.UUID                     `json:"initiator"`
	Hysteria         *model.Hysteria2NodeConfig    `json:"hysteria,omitempty"`
	PreviousHysteria *model.Hysteria2NodeConfig    `json:"previous_hysteria,omitempty"`
	Amnezia          *model.AmneziaWGNodeConfig    `json:"amnezia,omitempty"`
	PreviousAmnezia  *model.AmneziaWGNodeConfig    `json:"previous_amnezia,omitempty"`
}

// AddressChange keeps the user's input and resolved addresses across queue steps.
// The DNS provider, hostname and IPv6 policy are taken from saved settings only.
type AddressChange = provisioning.AddressChange

func (p SettingsUpdate) Message(step string) queue.Message {
	raw, _ := json.Marshal(p)
	return queue.Message{ID: p.OperationID.Derive(step), ActorID: queue.ServerActorID, Type: step, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now().UTC(), ExpirationBase: time.Now().UTC()}
}

type SettingsUpdateHandler struct {
	PrepareRelated   func(context.Context, *SettingsUpdate) error
	RelatedStep      func(context.Context, SettingsUpdate, string) error
	Check            func(context.Context, SettingsUpdate) (string, error)
	ConfigureNetwork func(*SettingsUpdate, bool) (string, error)
	Prepare          func(context.Context, *SettingsUpdate) (string, error)
	DNS              func(context.Context, SettingsUpdate, bool) error
	WaitDNS          func(context.Context, SettingsUpdate) error
	Cleanup          func(context.Context, SettingsUpdate) error
	Apply            func(context.Context, util.UUID, SettingsUpdate, bool) (string, error)
	Publish          func(SettingsUpdate) (string, error)
}

func (h SettingsUpdateHandler) Handle(ctx context.Context, msg queue.Message) (Result, error) {
	var p SettingsUpdate
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: "Не удалось прочитать настройки операции"}, nil
	}
	var next, reason string
	var err error
	applyStep := SettingsApply
	if h.PrepareRelated != nil {
		applyStep = SettingsCascadePrepare
	}
	switch msg.Type {
	case SettingsCheck:
		if h.Check == nil {
			reason = "Проверка настроек недоступна"
		} else {
			reason, err = h.Check(ctx, p)
		}
		if reason == "" && err == nil {
			next = applyStep
			if p.Network != nil {
				next = SettingsNetwork
			}
		}
	case SettingsNetwork:
		reason, err = h.Prepare(ctx, &p)
		next = SettingsDNS
		if reason != "" {
			next = SettingsRollback
			// Address detection has not changed DNS or the VPN yet.
			if p.AddressChange != nil {
				next = ""
			}
		}
	case SettingsDNS:
		if err = h.DNS(ctx, p, false); err != nil {
			if wait, ok := DNSProviderWait(err); ok {
				return wait, err
			}
			return Result{RetryAt: time.Now().Add(10 * time.Second), PublicReason: err.Error()}, err
		} else {
			next = SettingsDNSWait
		}
	case SettingsDNSWait:
		if err = h.WaitDNS(ctx, p); err != nil {
			if time.Now().UnixMilli() < p.DNSDeadlineMS {
				return Result{RetryAt: time.Now().Add(10 * time.Second), PublicReason: err.Error()}, nil
			}
			return Result{Status: queue.StatusFailed, PublicReason: err.Error(), KeepOperationLock: true}, nil
		} else {
			next = applyStep
		}
	case SettingsCascadePrepare:
		if e := h.PrepareRelated(ctx, &p); e != nil {
			reason = e.Error()
			if p.Network != nil {
				next = SettingsRollback
			}
		} else {
			next = SettingsApply
		}
	case SettingsApply:
		reason, err = h.Apply(ctx, msg.ID, p, false)
		next = SettingsPublish
		if p.Network != nil {
			next = SettingsCleanup
		}
		if len(p.Related) > 0 {
			next = p.nextRelated("")
		}
		if reason != "" {
			next = SettingsRollback
		}
	case SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingApply, SettingsRoutingVerify:
		if e := h.RelatedStep(ctx, p, msg.Type); e != nil {
			reason, next = e.Error(), SettingsRollback
		} else {
			next = p.nextRelated(msg.Type)
		}
	case SettingsCleanup:
		if err = h.Cleanup(ctx, p); err != nil {
			if wait, ok := DNSProviderWait(err); ok {
				return wait, err
			}
			return Result{RetryAt: time.Now().Add(10 * time.Second), PublicReason: err.Error()}, err
		} else {
			next = SettingsPublish
		}
	case SettingsPublish:
		reason, err = h.Publish(p)
		if reason == "" && err == nil && len(p.Related) > 0 {
			next = SettingsCascadeCleanup
		}
		if reason != "" {
			next = SettingsRollback
		}
	case SettingsCascadeCleanup:
		if e := h.RelatedStep(ctx, p, msg.Type); e != nil {
			return Result{RetryAt: time.Now().Add(15 * time.Second)}, e
		}
	case SettingsRollback:
		if p.Network != nil {
			err = h.DNS(ctx, p, true)
		}
		if err != nil {
			reason = err.Error()
			err = nil
		} else {
			reason, err = h.Apply(ctx, msg.ID, p, true)
		}
		if err == nil && reason == "" && len(p.Related) > 0 {
			if e := h.RelatedStep(ctx, p, SettingsRollback); e != nil {
				reason = e.Error()
			}
		}
	}
	if err != nil {
		return Result{RetryAt: time.Now().Add(5 * time.Second)}, err
	}
	result := Result{Status: queue.StatusApplied, PublicReason: reason}
	if reason != "" {
		result.Status = queue.StatusFailed
	}
	if next != "" {
		result.Next = []queue.Message{p.Message(next)}
	}
	if msg.Type == SettingsRollback {
		result.OperationState = "restored"
		if reason != "" {
			result.OperationState = "restore_failed"
			result.KeepOperationLock = true
		}
	}
	result.Events = []model.Event{{
		Topic: events.AdminTopic(p.Initiator), Type: "settings.operation.changed", EntityType: "node", EntityID: p.NodeID,
		PayloadJSON: MustJSON(map[string]any{"operation_id": p.OperationID, "step_type": msg.Type, "status": string(result.Status)}),
	}}
	return result, nil
}

func (p SettingsUpdate) nextRelated(after string) string {
	tunnel, routing := false, false
	for _, r := range p.Related {
		tunnel = tunnel || r.UpdateTunnel
		routing = routing || r.UpdateRouting
	}
	passed := after == ""
	for _, step := range []string{SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingApply, SettingsRoutingVerify} {
		if step == after {
			passed = true
			continue
		}
		if !passed {
			continue
		}
		if (step == SettingsTunnelApply || step == SettingsTunnelVerify) && tunnel {
			return step
		}
		if (step == SettingsRoutingApply || step == SettingsRoutingVerify) && routing {
			return step
		}
	}
	if p.Network != nil {
		return SettingsCleanup
	}
	return SettingsPublish
}
