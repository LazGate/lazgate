package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/digest"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/updates"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

const FinishOperationMarker = "operation.marker.finish"

type MarkerOperation struct {
	ID, NodeID      util.UUID
	Kind            string
	Initial         bool
	CanClaim        bool
	RecoveringClaim bool
	Baselines       map[string]digest.SHA256
	Nodes           []util.UUID
}
type MarkerJournal interface {
	MarkerOperation(context.Context, util.UUID) (MarkerOperation, error)
}
type RemoteMarkers struct {
	ReleaseCompleted func()
	Journal          MarkerJournal
	Store            provisioning.NodeSSHStore
	// Run is injectable for fixture tests. It must execute the marker script on the actual target.
	Run   func(context.Context, provisioning.SSHConfig, string) error
	Local func(context.Context, string, util.UUID) error
}
type markerFinish struct {
	Source queue.Message
	Result Result
}

func markerSupported(kind string) bool {
	return strings.HasSuffix(kind, ".install") || strings.HasSuffix(kind, ".reinstall") || strings.HasSuffix(kind, ".update") || strings.HasPrefix(kind, "release.") || kind == "vpn.cleanup" || kind == "hysteria2.uninstall"
}

// Marker access comes from current registered SSH credentials, or the encrypted
// bootstrap checkpoint when the node has not yet been registered.
func (r *RemoteMarkers) targets(op MarkerOperation, m queue.Message) ([]provisioning.SSHConfig, error) {
	if op.Kind == "release.lazgate" {
		return nil, nil
	}
	var fallback provisioning.SSHConfig
	if strings.HasPrefix(m.Type, "reinstall.") {
		var p Reinstallation
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return nil, err
		}
		fallback = p.Access
	} else if strings.HasSuffix(m.Type, ".bootstrap") {
		var p BootstrapJob
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return nil, err
		}
		fallback = p.Access
	} else if IsInstallPreparation(m.Type) {
		var p InstallSystemState
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return nil, err
		}
		fallback = provisioning.SSHConfig{Host: p.Host, Port: p.Port, User: p.User, PrivateKey: p.PrivateKey}
	} else {
		raw := m.Payload
		var envelope struct {
			State json.RawMessage `json:"state"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, err
		}
		if len(envelope.State) > 0 {
			raw = envelope.State
		}
		var p struct {
			Input struct {
				Host string `json:"ssh_host"`
				Port int    `json:"ssh_port"`
			} `json:"input"`
			Key      string `json:"private_key"`
			SSHKey   string `json:"ssh_key"`
			Password string `json:"ssh_password"`
			Identity struct {
				Key string `json:"private_key"`
			} `json:"identity"`
			Instance model.NodeInstance `json:"instance"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		user := map[string]string{"hysteria2.install": "lazgate-hysteria-agent", "amneziawg.install": "lazgate-amnezia-agent", "shoes.install": "lazgate-shoes-agent", "masque.install": "lazgate-masque-agent"}[op.Kind]
		key := p.Key
		if key == "" {
			key = p.SSHKey
		}
		if key == "" {
			key = p.Identity.Key
		}
		fallback = provisioning.SSHConfig{Host: p.Input.Host, Port: p.Input.Port, User: user, PrivateKey: key}
		if p.Instance.Host != "" {
			fallback = provisioning.SSHConfig{Host: p.Instance.Host, Port: p.Instance.SSHPort, User: p.Instance.SSHUser, PrivateKey: p.Instance.SSHKey, Password: p.Password}
		}
	}
	nodes := append([]util.UUID{op.NodeID}, op.Nodes...)
	// Related nodes are reserved for topology consistency only. The cleanup
	// executor finishes its marker locally and cannot release markers elsewhere.
	if op.Kind == "vpn.cleanup" {
		nodes = nodes[:1]
	}
	seen := map[string]bool{}
	var targets []provisioning.SSHConfig
	for _, node := range nodes {
		cfg := fallback
		instance, err := r.Store.GetActiveNodeInstance(node)
		if err == nil {
			cfg = provisioning.SSHConfig{Host: instance.Host, Port: instance.SSHPort, User: instance.SSHUser, PrivateKey: instance.SSHKey}
		} else if !errors.Is(err, storageerrors.ErrNotFound) {
			return nil, err
		} else if node != op.NodeID {
			return nil, err
		}
		if cfg.Host == "" || cfg.User == "" || cfg.PrivateKey == "" && cfg.Password == "" {
			return nil, errors.New("Нет SSH-доступа для проверки маркера операции на VPS")
		}
		cfg.Trust = r.Store
		key := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
		if seen[key] {
			continue
		}
		seen[key] = true
		targets = append(targets, cfg)
	}
	return targets, nil
}

var errMarkerAbsent = errors.New("VPS operation marker is absent before initial claim")
var errMarkerDifferent = errors.New("VPS belongs to another operation")

