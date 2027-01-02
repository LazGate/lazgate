package operations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

const (
	ReinstallAccess         = "reinstall.access"
	ReinstallCleanup        = "reinstall.cleanup"
	ReinstallVerify         = "reinstall.verify_access"
	ReinstallPrefix         = "reinstall.run."
	ReinstallCascadePrepare = "reinstall.cascade_prepare"
	ReinstallCascadeApply   = "reinstall.cascade_apply"
)

// Reinstallation is encrypted with the queue checkpoint. Management credentials
// remain available in every phase, including after cleanup and server restart.
type ReinstallationRestart struct {
	Ancestors      []provisioning.ReinstallationOwner `json:"ancestors,omitempty"`
	OperationID    util.UUID                          `json:"operation_id"`
	ReplacementID  util.UUID                          `json:"replacement_id"`
	AccessPrepared bool                               `json:"access_prepared"`
}
type Reinstallation struct {
	Restart       *ReinstallationRestart    `json:"restart,omitempty"`
	Related       []util.UUID               `json:"related,omitempty"`
	Cascades      []CascadeUpdate           `json:"cascades,omitempty"`
	CascadeIndex  int                       `json:"cascade_index,omitempty"`
	CascadeStep   int                       `json:"cascade_step,omitempty"`
	Completed     *Result                   `json:"completed,omitempty"`
	RetryID       util.UUID                 `json:"retry_id,omitempty"`
	OperationID   util.UUID                 `json:"operation_id"`
	NodeID        util.UUID                 `json:"node_id"`
	Kind          string                    `json:"kind"`
	Target        InstallationCleanupTarget `json:"target"`
	Access        provisioning.SSHConfig    `json:"access"`
	ReplacementID util.UUID                 `json:"replacement_id"`
	Inner         queue.Message             `json:"inner"`
}

func (p Reinstallation) Message(step string) queue.Message {
	p.Access.Trust = nil
	raw, _ := json.Marshal(p)
	return queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: step, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
}

type ReinstallationHandler struct {
	Cancel       func(context.Context, queue.Message) (Result, error)
	CascadePlans func(context.Context, util.UUID, util.UUID) ([]CascadeUpdate, error)
	Cascade      CascadeRuntime
	Run          func(context.Context, provisioning.SSHConfig, string) error
	Store        provisioning.NodeSSHStore
	Cleanup      func(context.Context, InstallationCleanupTarget) error
	Dispatch     func(context.Context, queue.Message) (Result, error)
}

