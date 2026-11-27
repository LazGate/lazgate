package amnezia

import (
	"context"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

func (i *Installer) StartInstall(ctx context.Context, journal operations.OperationJournal, op operations.Operation, input AWGRequest, serverURL, target, downloads string, publish func(context.Context, model.Event) model.Event) {
	operations.StartBootstrap(ctx, journal, op, func(ctx context.Context) (util.UUID, *queue.Message, error) {
		state, err := i.BootstrapAWG(ctx, input, serverURL, target, downloads)
		state.EventPrincipal = op.Initiator
		msg := NewAWGInstallMessage(op.ID, state)
		return state.Identity.NodeID, &msg, err
	}, publish)
}
