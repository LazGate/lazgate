package amnezia

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/diagnostics"
	"log/slog"
	"strings"
	"time"

	queue "laz/internal/common/queue"
	"laz/internal/common/util"
	agentoperations "laz/internal/server/agent/operations"
	"laz/internal/server/common/ddns"
	eventsvc "laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

type AWGInstaller interface {
	ExecuteAWGStep(context.Context, string, AWGState) (AWGStepResult, error)
}
type AWGInstallHandler struct {
	Installer     AWGInstaller
	ApplySettings func(context.Context, util.UUID, AWGState) (string, error)
}
type AWGInstallPayload struct {
	OperationID util.UUID `json:"operation_id"`
	State       AWGState  `json:"state"`
}

func NewAWGInstallMessage(id util.UUID, s AWGState) queue.Message {
	if s.Input.DDNS != nil {
		return awgMessage(id, s, "awg.install.addresses", 0)
	}
	return awgMessage(id, s, AWGSteps[0], 0)
}

func awgCompletionStep(s AWGState) string {
	if s.Input.DDNS != nil {
		return "awg.install.dns_wait"
	}
	return "awg.install.done"
}
func awgMessage(id util.UUID, s AWGState, step string, wait time.Duration) queue.Message {
	raw, _ := json.Marshal(AWGInstallPayload{OperationID: id, State: s})
	return queue.Message{ID: agentoperations.NewMessageID("awginst"), ActorID: queue.ServerActorID, Type: step, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now().UTC().Add(wait), ExpirationBase: s.Deadline.Add(-agentoperations.AWGOperationLifetime)}
}
func (h AWGInstallHandler) Handle(ctx context.Context, msg queue.Message) (agentoperations.Result, error) {
	var p AWGInstallPayload
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		id := agentoperations.NewMessageID("err")
		slog.Error("invalid AWG provisioning payload", "error_id", id, "message_id", msg.ID)
		return agentoperations.Result{Status: queue.StatusFailed, Output: []byte(agentoperations.MustJSON(map[string]any{"error_code": "INVALID_PROVISIONING_STATE", "error_id": id}))}, nil
	}
	if msg.Type == AWGApplySettingsStep {
		reason, err := h.ApplySettings(ctx, msg.ID, p.State)
		if err != nil {
			return agentoperations.Result{RetryAt: time.Now().Add(5 * time.Second)}, err
		}
		if reason != "" {
			return agentoperations.Result{Status: queue.StatusFailed, PublicReason: reason}, nil
		}
		return agentoperations.Result{ConfigurationEvidence: map[string]any{"installed": agentoperations.ProtocolConfiguration(nil, &p.State.Config, nil)}, Status: queue.StatusApplied, Next: []queue.Message{awgMessage(p.OperationID, p.State, awgCompletionStep(p.State), 0)}}, nil
	}
	r, err := h.Installer.ExecuteAWGStep(ctx, msg.Type, p.State)
	if result, ok := agentoperations.DNSProviderWait(err); ok {
		return result, err
	}
	if errors.Is(err, ddns.ErrDNSPending) {
		return agentoperations.Result{RetryAt: time.Now().Add(15 * time.Second), PublicReason: err.Error()}, err
	}
	if ctx.Err() != nil {
		return agentoperations.Result{RetryAt: time.Now().UTC().Add(10 * time.Second)}, ctx.Err()
	}
	status := "applied"
	if err != nil {
		status = "failed"
	}
	if r.Done {
		status = "done"
	}
	if err == nil && !r.Done && r.Next == msg.Type {
		return agentoperations.Result{Status: queue.StatusApplied, Next: []queue.Message{awgMessage(p.OperationID, r.State, r.Next, r.Wait)}}, nil
	}
	payload := map[string]any{"operation_id": p.OperationID, "step_type": msg.Type, "status": status}
	if err != nil {
		code := "AWG_PROVISIONING_FAILED"
		if strings.HasPrefix(err.Error(), "DDNS:") {
			code = err.Error()
		}
		var failure *InstallError
		if errors.As(err, &failure) {
			code = string(failure.Code)
		}

		id := agentoperations.NewMessageID("err")
		detail := diagnostics.Text(err.Error(), p.State.Identity.PrivateKey, p.State.Identity.NodeKeyPEM, p.State.Config.ServerPrivateKey, p.State.Config.HeaderProtectionKey)
		payload["detail"] = detail
		payload["message"] = code
		payload["error_code"] = code
		payload["error_id"] = id
		slog.Error("AWG provisioning step failed; inspect root-only host journal", "error_id", id, "operation_id", p.OperationID, "step", msg.Type, "error_code", code)
	}
	event := model.Event{Topic: eventsvc.AdminTopic(p.State.EventPrincipal), Type: "awg.install." + status, EntityType: "awg_install", EntityID: p.OperationID, Message: msg.Type + ": " + status, PayloadJSON: agentoperations.MustJSON(payload)}
	if err != nil {
		return agentoperations.Result{Status: queue.StatusFailed, PublicReason: payload["error_code"].(string), Events: []model.Event{event}, Output: []byte(agentoperations.MustJSON(payload))}, nil
	}
	if r.Done {
		payload["node"] = agentoperations.PublicNode(r.State.Identity.Node)
		out, _ := json.Marshal(payload)
		event.PayloadJSON = string(out)
		return agentoperations.Result{Status: queue.StatusApplied, Output: out, Events: []model.Event{event}}, nil
	}
	var evidence map[string]any
	if msg.Type == "awg.install.addresses" {
		evidence = map[string]any{"resolved_addresses": agentoperations.DNSConfiguration(r.State.Input.DDNS)}
	}
	if msg.Type == "awg.install.dns_wait" && r.State.Input.DDNS != nil {
		evidence = map[string]any{"ddns": agentoperations.DNSConfiguration(r.State.Input.DDNS)}
	}
	if msg.Type == "awg.install.handoff" && p.State.Input.Settings == nil {
		evidence = map[string]any{"installed": agentoperations.ProtocolConfiguration(nil, &r.State.Config, nil)}
	}
	if msg.Type == "awg.install.verify" {
		evidence = map[string]any{"verified_interface": r.State.Input.InterfaceName}
	}
	return agentoperations.Result{ConfigurationEvidence: evidence, Status: queue.StatusApplied, Next: []queue.Message{awgMessage(p.OperationID, r.State, r.Next, r.Wait)}, Events: []model.Event{event}}, nil
}

func (h AWGInstallHandler) HandleCancellation(ctx context.Context, msg queue.Message) (agentoperations.Result, error) {
	if msg.Type != "awg.install.bootstrap" {
		var p AWGInstallPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return agentoperations.Result{}, err
		}
		if installer, ok := h.Installer.(interface {
			CancelAWGInstallation(context.Context, AWGState) (bool, error)
		}); ok {
			running, err := installer.CancelAWGInstallation(ctx, p.State)
			if err != nil || running {
				return agentoperations.Result{Status: queue.StatusPending, RetryAt: time.Now().Add(15 * time.Second), PublicReason: "Waiting for package manager to finish before cancellation"}, err
			}
		}
	}
	var payload AWGInstallPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil {
		return agentoperations.Result{}, err
	}
	if installer, ok := h.Installer.(interface {
		CancelDNS(context.Context, AWGState) error
	}); ok {
		if err := installer.CancelDNS(ctx, payload.State); err != nil {
			return agentoperations.Result{}, err
		}
	}
	return agentoperations.Result{Status: queue.StatusFailed, OperationState: "cancelled", PublicReason: "Installation cancelled"}, nil
}