func (h ReinstallationHandler) run(ctx context.Context, access provisioning.SSHConfig, script string) error {
	if h.Run != nil {
		return h.Run(ctx, access, script)
	}
	access.Trust = h.Store
	conn, err := provisioning.DialSSH(ctx, access)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Preserve the shared host lock held by RunSSH. A second sudo closes
	// descriptor 7 and makes OwnBootstrap wait on its own parent.
	_, err = provisioning.RunPrivilegedSSH(ctx, conn, script)
	return err
}
func (h ReinstallationHandler) Handle(ctx context.Context, m queue.Message) (Result, error) {
	var p Reinstallation
	if err := json.Unmarshal(m.Payload, &p); err != nil || p.OperationID.IsZero() || p.ReplacementID.IsZero() || p.Inner.ID.IsZero() {
		return Result{Status: queue.StatusFailed, PublicReason: "Invalid reinstallation checkpoint"}, nil
	}
	var err error
	next := ""
	switch m.Type {
	case ReinstallCascadePrepare:
		p.Cascades, err = h.CascadePlans(ctx, p.NodeID, p.OperationID)
		if err == nil && len(p.Cascades) == 0 {
			if p.Completed == nil {
				return Result{}, errors.New("missing installation result")
			}
			return *p.Completed, nil
		}
		next = ReinstallCascadeApply
	case ReinstallCascadeApply:
		if p.Completed == nil || p.CascadeIndex >= len(p.Cascades) || p.CascadeStep < 0 || p.CascadeStep > 3 {
			return Result{}, errors.New("invalid cascade restoration checkpoint")
		}
		job := p.Cascades[p.CascadeIndex]
		actions := []func(context.Context, CascadeUpdate) error{h.Cascade.ApplyTunnel, h.Cascade.Verify, h.Cascade.ApplyRouting, h.Cascade.VerifyRouting}
		err = actions[p.CascadeStep](ctx, job)
		if err == nil {
			p.CascadeStep++
			if p.CascadeStep == len(actions) {
				p.CascadeStep = 0
				p.CascadeIndex++
			}
			if p.CascadeIndex == len(p.Cascades) {
				return *p.Completed, nil
			}
		}
		next = ReinstallCascadeApply
	case ReinstallAccess:
		if h.Store != nil {
			access, e := provisioning.CurrentInstallationAccess(h.Store, p.Target.Node.ID, p.Target.Instance.ID, p.Target.InstallationID, p.Access, reinstallPrevious(p)...)
			if e != nil {
				return Result{}, e
			}
			p.Access = access
			p.Target.Instance.Host, p.Target.Instance.SSHPort = access.Host, access.Port
			if access.PrivateKey != "" && access.Password == "" {
				p.Target.Instance.SSHUser, p.Target.Instance.SSHKey = access.User, access.PrivateKey
			}
		}
		user := p.Target.Instance.SSHUser
		public, e := provisioning.SSHPublicKey(p.Target.Instance.SSHKey)
		if e != nil {
			return Result{}, e
		}
		body, e := provisioning.SSHUserScript(user, public)
		if e != nil {
			return Result{}, e
		}
		guards := map[string]string{"shoes.install": "test ! -e /etc/shoes\n! command -v shoes", "hysteria2.install": "test ! -e /etc/hysteria/config.yaml\n! command -v hysteria", "amneziawg.install": "test ! -e /etc/amnezia/amneziawg/awg0.conf\n! ip link show awg0 >/dev/null 2>&1", "masque.install": "test ! -e /etc/masque\n! command -v laz-masque-server"}
		guard, ok := guards[p.Kind]
		if !ok {
			return Result{}, errors.New("unsupported reinstallation protocol")
		}
		script, e := provisioning.OwnBootstrap(p.Target.InstallationID, user, guard+"\n! id "+util.ShellQuote(user)+" >/dev/null 2>&1\ntest ! -e /etc/"+user, body)
		if e != nil {
			return Result{}, e
		}
		if p.Restart != nil && p.Restart.AccessPrepared {
			script = "test \"$(id -u)\" = 0"
		}
		err = h.run(ctx, p.Access, provisioning.ArchitectureCheck+script)
		if err == nil {
			p.Access = provisioning.SSHConfig{Host: p.Target.Instance.Host, Port: p.Target.Instance.SSHPort, User: user, PrivateKey: p.Target.Instance.SSHKey}
			err = h.run(ctx, p.Access, "test \"$(id -u)\" = 0") // A separate, newly authenticated connection.
		}
		next = ReinstallCleanup
	case ReinstallCleanup:
		cleanupCtx := provisioning.WithReinstallation(ctx, p.Target.InstallationID, p.ReplacementID)
		if p.Restart != nil {
			cleanupCtx = provisioning.WithReinstallationRestart(cleanupCtx, p.Restart.OperationID, p.Restart.ReplacementID, p.Restart.Ancestors...)
		}
		err = h.Cleanup(cleanupCtx, p.Target)
		next = ReinstallVerify
	case ReinstallVerify:
		if h.Store != nil {
			p.Access, err = provisioning.CurrentInstallationAccess(h.Store, p.Target.Node.ID, p.Target.Instance.ID, p.Target.InstallationID, p.Access, reinstallPrevious(p)...)
			if err != nil {
				return Result{}, err
			}
		}
		err = h.run(ctx, p.Access, "test \"$(id -u)\" = 0")
		if err == nil {
			p.Inner, err = reinstallationAccess(p.Inner, p.Access)
		}
		next = ReinstallPrefix + p.Inner.Type
	default:
		if !strings.HasPrefix(m.Type, ReinstallPrefix) {
			return Result{}, errors.New("unknown reinstallation stage")
		}
		inner := p.Inner
		inner.ID = m.ID
		inner.ExpirationBase = m.ExpirationBase
		result, e := h.Dispatch(ctx, inner)
		for n, child := range result.Next {
			continuation := p
			continuation.Inner = child
			result.Next[n] = continuation.Message(ReinstallPrefix + child.Type)
			result.Next[n].AvailableAt = child.AvailableAt
		}
		if e == nil && result.Status == queue.StatusApplied && len(result.Next) == 0 && result.RetryAt.IsZero() && h.CascadePlans != nil {
			p.Completed = &result
			return Result{Status: queue.StatusApplied, Next: []queue.Message{p.Message(ReinstallCascadePrepare)}}, nil
		}
		return result, e
	}
	if err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: err.Error(), KeepOperationLock: true}, nil
	}
	r := Result{Status: queue.StatusApplied, Next: []queue.Message{p.Message(next)}}
	if m.Type == ReinstallCleanup {
		r.ConfigurationEvidence = map[string]any{"vps_cleanup": p.Target.InstallationID}
	}
	return r, nil
}
func (w *Worker) RegisterReinstallation(h ReinstallationHandler) {
	h.Dispatch = func(ctx context.Context, m queue.Message) (Result, error) {
		handler := w.handlers[m.Type]
		if handler == nil {
			return Result{}, errors.New("installation adapter unavailable")
		}
		return handler.Handle(ctx, m)
	}
	h.Cancel = func(ctx context.Context, m queue.Message) (Result, error) {
		handler := w.handlers[m.Type]
		if control, ok := handler.(CancellationHandler); ok {
			return control.HandleCancellation(ctx, m)
		}
		return Result{Status: queue.StatusFailed, OperationState: "cancelled", PublicReason: "Installation cancelled"}, nil
	}
	types := []string{ReinstallAccess, ReinstallCleanup, ReinstallVerify, ReinstallCascadePrepare, ReinstallCascadeApply}
	for typ := range w.handlers {
		if IsInstallPreparation(typ) || strings.Contains(typ, ".install.") {
			types = append(types, ReinstallPrefix+typ)
		}
	}
	for _, typ := range types {
		w.Register(typ, h)
	}
}

