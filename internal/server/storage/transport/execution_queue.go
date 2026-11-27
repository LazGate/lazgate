package transport

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/diagnostics"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"time"
)

func (s *Store) ListExecutionQueue(ctx context.Context, offset int) ([]operations.ExecutionTask, bool, error) {
	if offset < 0 || offset > 100000 {
		return nil, false, errors.New("invalid queue offset")
	}
	now := time.Now()
	policy := operations.ExpirationPolicy()
	policy.DefaultLifetime = 0
	filter, filterArgs := policy.FilterSQL("m", now, false)
	query := `select m.id,m.type,m.status,m.available_at_ms,m.created_at_ms,m.attempts,m.error,
o.id,o.node_id,coalesce(o.node_name,''),case when m.type=? and o.id is null then m.payload else null end
from transport_outbox_messages m left join server_operations o on o.current_message_id=m.id
where m.actor_id=? and m.status in ('pending','in_flight') and ` + filter + `
order by m.created_at_ms,m.id limit 51 offset ?`
	args := append([]any{operations.TypeNodeAuthRefresh, queue.ServerActorID}, filterArgs...)
	args = append(args, offset)
	rows, err := s.query(ctx, s.bind(query), args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	items := []operations.ExecutionTask{}
	for rows.Next() {
		var item operations.ExecutionTask
		var status queue.Status
		var available int64
		var payload []byte
		if err := rows.Scan(&item.ID, &item.Type, &status, &available, &item.CreatedAtMS, &item.Attempts, &item.LastError, &item.OperationID, &item.NodeID, &item.NodeName, &payload); err != nil {
			return nil, false, err
		}
		item.LastError = diagnostics.Text(item.LastError)
		if len(payload) > 0 {
			plain, err := s.box.Decrypt(payload)
			if err == nil {
				var target struct {
					NodeID util.UUID `json:"node_id"`
				}
				if json.Unmarshal(plain, &target) == nil {
					item.NodeID = target.NodeID
				}
			}
		}
		item.State, item.WaitReason = operations.ExecutionWaiting, operations.WaitWorker
		if status == queue.StatusInFlight {
			if available > now.UnixMilli() {
				item.State, item.WaitReason = operations.ExecutionRunning, operations.WaitExecution
			} else {
				item.WaitReason = operations.WaitLease
			}
		} else {
			item.NextAttemptMS = available
			switch {
			case item.LastError != "":
				item.State, item.WaitReason = operations.ExecutionRetry, operations.WaitRetry
			case item.Attempts > 0 && item.Type == operations.TypeNodeAuthRefresh:
				item.WaitReason = operations.WaitSync
			case item.Attempts > 0:
				item.WaitReason = operations.WaitConfirmation
			case available > now.UnixMilli():
				item.WaitReason = operations.WaitSchedule
			}
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	more := len(items) > 50
	if more {
		items = items[:50]
	}
	return items, more, nil
}
