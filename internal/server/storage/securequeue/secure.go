package securequeue

import (
	"context"
	"fmt"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/encryption"
	"log/slog"
	"time"
)

type SecureStore struct {
	inner    queue.Store
	box      *encryption.Cipher
	verified bool
}

func WrapSecrets(inner queue.Store, key string) (queue.Store, error) {
	box, err := encryption.New(key)
	if err != nil {
		return nil, err
	}
	verified := false
	if sql, ok := inner.(*queue.SQLStore); ok {
		if err := VerifyEncryptionKey(context.Background(), sql, box); err != nil {
			return nil, err
		}
		verified = true
	}
	if box == nil {
		return inner, nil
	}
	return &SecureStore{inner: inner, box: box, verified: verified}, nil
}
func (s *SecureStore) protect(m queue.Message) (queue.Message, error) {
	var err error
	m.Payload, err = s.box.Encrypt(m.Payload)
	if err != nil {
		return queue.Message{}, err
	}
	m.ResultPayload, err = s.box.Encrypt(m.ResultPayload)
	return m, err
}
func (s *SecureStore) reveal(m queue.Message) (queue.Message, error) {
	var err error
	m.Payload, err = s.box.Decrypt(m.Payload)
	if err != nil {
		return queue.Message{}, err
	}
	m.ResultPayload, err = s.box.Decrypt(m.ResultPayload)
	return m, err
}
func (s *SecureStore) Enqueue(ctx context.Context, m queue.Message) error {
	v, err := s.protect(m)
	if err != nil {
		return err
	}
	return s.inner.Enqueue(ctx, v)
}
func (s *SecureStore) EnqueueIfAbsent(ctx context.Context, m queue.Message) error {
	v, err := s.protect(m)
	if err != nil {
		return err
	}
	return s.inner.EnqueueIfAbsent(ctx, v)
}
func (s *SecureStore) revealBatch(ctx context.Context, msgs []queue.Message, err error) ([]queue.Message, error) {
	if err != nil {
		return nil, err
	}
	out := make([]queue.Message, 0, len(msgs))
	for _, msg := range msgs {
		v, e := s.reveal(msg)
		if e != nil {
			if !s.verified {
				return nil, fmt.Errorf("decode message %s: %w", msg.ID, e)
			}
			if e := s.inner.Quarantine(ctx, msg, "corrupt encrypted message"); e != nil {
				return nil, e
			}
			slog.Error("queue message quarantined", "actor_id", msg.ActorID, "message_id", msg.ID, "error", e)
			continue
		}
		out = append(out, v)
	}
	return out, nil
}
func (s *SecureStore) LeasePending(ctx context.Context, id util.UUID, n int, d time.Duration, policy queue.ExpirationPolicy) ([]queue.Message, error) {
	v, e := s.inner.LeasePending(ctx, id, n, d, policy)
	return s.revealBatch(ctx, v, e)
}
func (s *SecureStore) MarkApplied(ctx context.Context, id util.UUID, p []byte) error {
	v, e := s.box.Encrypt(p)
	if e != nil {
		return e
	}
	return s.inner.MarkApplied(ctx, id, v)
}
func (s *SecureStore) MarkAcked(ctx context.Context, id util.UUID, p []byte) error {
	v, e := s.box.Encrypt(p)
	if e != nil {
		return e
	}
	return s.inner.MarkAcked(ctx, id, v)
}
func (s *SecureStore) MarkFailed(ctx context.Context, id util.UUID, e string, t time.Time) error {
	return s.inner.MarkFailed(ctx, id, e, t)
}
func (s *SecureStore) MarkExpired(ctx context.Context, id util.UUID, e string) error {
	return s.inner.MarkExpired(ctx, id, e)
}
func (s *SecureStore) Quarantine(ctx context.Context, m queue.Message, e string) error {
	return s.inner.Quarantine(ctx, m, e)
}
func (s *SecureStore) GetProcessedResult(ctx context.Context, actor util.UUID, id util.UUID) (queue.ProcessedMessage, bool, error) {
	v, ok, e := s.inner.GetProcessedResult(ctx, actor, id)
	if e != nil || !ok {
		return v, ok, e
	}
	v.Result, e = s.box.Decrypt(v.Result)
	if e != nil {
		return queue.ProcessedMessage{}, false, fmt.Errorf("decode dedup response %s: %w", id, e)
	}
	return v, true, nil
}
func (s *SecureStore) CompleteProcessing(ctx context.Context, actor util.UUID, id util.UUID, typ string, status queue.Status, p []byte, errMsg string) error {
	v, e := s.box.Encrypt(p)
	if e != nil {
		return e
	}
	return s.inner.CompleteProcessing(ctx, actor, id, typ, status, v, errMsg)
}
func (s *SecureStore) RequeueExpiredLeases(ctx context.Context, id util.UUID, policy queue.ExpirationPolicy) error {
	return s.inner.RequeueExpiredLeases(ctx, id, policy)
}
func (s *SecureStore) Cleanup(ctx context.Context, p queue.CleanupPolicy) error {
	return s.inner.Cleanup(ctx, p)
}
func (s *SecureStore) Close() error { return s.inner.Close() }

func (s *SecureStore) BeginProcessing(ctx context.Context, actor, id util.UUID, typ string) (bool, error) {
	return s.inner.BeginProcessing(ctx, actor, id, typ)
}
func (s *SecureStore) ResetProcessing(ctx context.Context) error { return s.inner.ResetProcessing(ctx) }
func (s *SecureStore) ReleaseProcessing(ctx context.Context, actor, id util.UUID) error {
	return s.inner.ReleaseProcessing(ctx, actor, id)
}
