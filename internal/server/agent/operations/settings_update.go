package operations

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

const (
	SettingsCascadePrepare  = "settings.cascade_prepare"
	SettingsTunnelApply     = "settings.tunnel_apply"
	SettingsTunnelVerify    = "settings.tunnel_verify"
	SettingsRoutingFirewall = "settings.routing_ufw"
	SettingsRoutingApply    = "settings.routing_apply"
	SettingsRoutingVerify   = "settings.routing_verify"
	SettingsCascadeCleanup  = "settings.cascade_cleanup"
	SettingsCheck           = "settings.check"
	SettingsNetwork         = "settings.network"
	SettingsDNS             = "settings.dns"
	SettingsDNSWait         = "settings.dns_wait"
	SettingsCleanup         = "settings.cleanup_dns"
	SettingsFirewall        = "settings.ufw_rules"
	SettingsApply           = "settings.apply"
	SettingsPublish         = "settings.publish"
	SettingsRollback        = "settings.rollback"
)

var SettingsSteps = []string{SettingsCheck, SettingsNetwork, SettingsDNS, SettingsDNSWait, SettingsCascadePrepare, SettingsFirewall, SettingsApply, SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingFirewall, SettingsRoutingApply, SettingsRoutingVerify, SettingsCleanup, SettingsPublish, SettingsCascadeCleanup, SettingsRollback}

type SettingsUpdate struct {
	Shoes                *model.Hysteria2NodeConfig    `json:"shoes,omitempty"`
	PreviousShoes        *model.Hysteria2NodeConfig    `json:"previous_shoes,omitempty"`
	FirewallPrepared     bool                          `json:"firewall_prepared,omitempty"`
	ResolvedOutgoingIPv6 *bool                         `json:"resolved_outgoing_ipv6,omitempty"`
	PreviousAddresses    *AddressChange                `json:"previous_addresses,omitempty"`
	PreviousNetwork      *provisioning.NetworkSettings `json:"previous_network,omitempty"`
	GroupDecision        bool                          `json:"group_decision,omitempty"`
	DeferRecoveryCommit  bool                          `json:"defer_recovery_commit,omitempty"`
	RecoveryAttempt      util.UUID                     `json:"recovery_attempt,omitempty"`
	PreviousRecovery     util.UUID                     `json:"previous_recovery,omitempty"`
	RefreshNetwork       bool                          `json:"refresh_network,omitempty"`
	RefreshRelated       bool                          `json:"refresh_related,omitempty"`
	Related              []CascadeUpdate               `json:"related,omitempty"`
	TemporarySSHIP       string                        `json:"temporary_ssh_ip,omitempty"`
	Resuming             bool                          `json:"resuming,omitempty"`
	Masque               *model.MasqueNodeConfig       `json:"masque,omitempty"`
	PreviousMasque       *model.MasqueNodeConfig       `json:"previous_masque,omitempty"`
	AddressChange        *AddressChange                `json:"address_change,omitempty"`
	Network              *provisioning.NetworkSettings `json:"network,omitempty"`
	ResolvedDDNS         *ddns.Installation            `json:"resolved_ddns,omitempty"`
	PreviousDDNS         *ddns.Installation            `json:"previous_ddns,omitempty"`
	DNSDeadlineMS        int64                         `json:"dns_deadline_ms,omitempty"`
	OperationID          util.UUID                     `json:"operation_id"`
	NodeID               util.UUID                     `json:"node_id"`
	Initiator            util.UUID                     `json:"initiator"`
	Hysteria             *model.Hysteria2NodeConfig    `json:"hysteria,omitempty"`
	PreviousHysteria     *model.Hysteria2NodeConfig    `json:"previous_hysteria,omitempty"`
	Amnezia              *model.AmneziaWGNodeConfig    `json:"amnezia,omitempty"`
	PreviousAmnezia      *model.AmneziaWGNodeConfig    `json:"previous_amnezia,omitempty"`
}

func (p SettingsUpdate) RecoveryID() util.UUID {
	if p.RecoveryAttempt.IsZero() {
		return p.OperationID
	}
	return p.RecoveryAttempt
}

// AddressChange keeps the user's input and resolved addresses across queue steps.
// The DNS provider, hostname and IPv6 policy are taken from saved settings only.
type AddressChange = provisioning.AddressChange