func markerProbeResult(action, output string, err error) error {
	if err != nil || action != "probe" {
		return err
	}
	switch strings.TrimSpace(output) {
	case "LAZGATE_MARKER_ABSENT":
		return errMarkerAbsent
	case "LAZGATE_MARKER_DIFFERENT":
		return errMarkerDifferent
	case "":
		return nil
	default:
		return errors.New("invalid VPS marker probe result")
	}
}

func (r *RemoteMarkers) control(ctx context.Context, op MarkerOperation, m queue.Message, action string) error {
	if op.Kind == "release.lazgate" {
		if r.Local != nil {
			return r.Local(ctx, action, op.ID)
		}
		if action == "claim" {
			if journal, ok := r.Journal.(interface {
				SaveMarkerBaseline(context.Context, util.UUID, string, digest.SHA256) error
				StartMarkerClaim(context.Context, util.UUID) error
			}); ok {
				baseline := op.Baselines["localhost"]
				if baseline.IsZero() {
					raw, err := updates.LocalMarker(ctx, "inspect", op.ID)
					if err != nil {
						return err
					}
					baseline, err = digest.ParseSHA256(strings.TrimSpace(raw))
					if err != nil {
						return err
					}
					if err = journal.SaveMarkerBaseline(ctx, m.ID, "localhost", baseline); err != nil {
						return err
					}
				}
				if err := journal.StartMarkerClaim(ctx, m.ID); err != nil {
					return err
				}
				_, err := updates.LocalMarkerClaim(ctx, op.ID, baseline)
				return err
			}
		}
		output, err := updates.LocalMarker(ctx, action, op.ID)
		return markerProbeResult(action, output, err)
	}
	targets, err := r.targets(op, m)
	if err != nil {
		return err
	}
	script, err := provisioning.OperationMarkerScript(action, op.Kind, op.ID)
	if action == "probe" && (strings.HasSuffix(m.Type, ".bootstrap") || m.Type == ReinstallAccess) {
		script = "if command -v python3 >/dev/null; then\n" + script + "else\necho LAZGATE_MARKER_ABSENT\nfi\n"
	}
	if action == "claim" && m.Type == ReinstallAccess {
		var p Reinstallation
		if e := json.Unmarshal(m.Payload, &p); e != nil {
			return e
		}
		if p.Restart != nil {
			script, err = provisioning.OperationMarkerScript("replace", op.Kind, op.ID, p.Restart.OperationID)
		}
	}
	if err != nil {
		return err
	}
	if action == "claim" && r.Run == nil {
		if err = r.pinBaselines(ctx, &op, m, targets); err != nil {
			return err
		}
	}
	for _, cfg := range targets {
		startClaim := func() error {
			if action != "claim" {
				return nil
			}
			if journal, ok := r.Journal.(interface {
				StartMarkerClaim(context.Context, util.UUID) error
			}); ok {
				return journal.StartMarkerClaim(ctx, m.ID)
			}
			return nil
		}
		if r.Run != nil {
			err = startClaim()
			if err == nil {
				err = r.Run(ctx, cfg, script)
			}
		} else {
			var conn *ssh.Client
			conn, err = provisioning.DialSSH(ctx, cfg)
			if err == nil {
				run := func(ctx context.Context, body string) (string, error) {
					if op.Kind == "vpn.cleanup" || op.Kind == "hysteria2.uninstall" {
						return provisioning.RunCleanupMarkerSSH(ctx, conn, op.ID, body)
					}
					if cfg.User != "root" {
						body = "sudo -n sh -s <<'LAZGATE_MARKER_CONTROL'\n" + body + "\nLAZGATE_MARKER_CONTROL\n"
					}
					return provisioning.RunSSH(ctx, conn, body)
				}
				// Fresh bootstrap can precede Python/flock/sudo installation. Only
				// access prerequisites may be prepared before claiming the marker;
				// protocol resources are created exclusively after the claim.
				if action == "claim" && (strings.HasSuffix(m.Type, ".bootstrap") || m.Type == ReinstallAccess) {
					if _, probeErr := run(provisioning.WithActionName(ctx, "Check Python and flock availability"), "command -v python3 >/dev/null && command -v flock >/dev/null"); probeErr != nil {
						err = provisioning.PrepareBootstrapAccess(ctx, run)
					}
				}
				if err == nil {
					var output string
					if action == "claim" {
						if _, ok := r.Journal.(interface {
							SaveMarkerBaseline(context.Context, util.UUID, string, digest.SHA256) error
						}); ok {
							host := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
							baseline := op.Baselines[host]

							if err == nil {
								claimAction := "claim"
								var previous util.UUID
								if m.Type == ReinstallAccess {
									var p Reinstallation
									_ = json.Unmarshal(m.Payload, &p)
									if p.Restart != nil {
										claimAction = "replace"
										previous = p.Restart.OperationID
									}
								}
								if op.Kind == "cascade.reinstall" {
									var p CascadeUpdate
									_ = json.Unmarshal(m.Payload, &p)
									if p.ReplacesKind == op.Kind {
										claimAction = "replace"
										previous = p.ReplacesOperationID
									}
								}
								script, err = provisioning.OperationMarkerClaimScript(claimAction, op.Kind, op.ID, previous, baseline)
							}
						}
					}
					if err == nil {
						err = startClaim()
					}
					if err == nil {
						name := map[string]string{"probe": "Look for an existing operation marker",
							"claim":   "Claim the operation marker",
							"finish":  "Finalize the operation marker",
							"inspect": "Read the initial operation marker",
							"check":   "Check the operation marker",
						}[action]
						output, err = run(provisioning.WithActionName(provisioning.DetachedControlContext(ctx), name), script)
						err = markerProbeResult(action, output, err)
					}
					if err != nil {
						err = fmt.Errorf("%s: %w", strings.TrimSpace(output), err)
					}
				}
				conn.Close()
			}
		}
		if err != nil {
			return fmt.Errorf("Проверка маркера операции на VPS %s: %w", cfg.Host, err)
		}
	}
	return nil
}
func (r *RemoteMarkers) Before(ctx context.Context, m queue.Message) (context.Context, error) {
	if m.Type == FinishOperationMarker || m.Type == ReleaseAdmission {
		return ctx, nil
	}
	if receipts, ok := r.Journal.(interface {
		OperationCleanupObserved(context.Context, util.UUID) (bool, error)
	}); ok {
		done, err := receipts.OperationCleanupObserved(ctx, m.ID)
		if err != nil {
			return ctx, err
		}
		if done {
			return ctx, nil
		}
	}
	op, err := r.Journal.MarkerOperation(ctx, m.ID)
	if err != nil {
		return ctx, err
	}
	if op.ID.IsZero() || !markerSupported(op.Kind) {
		return ctx, nil
	}
	ctx = provisioning.WithOperationMarker(ctx, op.Kind, op.ID)
	action := "check"
	if op.CanClaim {
		// Lost initial delivery ACK: observing our existing marker does not wait
		// behind the detached executor's long-lived host mutation lock.
		if err = r.control(ctx, op, m, "probe"); err == nil {
			if journal, ok := r.Journal.(interface {
				StartMarkerClaim(context.Context, util.UUID) error
			}); ok {
				if err = journal.StartMarkerClaim(ctx, m.ID); err != nil {
					return ctx, err
				}
				return ctx, r.confirm(ctx, m.ID)
			}
			return ctx, nil
		}
		if !errors.Is(err, errMarkerAbsent) && !errors.Is(err, errMarkerDifferent) {
			return ctx, err
		}
		action = "claim"
	}
	if err = r.control(ctx, op, m, action); err != nil {
		return ctx, err
	}
	if action == "claim" {
		return ctx, r.confirm(ctx, m.ID)
	}
	return ctx, nil
}
func (r *RemoteMarkers) Finalize(ctx context.Context, m queue.Message, result Result) (Result, error) {
	if m.Type == FinishOperationMarker || len(result.Next) > 0 || !result.RetryAt.IsZero() || result.Status != queue.StatusApplied || result.OperationState != "" && result.OperationState != "done" && result.OperationState != "restored" {
		return result, nil
	}
	op, err := r.Journal.MarkerOperation(ctx, m.ID)
	if err != nil {
		return result, err
	}
	if op.ID.IsZero() || !markerSupported(op.Kind) {
		return result, nil
	}
	// Cleanup finishes its marker inside the root executor before removing SSH access.
	if op.Kind == "vpn.cleanup" || op.Kind == "hysteria2.uninstall" {
		return result, nil
	}
	raw, err := json.Marshal(markerFinish{Source: m, Result: result})
	if err != nil {
		return result, err
	}
	return Result{ConfigurationEvidence: result.ConfigurationEvidence, Status: queue.StatusApplied, PublicReason: result.PublicReason, Next: []queue.Message{{ID: util.New(), ActorID: queue.ServerActorID, Type: FinishOperationMarker, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}}}, nil
}
func (r *RemoteMarkers) Handle(ctx context.Context, m queue.Message) (Result, error) {
	var p markerFinish
	if err := json.Unmarshal(m.Payload, &p); err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: "Invalid marker finalization checkpoint"}, nil
	}
	op, err := r.Journal.MarkerOperation(ctx, m.ID)
	if err != nil {
		return Result{}, err
	}
	if op.ID.IsZero() {
		return Result{Status: queue.StatusFailed, PublicReason: "Operation disappeared before marker finalization"}, nil
	}
	if op.Kind == "cascade.reinstall" {
		var cascade CascadeUpdate
		if err = json.Unmarshal(p.Source.Payload, &cascade); err != nil {
			return Result{}, err
		}
		ids := append([]util.UUID{}, cascade.ReplacedUpdates...)
		if cascade.ReplacesKind == "cascade.update" && !cascade.ReplacesOperationID.IsZero() {
			ids = append(ids, cascade.ReplacesOperationID)
		}
		seen := map[util.UUID]bool{}
		for _, id := range ids {
			if seen[id] {
				continue
			}
			seen[id] = true
			previous := op
			previous.ID = id
			previous.Kind = "cascade.update"
			if err = r.control(ctx, previous, p.Source, "retire"); err != nil {
				return Result{Status: queue.StatusFailed, PublicReason: err.Error(), KeepOperationLock: true}, nil
			}
		}
	}
	if err = r.control(ctx, op, p.Source, "finish"); err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: err.Error(), KeepOperationLock: true}, nil
	}
	if (op.Kind == "release.lazgate" || op.Kind == "release.vps") && r.ReleaseCompleted != nil {
		r.ReleaseCompleted()
	}
	return p.Result, nil
}

