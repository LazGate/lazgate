package common

import (
	"context"
	"errors"

	"laz/internal/server/common/model"
)

// Diagnostics dispatches runtime diagnostics to the node's protocol client.
type Diagnostics map[model.NodeType]RuntimeRequester

func (d Diagnostics) Run(ctx context.Context, node model.Node, kind string) (string, error) {
	requester, ok := d[node.Type]
	if !ok {
		return "", errors.New("diagnostics are not supported for this node")
	}
	return Diagnostic(ctx, requester, node.ID, kind)
}
