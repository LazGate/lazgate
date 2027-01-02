package store

import (
	"context"
	"database/sql"
	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/storageerrors"
)

func (s *SecureStore) FinishVPNRemoval(ctx context.Context, node, installation util.UUID, plan cascade.Removal) error {
	return s.inner.FinishVPNRemoval(ctx, node, installation, plan)
}

// Publish the completed removal in one transaction. The outgoing credential
// has already been revoked on the exit if this was its last participant.
func (s *SQLStore) FinishVPNRemoval(ctx context.Context, node, installation util.UUID, plan cascade.Removal) error {
	_, err := s.deleteNode(ctx, node, installation, func(tx *sql.Tx) error {
		var count int
		if e := tx.QueryRowContext(ctx, s.rebind(`select count(*) from agent_installations a join node_instances i on i.id=a.node_instance_id where i.node_id=? and a.id=? and i.status='active' and a.status='active'`), s.sqlArgs(node, installation)...).Scan(&count); e != nil {
			return e
		}
		if count != 1 {
			return storageerrors.ErrConflict
		}
		state, e := s.cascadeState(ctx, tx)
		if e != nil {
			return e
		}
		current, e := state.PlanRemoval(node)
		if e != nil {
			return e
		}
		if current != plan {
			return storageerrors.ErrConflict
		}
		if plan.Last {
			if e = tx.QueryRowContext(ctx, s.rebind(`select count(*) from connections where id=? and node_id=? and user_id=? and desired_status='deleted'`), s.sqlArgs(plan.Link.ConnectionID, plan.Link.ExitNodeID, plan.Link.UserID)...).Scan(&count); e != nil {
				return e
			}
			if count != 1 {
				return storageerrors.ErrConflict
			}
		}
		if e = s.removeCascade(ctx, tx, node); e != nil {
			return e
		}
		if plan.Last {
			if e = s.retireCascadeUser(ctx, tx, plan.Link.UserID); e != nil {
				return e
			}
		}
		// No agent remains to acknowledge the local connections.
		if _, e = tx.ExecContext(ctx, s.rebind(`update connections set applied_status=desired_status,applied_version_ms=desired_version_ms,last_error_id=null where node_id=? and desired_status='deleted'`), s.sqlArgs(node)...); e != nil {
			return e
		}
		_, e = tx.ExecContext(ctx, s.rebind(`delete from ddns_hosts where node_id=? and not exists(select 1 from ddns_plans where name=ddns_hosts.name and active=TRUE)`), s.sqlArgs(node)...)
		return e
	})
	return err
}
