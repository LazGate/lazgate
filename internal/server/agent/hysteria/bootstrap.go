package hysteria

import (
	"context"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

func (i *Installer) StartInstall(ctx context.Context, journal operations.OperationJournal, op operations.Operation, command Hysteria2Command, publish func(context.Context, model.Event) model.Event) {
	operations.StartBootstrap(ctx, journal, op, func(ctx context.Context) (util.UUID, *queue.Message, error) {
		state, err := i.BootstrapHysteriaInstall(ctx, command)
		state.EventPrincipal = op.Initiator
		msg := NewHysteriaInstallMessage(op.ID, state)
		return state.NodeID, &msg, err
	}, publish)
}
