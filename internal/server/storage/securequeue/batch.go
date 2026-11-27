package securequeue

import (
	"context"
	"errors"
	"laz/internal/common/queue"
)

func (s *SecureStore) EnqueueBatchIfAbsent(ctx context.Context, messages []queue.Message) error {
	if len(messages) == 0 {
		return nil
	}
	inner, ok := s.inner.(queue.BatchStore)
	if !ok {
		return errors.New("wrapped queue store does not support batches")
	}
	protected := make([]queue.Message, len(messages))
	for i, msg := range messages {
		var err error
		protected[i], err = s.protect(msg)
		if err != nil {
			return err
		}
	}
	return inner.EnqueueBatchIfAbsent(ctx, protected)
}

func (s *SecureStore) MarkAckedBatch(ctx context.Context, acknowledgements []queue.Acknowledgement) error {
	if len(acknowledgements) == 0 {
		return nil
	}
	inner, ok := s.inner.(queue.BatchStore)
	if !ok {
		return errors.New("wrapped queue store does not support batches")
	}
	protected := make([]queue.Acknowledgement, len(acknowledgements))
	for i, ack := range acknowledgements {
		result, err := s.box.Encrypt(ack.Result)
		if err != nil {
			return err
		}
		protected[i] = queue.Acknowledgement{ID: ack.ID, Result: result}
	}
	return inner.MarkAckedBatch(ctx, protected)
}

var _ queue.BatchStore = (*SecureStore)(nil)
