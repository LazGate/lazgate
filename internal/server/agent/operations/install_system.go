package operations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"laz/internal/common/diagnostics"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/updates"
)

const InstallSystem = "install.system_packages"

type InstallSystemState struct {
	StageVersion int                       `json:"stage_version,omitempty"`
	Plan         *provisioning.PackagePlan `json:"plan,omitempty"`
	Retry        bool                      `json:"retry,omitempty"`
	OperationID  util.UUID                 `json:"operation_id"`
	Host         string                    `json:"host"`
	Port         int                       `json:"port"`
	User         string                    `json:"user"`
	PrivateKey   string                    `json:"private_key"`
	Upgrade      bool                      `json:"upgrade"`
	Dependencies []provisioning.Dependency `json:"dependencies"`
	Next         queue.Message             `json:"next"`
}

// The wrapper and its credentials are persisted in the existing encrypted outbox
// before any upgrade is launched. Legacy queued messages do not get an upgrade.
func PrepareInstallSystem(id util.UUID, ssh provisioning.SSHConfig, upgrade bool, deps []provisioning.Dependency, next queue.Message, plans ...*provisioning.PackagePlan) queue.Message {
	state := InstallSystemState{StageVersion: 1, OperationID: id, Host: ssh.Host, Port: ssh.Port, User: ssh.User, PrivateKey: ssh.PrivateKey, Upgrade: upgrade, Dependencies: deps, Next: next}
	if len(plans) > 0 {
		state.Plan = plans[0]
	}
	raw, _ := json.Marshal(state)
	return queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: InstallSystem, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
}

type InstallSystemHandler struct {
	AgentExchange provisioning.AgentExchange
	Trust         provisioning.SSHTrustStore
	Run           func(context.Context, InstallSystemState, string) (string, error)
}

