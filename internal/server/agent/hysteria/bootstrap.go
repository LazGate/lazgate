package hysteria

import (
	"context"
	"laz/internal/common/diagnostics"
	"laz/internal/server/agent/hysteria/native"
	"laz/internal/server/agent/provisioning"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

func (i *Installer) StartInstall(ctx context.Context, journal operations.OperationJournal, op operations.Operation, command Hysteria2Command, publish func(context.Context, model.Event) model.Event) {
	state, err := InitialInstallState(command)
	state.EventPrincipal = op.Initiator
	if err == nil {
		user := command.Request.BootstrapUser
		if user == "" {
			user = "root"
		}
		err = operations.EnqueueBootstrap(ctx, journal, op, state.NodeID, "hysteria", state, provisioning.SSHConfig{Host: state.Input.SSHHost, Port: state.Input.SSHPort, User: user, Password: command.Request.BootstrapPassword}, command.Request.AllowPackageUpgrade != nil && *command.Request.AllowPackageUpgrade)
	}
	if err != nil {
		operations.StartBootstrap(ctx, journal, op, func(context.Context) (util.UUID, *queue.Message, error) { return util.UUID{}, nil, err }, publish)
	}
}

func (i *Installer) HandleBootstrap(ctx context.Context, m queue.Message) (operations.Result, error) {
	var state InstallState
	ctx, job, err := operations.ReadBootstrap(ctx, m, &state)
	if err != nil {
		return operations.Result{Status: queue.StatusFailed}, err
	}
	job.Access.Trust = i.store
	ctx = provisioning.WithBootstrapAccess(ctx, job.Access)
	state, err = i.bootstrapHysteriaState(ctx, Hysteria2Command{Request: Hysteria2Request{SSHHost: job.Access.Host, SSHPort: job.Access.Port, BootstrapUser: job.Access.User, BootstrapPassword: job.Access.Password}}, state)
	if err != nil {
		return operations.Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error(), job.Access.Password, state.PrivateKey)}, nil
	}
	next := NewHysteriaInstallMessage(job.OperationID, state)
	next = operations.PrepareInstallSystem(job.OperationID, provisioning.SSHConfig{Host: state.Input.SSHHost, Port: state.Input.SSHPort, User: native.AgentUser, PrivateKey: state.PrivateKey}, job.Upgrade, append(append([]provisioning.Dependency{}, provisioning.BaseDependencies...), provisioning.CertificateDependencies...), next, job.Plan)
	if state.Input.EnableUFW {
		next.Type = operations.InstallFirewall
	}
	return operations.Result{Status: queue.StatusApplied, Next: []queue.Message{next}}, nil
}
