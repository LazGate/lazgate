package hysteria

import (
	"context"

	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	agenttelemetry "laz/internal/server/agent/common/telemetry"
	"laz/internal/server/common/model"
)

type Store interface {
	agenttelemetry.Store
	agentprotocol.InstallationRecordStore
	GetNode(id util.UUID) (model.Node, error)
	ListHysteriaSyncConnections(ctx context.Context, nodeID util.UUID, query agentprotocol.Query) ([]agentprotocol.StoredConnection[string], error)
}
