package store

import (
	"laz/internal/common/protocol"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

// Keep the inclusive time boundary: changes committed in the cursor's
// millisecond must be replayed. ID pagination and LIMIT follow this filter.
func syncQuery(node util.UUID, kind model.Protocol, q agentprotocol.Query, active string) (string, []any, error) {
	if err := protocol.ValidatePageSize(q.PageSize); err != nil {
		return "", nil, err
	}
	where := " where c.node_id=? and c.protocol=?"
	args := []any{node, kind}
	if !q.FromConnectionID.IsZero() {
		where += " and c.id>?"
		args = append(args, q.FromConnectionID)
	}
	if q.Full {
		where += " and (" + active + ")"
	} else {
		where += " and c.desired_version_ms>0 and c.desired_version_ms>=?"
		args = append(args, q.SinceManifestStartedAtMS)
	}
	return where + " order by c.id limit ?", append(args, q.PageSize), nil
}
