package amnezia

import (
	"context"
	"laz/internal/common/diagnostics"
	"laz/internal/server/agent/amnezia/native"
	"laz/internal/server/agent/provisioning"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

func (i *Installer) StartInstall(ctx context.Context, journal operations.OperationJournal, op operations.Operation, input AWGRequest, serverURL, target, downloads string, publish func(context.Context, model.Event) model.Event) {
	state, err := i.initialAWGState(ctx, input, serverURL, target, downloads)
	state.EventPrincipal = op.Initiator
	if err == nil {
		user := input.BootstrapUser
		if user == "" {
			user = "root"
		}
		err = operations.EnqueueBootstrap(ctx, journal, op, state.Identity.NodeID, "awg", state, provisioning.SSHConfig{Host: state.Input.SSHHost, Port: state.Input.SSHPort, User: user, Password: input.BootstrapPassword}, input.AllowPackageUpgrade != nil && *input.AllowPackageUpgrade)
	}
	if err != nil {
		operations.StartBootstrap(ctx, journal, op, func(context.Context) (util.UUID, *queue.Message, error) { return util.UUID{}, nil, err }, publish)
	}
}

func (i *Installer) HandleBootstrap(ctx context.Context, m queue.Message) (operations.Result, error) {
	var state AWGState
	ctx, job, err := operations.ReadBootstrap(ctx, m, &state)
	if err != nil {
		return operations.Result{Status: queue.StatusFailed}, err
	}
	job.Access.Trust = i.store
	err = i.bootstrapAccess(ctx, state, job.Access)
	if err != nil {
		return operations.Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error(), job.Access.Password, state.Identity.PrivateKey)}, nil
	}
	next := NewAWGInstallMessage(job.OperationID, state)
	next = operations.PrepareInstallSystem(job.OperationID, provisioning.SSHConfig{Host: state.Input.SSHHost, Port: state.Input.SSHPort, User: "lazgate-amnezia-agent", PrivateKey: state.Identity.PrivateKey}, job.Upgrade, append(append([]provisioning.Dependency{}, provisioning.BaseDependencies...), native.Dependencies...), next, job.Plan)
	if state.Input.EnableUFW {
		next.Type = operations.InstallFirewall
	}
	return operations.Result{Status: queue.StatusApplied, Next: []queue.Message{next}}, nil
}
