package admin

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

type QueueNodes interface {
	GetNode(util.UUID) (model.Node, error)
}

func ExecutionQueuePage(ctx context.Context, reader operations.ExecutionQueue, nodes QueueNodes, offset int) ([]operations.ExecutionTask, bool, error) {
	items, more, err := reader.ListExecutionQueue(ctx, offset)
	if err != nil {
		return nil, false, err
	}
	cache := map[util.UUID]model.Node{}
	for i := range items {
		item := &items[i]
		if item.NodeID.IsZero() {
			continue
		}
		node, ok := cache[item.NodeID]
		if !ok {
			node, err = nodes.GetNode(item.NodeID)
			if err != nil && !errors.Is(err, storageerrors.ErrNotFound) {
				return nil, false, err
			}
			cache[item.NodeID] = node
		}
		if node.ID.IsZero() {
			item.NodeID = util.UUID{}
		} else {
			item.NodeName = node.Name
		}
	}
	return items, more, nil
}
