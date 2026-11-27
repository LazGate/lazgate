package queue

import (
	"context"
	"database/sql"
	"errors"
	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
	"log/slog"
	"time"
)

var ErrMessageNotProcessing = errors.New("message is not processing")

func isTerminalProcessingStatus(status Status) bool {
	switch status {
	case StatusSucceeded, StatusFailed:
		return true
	}
	return false
}

func (s *SQLStore) GetProcessedResult(ctx context.Context, actor util.UUID, messageID util.UUID) (ProcessedMessage, bool, error) {
	if err := (Message{ID: messageID, ActorID: actor}).ValidateIdentity(); err != nil {
		return ProcessedMessage{}, false, err
	}
	row := s.queryRow(ctx, `select actor_id, id, type, status, result, error, processed_at_ms from transport_processed_messages where actor_id = ? and id = ?`,
		actor, messageID)
	msg, err := scanProcessed(row)
	if errors.Is(err, sql.ErrNoRows) {
		return ProcessedMessage{}, false, nil
	}
	if err != nil {
		return ProcessedMessage{}, false, err
	}
	return msg, true, nil
}

func (s *SQLStore) CompleteProcessing(ctx context.Context, actor util.UUID, messageID util.UUID, typ string, status Status, result []byte, errMsg string) error {
	errMsg = diagnostics.Text(errMsg)
	if err := (Message{ID: messageID, ActorID: actor}).ValidateIdentity(); err != nil {
		return err
	}
	if !isTerminalProcessingStatus(status) {
		return errors.New("processed result requires a terminal status")
	}
	res, err := s.exec(ctx, `update transport_processed_messages set status=?,result=?,error=?,processed_at_ms=?
where actor_id=? and id=? and type=? and status='processing'`,
		string(status), result, errMsg, time.Now().UTC().UnixMilli(), actor, messageID, typ)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrMessageNotProcessing
	}
	return nil
}

// BeginProcessing atomically claims only absent or unprocessed messages.
func (s *SQLStore) BeginProcessing(ctx context.Context, actor, id util.UUID, typ string) (bool, error) {
	if err := (Message{ID: id, ActorID: actor}).ValidateIdentity(); err != nil {
		return false, err
	}
	res, err := s.exec(ctx, `insert into transport_processed_messages(actor_id,id,type,status,error,processed_at_ms)
 values(?,?,?,'processing','',?) on conflict(actor_id,id) do update set status='processing',result=NULL,error='',processed_at_ms=excluded.processed_at_ms
 where transport_processed_messages.status='unprocessed' and transport_processed_messages.type=excluded.type`, actor, id, typ, time.Now().UTC().UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ResetProcessing is called once during process startup, before accepting messages.
func (s *SQLStore) ResetProcessing(ctx context.Context) error {
	_, err := s.exec(ctx, `update transport_processed_messages set status='unprocessed',result=NULL,error='' where status='processing'`)
	return err
}

func (s *SQLStore) ReleaseProcessing(ctx context.Context, actor, id util.UUID) error {
	_, err := s.exec(ctx, `update transport_processed_messages set status='unprocessed',result=NULL,error='',processed_at_ms=? where actor_id=? and id=? and status='processing'`, time.Now().UTC().UnixMilli(), actor, id)
	return err
}

// AcquireProcessing waits for a concurrent processor, then either claims the
// message or returns its terminal outcome. No request payload is queued.
func AcquireProcessing(ctx context.Context, store Store, actor, id util.UUID, typ string) (ProcessedMessage, bool, error) {
	for {
		if err := ctx.Err(); err != nil {
			return ProcessedMessage{}, false, err
		}
		saved, found, err := store.GetProcessedResult(ctx, actor, id)
		if err != nil {
			return ProcessedMessage{}, false, err
		}
		if found {
			if saved.Type != typ {
				return ProcessedMessage{}, false, errors.New("processed message type mismatch")
			}
			if isTerminalProcessingStatus(saved.Status) {
				return saved, false, nil
			}
			if saved.Status != StatusProcessing && saved.Status != StatusUnprocessed {
				return ProcessedMessage{}, false, errors.New("invalid processing status")
			}

		}
		if !found || saved.Status == StatusUnprocessed {
			claimed, err := store.BeginProcessing(ctx, actor, id, typ)
			if err != nil || claimed {
				return ProcessedMessage{}, claimed, err
			}
		}
		timer := time.NewTimer(10 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ProcessedMessage{}, false, ctx.Err()
		case <-timer.C:
		}
	}
}

// ReleaseIncomplete leaves unsuccessful attempts retryable, even after their
// request context was cancelled. A terminal result is never changed.
func ReleaseIncomplete(store Store, actor, id util.UUID) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.ReleaseProcessing(ctx, actor, id); err != nil {
		slog.Warn("cannot release message processing", "message_id", id, "error", err)
	}
}
