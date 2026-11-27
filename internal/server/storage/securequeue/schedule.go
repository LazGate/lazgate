package securequeue

import (
	"context"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"time"
)

func (s *SecureStore) OutboxWakeup() <-chan struct{} {
	if inner, ok := s.inner.(queue.OutboxSchedule); ok {
		return inner.OutboxWakeup()
	}
	return nil
}

func (s *SecureStore) NextOutboxWake(ctx context.Context, actor util.UUID, policy queue.ExpirationPolicy) (time.Time, error) {
	if inner, ok := s.inner.(queue.OutboxSchedule); ok {
		return inner.NextOutboxWake(ctx, actor, policy)
	}
	return time.Time{}, nil
}

func (s *SecureStore) NotifyOutbox() {
	if inner, ok := s.inner.(interface{ NotifyOutbox() }); ok {
		inner.NotifyOutbox()
	}
}

var _ queue.OutboxSchedule = (*SecureStore)(nil)