func (h InstallSystemHandler) Handle(ctx context.Context, m queue.Message) (Result, error) {
	var s InstallSystemState
	if err := json.Unmarshal(m.Payload, &s); err != nil {
		return Result{Status: queue.StatusFailed}, err
	}
	if s.OperationID.IsZero() || s.Next.ID.IsZero() {
		return Result{Status: queue.StatusFailed, PublicReason: "Invalid system preparation state"}, nil
	}
	if err := h.refreshAccess(&s); err != nil {
		return Result{Status: queue.StatusFailed, KeepOperationLock: true, PublicReason: err.Error()}, nil
	}
	preparingDependencies := false
	var conn *ssh.Client
	defer func() {
		if conn != nil {
			conn.Close()
		}
	}()
	run := func(ctx context.Context, script string) (string, error) {
		if preparingDependencies {
			if err := provisioning.CheckInstallationCancellation(ctx); err != nil {
				return "", err
			}
		}
		if h.Run != nil {
			return h.Run(ctx, s, script)
		}
		if conn == nil {
			var err error
			conn, err = provisioning.DialSSH(ctx, provisioning.SSHConfig{Trust: h.Trust, Host: s.Host, Port: s.Port, User: s.User, PrivateKey: s.PrivateKey})
			if err != nil {
				return "", err
			}
		}
		return provisioning.RunPrivilegedSSH(ctx, conn, script)
	}
	fresh := func(ctx context.Context, script string) (string, error) {
		if h.Run != nil {
			return h.Run(ctx, s, script)
		}
		client, err := provisioning.DialSSH(ctx, provisioning.SSHConfig{Trust: h.Trust, Host: s.Host, Port: s.Port, User: s.User, PrivateKey: s.PrivateKey})
		if err != nil {
			return "", err
		}
		defer client.Close()
		return provisioning.RunPrivilegedSSH(ctx, client, script)
	}
	activationResult, err := updates.ActivateInstallationHost(ctx, s.OperationID, fresh, h.AgentExchange)
	if err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error(), s.PrivateKey)}, nil
	}
	if !s.Upgrade {
		if err := provisioning.MarkStage(ctx, "system", "not_applicable", "System package upgrade declined by the user"); err != nil {
			return Result{}, err
		}
	}
	var output string
	if s.Upgrade && s.StageVersion > 0 && provisioning.HasStages(ctx) {
		if err := provisioning.RunStage(ctx, run, provisioning.SystemUpgradeStage()); err != nil {
			return Result{Status: queue.StatusFailed, PublicReason: err.Error()}, nil
		}
	} else if s.Upgrade {
		script := provisioning.UpgradeScript(s.OperationID)
		if s.Retry {
			script = provisioning.ResetUpgradeScript(s.OperationID) + "\n" + script
		}
		out, err := run(provisioning.DetachedControlContext(ctx), script)
		if err != nil {
			var commandFailure *ssh.ExitError
			if errors.As(err, &commandFailure) {
				return Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error(), s.PrivateKey)}, nil
			}
			if errors.Is(err, provisioning.ErrSSHTrust) {
				return Result{Status: queue.StatusFailed, PublicReason: err.Error()}, nil
			}
			return Result{RetryAt: time.Now().Add(15 * time.Second), PublicReason: diagnostics.Text(err.Error(), s.PrivateKey)}, errors.New(diagnostics.Text(err.Error(), s.PrivateKey))
		}
		switch strings.SplitN(out, "\n", 2)[0] {
		case "RUNNING", "REBOOT":
			next := m
			s.Retry = false
			next.Payload, _ = json.Marshal(s)
			next.ID = util.New()
			next.Status = queue.StatusPending
			next.AvailableAt = time.Now().Add(15 * time.Second)
			return Result{Status: queue.StatusApplied, Next: []queue.Message{next}, PublicReason: map[string]string{"RUNNING": "Updating system packages", "REBOOT": "Waiting for server reboot"}[strings.TrimSpace(out)]}, nil
		case "DONE":
			output = diagnostics.Text(out, s.PrivateKey)
		case "FAILED":
			return Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(out, s.PrivateKey)}, nil
		default:
			return Result{Status: queue.StatusFailed, PublicReason: "Unrecognized system upgrade status"}, nil
		}
	}
	// An upgrade/reboot invalidates the package/kernel inventory. Recollect only
	// platform and dependencies here; do not repeat clean-server checks.
	if !s.Upgrade && s.Plan != nil {
		ctx = provisioning.WithAcceptedPackagePlan(ctx, *s.Plan)
	}
	preparingDependencies = true
	prepare := provisioning.PreparePackages
	if provisioning.HasStages(ctx) {
		prepare = func(ctx context.Context, run provisioning.RunCommand, deps []provisioning.Dependency) error {
			return provisioning.RunStage(ctx, run, provisioning.DependencyStage(deps))
		}
	}
	if err := prepare(ctx, run, s.Dependencies); err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error(), s.PrivateKey)}, nil
	}
	s.Next.AvailableAt = time.Now()
	s.Next.ExpirationBase = time.Now()
	// AWG stores an operation deadline inside its legacy payload as well.
	if strings.HasPrefix(s.Next.Type, "awg.install.") {
		var p struct {
			OperationID util.UUID                  `json:"operation_id"`
			State       map[string]json.RawMessage `json:"state"`
		}
		if err := json.Unmarshal(s.Next.Payload, &p); err != nil {
			return Result{Status: queue.StatusFailed}, err
		}
		p.State["deadline"], _ = json.Marshal(time.Now().Add(AWGOperationLifetime))
		s.Next.Payload, _ = json.Marshal(p)
	}
	if activationResult != "" {
		output = strings.TrimSpace(output + "\n" + activationResult)
	}
	return Result{Status: queue.StatusApplied, Output: []byte(output), PublicReason: output, Next: []queue.Message{s.Next}}, nil
}