func (p SettingsUpdate) Message(step string) queue.Message {
	raw, _ := json.Marshal(p)
	return queue.Message{ID: p.RecoveryID().Derive(step), ActorID: queue.ServerActorID, Type: step, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now().UTC(), ExpirationBase: time.Now().UTC()}
}

type SettingsUpdateHandler struct {
	Firewall         func(context.Context, SettingsUpdate) (string, error)
	PrepareRelated   func(context.Context, *SettingsUpdate) error
	RelatedStep      func(context.Context, SettingsUpdate, string) error
	RelatedRecovery  func(context.Context, SettingsUpdate, string) error
	GroupRecovery    func(context.Context, SettingsUpdate, string) (string, error)
	VPNRecovery      func(context.Context, SettingsUpdate, string) (string, error)
	Check            func(context.Context, SettingsUpdate) (string, error)
	ConfigureNetwork func(*SettingsUpdate, bool) (string, error)
	Prepare          func(context.Context, *SettingsUpdate) (string, error)
	DNS              func(context.Context, SettingsUpdate, bool) error
	WaitDNS          func(context.Context, SettingsUpdate) error
	Cleanup          func(context.Context, SettingsUpdate) error
	Apply            func(context.Context, util.UUID, SettingsUpdate, bool) (string, error)
	Publish          func(SettingsUpdate) (string, error)
	Finish           func(context.Context, SettingsUpdate, bool) error
}

var ErrSettingsRecoveryExpired = errors.New("Истёк срок подтверждения настроек VPN или связанного каскада")

func (h SettingsUpdateHandler) confirmRecovery(ctx context.Context, p SettingsUpdate, action string) error {
	if h.RelatedRecovery != nil {
		if err := h.RelatedRecovery(ctx, p, action); err != nil {
			return err
		}
	}
	if h.VPNRecovery == nil {
		return nil
	}
	phase, err := h.VPNRecovery(ctx, p, action)
	if err != nil {
		return err
	}
	if phase == "committed" || action == "check" && phase == "pending" ||
		(action == "vote" || action == "check") && phase == "prepared" {
		return nil
	}
	return ErrSettingsRecoveryExpired
}

func (h SettingsUpdateHandler) recoverPrevious(ctx context.Context, p SettingsUpdate) error {
	p.RecoveryAttempt = p.PreviousRecovery
	hasAuthority := false
	if h.GroupRecovery != nil && len(p.Related) > 0 {
		decision, err := h.GroupRecovery(ctx, p, "abort")
		if err != nil {
			return err
		}
		if decision == "commit" {
			return errors.New("предыдущая попытка уже получила общее подтверждение")
		}
		hasAuthority = decision == "abort"
	}
	if h.RelatedRecovery != nil {
		if err := h.RelatedRecovery(ctx, p, "abort"); err != nil {
			return err
		}
	}
	if h.VPNRecovery != nil {
		phase, err := h.VPNRecovery(ctx, p, "abort")
		if err != nil {
			return err
		}
		if phase != "rolled-back" && phase != "absent" {
			return errors.New("Не удалось восстановить незавершённую попытку настроек VPN")
		}
	}
	if hasAuthority {
		_, err := h.GroupRecovery(ctx, p, "close")
		return err
	}
	return nil
}

func (h SettingsUpdateHandler) commitSettingsGroup(ctx context.Context, p SettingsUpdate) error {
	decision, err := h.GroupRecovery(ctx, p, "read")
	if err != nil {
		return err
	}
	if decision == "pending" {
		if err := h.confirmRecovery(ctx, p, "vote"); err != nil {
			return err
		}
		decision, err = h.GroupRecovery(ctx, p, "commit")
		if err != nil {
			return err
		}
	}
	if decision != "commit" {
		return ErrSettingsRecoveryExpired
	}
	if err := h.confirmRecovery(ctx, p, "commit"); err != nil {
		// Once the authority has decided, retry delivery. An individual
		// response must never turn an irrevocable group commit into abort.
		return errors.New("ожидается подтверждение участниками общего решения: " + err.Error())
	}
	return nil
}

