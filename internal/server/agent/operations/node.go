package operations

import (
	"laz/internal/server/common/model"
)

func PublicNode(node model.Node) map[string]any {
	return map[string]any{
		"id": node.ID, "name": node.Name, "type": node.Type, "region": node.Region, "status": node.Status,
	}
}