func (h InstallSystemHandler) HandleCancellation(ctx context.Context, m queue.Message) (Result, error) {
	var s InstallSystemState
	if err := json.Unmarshal(m.Payload, &s); err != nil {
		return Result{}, err
	}
	if err := h.refreshAccess(&s); err != nil {
		return Result{Status: queue.StatusPending, KeepOperationLock: true, RetryAt: time.Now().Add(15 * time.Second), PublicReason: err.Error()}, err
	}
	ctx = provisioning.DetachedControlContext(provisioning.CancellationContext(ctx))
	if s.Upgrade || provisioning.HasStages(ctx) {
		var conn *ssh.Client
		defer func() {
			if conn != nil {
				_ = conn.Close()
			}
		}()
		run := func(ctx context.Context, script string) (string, error) {
			if h.Run != nil {
				return h.Run(ctx, s, script)
			}
			var err error
			if conn == nil {
				conn, err = provisioning.DialSSH(ctx, provisioning.SSHConfig{Trust: h.Trust, Host: s.Host, Port: s.Port, User: s.User, PrivateKey: s.PrivateKey})
				if err != nil {
					return "", err
				}
			}
			return provisioning.RunPrivilegedSSH(ctx, conn, script)
		}
		var running bool
		var err error
		if provisioning.HasStages(ctx) {
			running, err = provisioning.CancelStages(ctx, run)
		} else {
			var out string
			out, err = run(ctx, provisioning.CancelUpgradeScript(s.OperationID))
			running = strings.TrimSpace(out) != "STOPPED"
		}
		if err != nil {
			return Result{KeepOperationLock: true, RetryAt: time.Now().Add(15 * time.Second)}, err
		}
		if running {
			return Result{Status: queue.StatusPending, KeepOperationLock: true, RetryAt: time.Now().Add(15 * time.Second), PublicReason: "Waiting for package manager to finish before cancellation"}, nil
		}
	}

	return Result{Status: queue.StatusFailed, OperationState: "cancelled", PublicReason: "Installation cancelled"}, nil
}

func (h InstallSystemHandler) refreshAccess(s *InstallSystemState) error {
	if h.Trust == nil {
		return nil
	}
	var node, instance, installation, replaces util.UUID
	_, err := EditInstallationSeed(s.Next, func(raw json.RawMessage) (json.RawMessage, error) {
		var state struct {
			NodeID         util.UUID `json:"node_id"`
			InstanceID     util.UUID `json:"instance_id"`
			NodeInstanceID util.UUID `json:"node_instance_id"`
			InstallationID util.UUID `json:"installation_id"`
			Replaces       util.UUID `json:"replaces"`
			Identity       struct {
				NodeID         util.UUID `json:"node_id"`
				NodeInstanceID util.UUID `json:"node_instance_id"`
				InstallationID util.UUID `json:"installation_id"`
			} `json:"identity"`
		}
		if err := json.Unmarshal(raw, &state); err != nil {
			return nil, err
		}
		node, instance, installation, replaces = state.NodeID, state.NodeInstanceID, state.InstallationID, state.Replaces
		if instance.IsZero() {
			instance = state.InstanceID
		}
		if node.IsZero() {
			node, instance, installation = state.Identity.NodeID, state.Identity.NodeInstanceID, state.Identity.InstallationID
		}
		return raw, nil
	})
	if err != nil {
		return err
	}
	if node.IsZero() || instance.IsZero() || installation.IsZero() {
		return errors.New("system preparation has no installation identity")
	}
	access, err := provisioning.CurrentInstallationAccess(h.Trust, node, instance, installation, provisioning.SSHConfig{Host: s.Host, Port: s.Port, User: s.User, PrivateKey: s.PrivateKey}, replaces)
	if err != nil {
		return err
	}
	s.Host, s.Port, s.User, s.PrivateKey = access.Host, access.Port, access.User, access.PrivateKey
	s.Next, err = reinstallationAccess(s.Next, access)
	return err
}