func (h SettingsUpdateHandler) Handle(ctx context.Context, msg queue.Message) (Result, error) {
	var p SettingsUpdate
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: "Не удалось прочитать настройки операции"}, nil
	}
	if p.GroupDecision {
		ctx = provisioning.SettingsGroupContext(ctx, p.RecoveryID())
	}
	var next, reason string
	var err error
	firstApplyStep := SettingsApply
	if h.Firewall != nil {
		firstApplyStep = SettingsFirewall
	}
	applyStep := firstApplyStep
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
		if p.RefreshNetwork {
			reason, err = h.Prepare(ctx, &p)
			if err != nil || reason != "" {
				if err != nil {
					reason = err.Error()
				}
				return Result{Status: queue.StatusFailed, KeepOperationLock: true, PublicReason: reason}, nil
			}
			p.RefreshNetwork = false
			next := p.Message(SettingsDNS)
			next.ID = util.New()
			return Result{Status: queue.StatusApplied, Next: []queue.Message{next}}, nil
		}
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
			next = firstApplyStep
		}
	case SettingsFirewall, SettingsApply:
		if !p.PreviousRecovery.IsZero() {
			if err := h.recoverPrevious(ctx, p); err != nil {
				return Result{RetryAt: time.Now().Add(5 * time.Second)}, err
			}
			p.PreviousRecovery = util.UUID{}
			p.Related = nil
			p.RefreshRelated = false
			p.GroupDecision = false
			p.FirewallPrepared = false
			step := firstApplyStep
			if h.PrepareRelated != nil {
				step = SettingsCascadePrepare
			}
			replay := p.Message(step)
			return Result{Status: queue.StatusApplied, Next: []queue.Message{replay}}, nil
		}
		if p.RefreshRelated && h.PrepareRelated != nil {
			previous := p.Related
			if e := h.PrepareRelated(ctx, &p); e != nil {
				return Result{Status: queue.StatusFailed, KeepOperationLock: true, PublicReason: e.Error()}, nil
			}
			// Include earlier touched links even if the new configuration no longer
			// differs from the original; preserve their rollback snapshots.
			for _, old := range previous {
				found := false
				for i := range p.Related {
					if p.Related[i].Plan.Link.ID == old.Plan.Link.ID {
						p.Related[i].Snapshot = old.Snapshot
						found = true
						break
					}
				}
				if !found {
					p.Related = append(p.Related, old)
				}
			}
			p.RefreshRelated = false
			next := p.Message(firstApplyStep)
			next.ID = util.New()
			return Result{Status: queue.StatusApplied, Next: []queue.Message{next}}, nil
		}
		if len(p.Related) > 0 && h.GroupRecovery != nil {
			decision, e := h.GroupRecovery(ctx, p, "init")
			if e != nil {
				err = e
				break
			}
			if decision == "commit" {
				p.GroupDecision, p.DeferRecoveryCommit = true, true
				next = SettingsPublish
				break
			}
			if decision != "pending" {
				p.GroupDecision = decision == "abort"
				reason, next = ErrSettingsRecoveryExpired.Error(), SettingsRollback
				break
			}
			p.GroupDecision = true
			ctx = provisioning.SettingsGroupContext(ctx, p.RecoveryID())
		}
		if len(p.Related) > 0 && h.RelatedRecovery != nil {
			if e := h.RelatedRecovery(ctx, p, "arm"); e != nil {
				reason, next = e.Error(), SettingsRollback
				break
			}
		}
		p.DeferRecoveryCommit = h.VPNRecovery != nil
		if msg.Type == SettingsFirewall {
			reason, err = h.Firewall(ctx, p)
			next = SettingsApply
			if reason != "" {
				next = SettingsRollback
			} else if err == nil {
				p.FirewallPrepared = true
			}
			break
		}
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
	case SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingFirewall, SettingsRoutingApply, SettingsRoutingVerify:
		if e := h.confirmRecovery(ctx, p, "check"); e != nil {
			reason, next = e.Error(), SettingsRollback
		} else if e := h.RelatedStep(ctx, p, msg.Type); e != nil {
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
		if p.GroupDecision {
			err = h.commitSettingsGroup(ctx, p)
			if err != nil {
				if errors.Is(err, ErrSettingsRecoveryExpired) {
					reason, next, err = err.Error(), SettingsRollback, nil
				}
				break
			}
		} else if p.DeferRecoveryCommit || len(p.Related) > 0 {
			if err = h.confirmRecovery(ctx, p, "check"); err != nil {
				if errors.Is(err, ErrSettingsRecoveryExpired) {
					reason, next, err = err.Error(), SettingsRollback, nil
				}
				break
			}
			if err = h.confirmRecovery(ctx, p, "commit"); err != nil {
				if errors.Is(err, ErrSettingsRecoveryExpired) {
					reason, next, err = err.Error(), SettingsRollback, nil
				}
				break
			}
		}
		reason, err = h.Publish(p)
		if reason == "" && err == nil && len(p.Related) > 0 {
			next = SettingsCascadeCleanup
		}
		if reason == "" && err == nil && next == "" && p.DeferRecoveryCommit {
			_, err = h.VPNRecovery(ctx, p, "forget")
		}
		if reason != "" {
			if p.GroupDecision {
				return Result{RetryAt: time.Now().Add(5 * time.Second), PublicReason: reason}, errors.New(reason)
			}
			next = SettingsRollback
		}
	case SettingsCascadeCleanup:
		if h.RelatedRecovery != nil {
			if err = h.RelatedRecovery(ctx, p, "forget"); err != nil {
				break
			}
		}
		if e := h.RelatedStep(ctx, p, msg.Type); e != nil {
			return Result{RetryAt: time.Now().Add(15 * time.Second)}, e
		}
		if p.DeferRecoveryCommit {
			_, err = h.VPNRecovery(ctx, p, "forget")
		}
		if err == nil && p.GroupDecision {
			_, err = h.GroupRecovery(ctx, p, "close")
		}
	case SettingsRollback:
		if p.GroupDecision {
			decision, e := h.GroupRecovery(ctx, p, "abort")
			if e != nil {
				err = e
				break
			}
			if decision != "abort" {
				err = errors.New("не удалось подтвердить отмену группы настроек")
				break
			}
		}
		if p.Network != nil {
			err = h.DNS(ctx, p, true)
		}
		if err != nil {
			reason = err.Error()
			err = nil
		} else {
			reason, err = h.Apply(ctx, msg.ID, p, true)
		}
		if err == nil && reason == "" && len(p.Related) > 0 && h.RelatedRecovery != nil {
			err = h.RelatedRecovery(ctx, p, "abort")
		}
		if err == nil && reason == "" && len(p.Related) > 0 {
			if e := h.RelatedStep(ctx, p, SettingsRollback); e != nil {
				reason = e.Error()
			}
		}
		if err == nil && reason == "" && p.GroupDecision {
			_, err = h.GroupRecovery(ctx, p, "close")
		}
	}
	if h.Finish != nil && err == nil && reason == "" && next == "" {
		switch msg.Type {
		case SettingsPublish, SettingsCascadeCleanup, SettingsRollback:
			err = h.Finish(ctx, p, msg.Type == SettingsRollback)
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
	if err == nil && reason == "" && next != SettingsRollback {
		switch msg.Type {
		case SettingsDNSWait:
			if p.ResolvedDDNS != nil {
				result.ConfigurationEvidence = map[string]any{"ddns": DNSConfiguration(p.ResolvedDDNS)}
			}
		case SettingsNetwork:
			result.ConfigurationEvidence = map[string]any{"outgoing_ipv6": p.ResolvedOutgoingIPv6}
			if a := p.AddressChange; a != nil && a.Resolved != nil {
				result.ConfigurationEvidence["resolved_addresses"] = DNSConfiguration(a.Resolved)
			}
		case SettingsApply, SettingsPublish:
			if next != SettingsApply {
				result.ConfigurationEvidence = map[string]any{"applied": p.evidence(false)}
			}
		case SettingsRollback:
			result.ConfigurationEvidence = map[string]any{"restored": p.evidence(true)}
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
	for _, step := range []string{SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingFirewall, SettingsRoutingApply, SettingsRoutingVerify} {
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
		if (step == SettingsRoutingFirewall || step == SettingsRoutingApply || step == SettingsRoutingVerify) && routing {
			return step
		}
	}
	if p.Network != nil {
		return SettingsCleanup
	}
	return SettingsPublish
}