func (h ReinstallationHandler) HandleCancellation(ctx context.Context, m queue.Message) (Result, error) {
	if m.Type == ReinstallCascadeApply {
		var p Reinstallation
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return Result{}, err
		}
		if p.CascadeIndex >= len(p.Cascades) {
			return Result{}, errors.New("invalid cascade index")
		}
		raw, _ := json.Marshal(p.Cascades[p.CascadeIndex])
		m.Payload = raw
		return (CascadeHandler{Runtime: h.Cascade}).HandleCancellation(ctx, m)
	}

	if strings.HasPrefix(m.Type, ReinstallPrefix) {
		var p Reinstallation
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return Result{}, err
		}
		p.Inner.ID = m.ID
		return h.Cancel(ctx, p.Inner)
	}
	return Result{Status: queue.StatusFailed, OperationState: "cancelled", PublicReason: "Reinstallation cancelled; management access retained"}, nil
}

func reinstallPrevious(p Reinstallation) []util.UUID {
	if p.Restart == nil {
		return nil
	}
	ids := []util.UUID{p.Restart.ReplacementID}
	for _, owner := range p.Restart.Ancestors {
		ids = append(ids, owner.ReplacementID)
	}
	return ids
}

// Carry verified management access into the fresh bootstrap as well as cleanup.
func reinstallationAccess(m queue.Message, access provisioning.SSHConfig) (queue.Message, error) {
	public, err := provisioning.SSHPublicKey(access.PrivateKey)
	if err != nil {
		return m, err
	}
	updated, err := EditInstallationSeed(m, func(raw json.RawMessage) (json.RawMessage, error) {
		var state map[string]json.RawMessage
		if e := json.Unmarshal(raw, &state); e != nil {
			return nil, e
		}
		var input map[string]json.RawMessage
		if e := json.Unmarshal(state["input"], &input); e != nil {
			return nil, e
		}
		input["ssh_host"], _ = json.Marshal(access.Host)
		input["ssh_port"], _ = json.Marshal(access.Port)
		state["input"], _ = json.Marshal(input)
		for _, name := range []string{"private_key", "ssh_key"} {
			if _, ok := state[name]; ok {
				state[name], _ = json.Marshal(access.PrivateKey)
			}
		}
		if _, ok := state["public_key"]; ok {
			state["public_key"], _ = json.Marshal(public)
		}
		if identity, ok := state["identity"]; ok {
			var fields map[string]json.RawMessage
			if e := json.Unmarshal(identity, &fields); e != nil {
				return nil, e
			}
			fields["private_key"], _ = json.Marshal(access.PrivateKey)
			fields["public_key"], _ = json.Marshal(public)
			state["identity"], _ = json.Marshal(fields)
		}
		return json.Marshal(state)
	})
	if err != nil {
		return m, err
	}
	if strings.HasSuffix(updated.Type, ".bootstrap") {
		var job BootstrapJob
		if err = json.Unmarshal(updated.Payload, &job); err != nil {
			return m, err
		}
		job.Access = access
		updated.Payload, err = json.Marshal(job)
	}
	return updated, err
}
