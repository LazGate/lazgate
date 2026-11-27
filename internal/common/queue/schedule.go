package queue

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"laz/internal/common/util"
)

// OutboxSchedule is an optional scheduling capability, separate from Store.
// Wakeups coalesce and are hints: consumers must recheck NextOutboxWake.
type OutboxSchedule interface {
	OutboxWakeup() <-chan struct{}
	NextOutboxWake(context.Context, util.UUID, ExpirationPolicy) (time.Time, error)
}

func (s *SQLStore) outboxWakeup() chan struct{} {
	s.wakeOnce.Do(func() { s.wake = make(chan struct{}, 1) })
	return s.wake
}

func (s *SQLStore) OutboxWakeup() <-chan struct{} { return s.outboxWakeup() }

// NotifyOutbox must be called after COMMIT by external transaction owners.
// The channel is never closed, so concurrent notification and Close are safe.
func (s *SQLStore) NotifyOutbox() {
	select {
	case s.outboxWakeup() <- struct{}{}:
	default:
	}
}

func (s *SQLStore) notifyChanged(result sql.Result, err error) {
	if err == nil && result != nil {
		if n, err := result.RowsAffected(); err == nil && n > 0 {
			s.NotifyOutbox()
		}
	}
}

// Probe each policy type separately so changing retention needs no row rewrite.
func (s *SQLStore) NextOutboxWake(ctx context.Context, actor util.UUID, policy ExpirationPolicy) (time.Time, error) {
	if actor.IsZero() {
		return time.Time{}, errors.New("actor ID is required")
	}
	var queries []string
	var values []any
	add := func(condition string, args []any, ttl time.Duration) {
		queries = append(queries, outboxScheduleSQL(condition))
		for i := 0; i < 4; i++ {
			if i%2 == 1 {
				values = append(values, ttl.Milliseconds())
			}
			values = append(values, actor)
			values = append(values, args...)
		}
	}
	keys := policy.types()
	for _, typ := range keys {
		if ttl := policy.Lifetimes[typ]; ttl > 0 {
			add("type=?", []any{typ}, ttl)
		}
	}
	if policy.DefaultLifetime > 0 {
		condition := "1=1"
		var args []any
		if len(keys) > 0 {
			condition = "type not in (" + strings.TrimSuffix(strings.Repeat("?,", len(keys)), ",") + ")"
			for _, typ := range keys {
				args = append(args, typ)
			}
		}
		add(condition, args, policy.DefaultLifetime)
	}
	if len(queries) == 0 {
		return time.Time{}, nil
	}
	var deadline sql.NullInt64
	query := "select min(deadline) from (" + strings.Join(queries, " union all ") + ") as policies"
	if err := s.queryRow(ctx, query, values...).Scan(&deadline); err != nil {
		return time.Time{}, err
	}
	if !deadline.Valid {
		return time.Time{}, nil
	}
	return time.UnixMilli(deadline.Int64).UTC(), nil
}

var _ OutboxSchedule = (*SQLStore)(nil)

func outboxScheduleSQL(condition string) string {
	return `select min(deadline) as deadline from (
select (select available_at_ms from transport_outbox_messages where actor_id=? and status='pending' and ` + condition + ` order by available_at_ms limit 1) as deadline
union all select (select expiration_base_ms+? from transport_outbox_messages where actor_id=? and status='pending' and ` + condition + ` order by expiration_base_ms limit 1)
union all select (select available_at_ms from transport_outbox_messages where actor_id=? and status='in_flight' and ` + condition + ` order by available_at_ms limit 1)
union all select (select expiration_base_ms+? from transport_outbox_messages where actor_id=? and status='in_flight' and ` + condition + ` order by expiration_base_ms limit 1)
) as deadlines`
}