// ClaimReservedParticipants runs immediately after a stage adds participants.
// Before has already checked every prior participant; claim never overwrites a
// different operation's marker. All baselines are pinned before dispatch.
func (r *RemoteMarkers) ClaimReservedParticipants(ctx context.Context) error {
	id := provisioning.CurrentMessageID(ctx)
	if id.IsZero() {
		return errors.New("participant reservation has no operation delivery")
	}
	op, err := r.Journal.MarkerOperation(ctx, id)
	if err != nil {
		return err
	}
	if op.ID.IsZero() || !markerSupported(op.Kind) {
		return nil
	}
	if err = r.control(ctx, op, queue.Message{ID: id, Payload: []byte(`{}`)}, "claim"); err != nil {
		return err
	}
	return r.confirm(ctx, id)
}

func (r *RemoteMarkers) confirm(ctx context.Context, message util.UUID) error {
	if journal, ok := r.Journal.(interface {
		ConfirmMarkerClaim(context.Context, util.UUID) error
	}); ok {
		return journal.ConfirmMarkerClaim(ctx, message)
	}
	return nil
}

// Pin every participant before dispatching any claim. A lost connection while
// reading a later host cannot strand earlier participants with unpinned state.
func (r *RemoteMarkers) pinBaselines(ctx context.Context, op *MarkerOperation, m queue.Message, targets []provisioning.SSHConfig) error {
	journal, ok := r.Journal.(interface {
		SaveMarkerBaseline(context.Context, util.UUID, string, digest.SHA256) error
	})
	if !ok {
		return nil
	}
	if op.Baselines == nil {
		op.Baselines = map[string]digest.SHA256{}
	}
	for _, cfg := range targets {
		host := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
		if !op.Baselines[host].IsZero() {
			continue
		}
		if op.RecoveringClaim {
			return errors.New("SSH target changed during uncertain marker admission; cannot recapture VPS ownership")
		}
		conn, err := provisioning.DialSSH(ctx, cfg)
		if err != nil {
			return err
		}
		run := func(ctx context.Context, body string) (string, error) {
			if op.Kind == "vpn.cleanup" || op.Kind == "hysteria2.uninstall" {
				return provisioning.RunCleanupMarkerSSH(ctx, conn, op.ID, body)
			}
			if cfg.User != "root" {
				body = "sudo -n sh -s <<'LAZGATE_MARKER_PREFLIGHT'\n" + body + "\nLAZGATE_MARKER_PREFLIGHT\n"
			}
			return provisioning.RunSSH(ctx, conn, body)
		}
		if strings.HasSuffix(m.Type, ".bootstrap") || m.Type == ReinstallAccess {
			if _, probeErr := run(provisioning.WithActionName(ctx, "Check Python and flock availability"), "command -v python3 >/dev/null && command -v flock >/dev/null"); probeErr != nil {
				err = provisioning.PrepareBootstrapAccess(ctx, run)
			}
		}
		var baseline string
		if err == nil {
			script, _ := provisioning.OperationMarkerScript("inspect", op.Kind, op.ID)
			baseline, err = run(provisioning.WithActionName(provisioning.DetachedControlContext(ctx), "Read the initial operation marker"), script)
		}
		conn.Close()
		if err != nil {
			return err
		}
		parsed, err := digest.ParseSHA256(strings.TrimSpace(baseline))
		if err != nil {
			return err
		}
		if err = journal.SaveMarkerBaseline(ctx, m.ID, host, parsed); err != nil {
			return err
		}
		op.Baselines[host] = parsed
	}
	return nil
}
