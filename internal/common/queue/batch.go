package queue

import (
	"context"

	"laz/internal/common/util"
)

type Acknowledgement struct {
	ID     util.UUID
	Result []byte
}

// BatchStore is an optional, atomic outbox persistence capability.
// Empty batches are no-ops. Entries are applied in order: enqueue keeps the
// first (actor, ID), while repeated acknowledgements keep the last result.
type BatchStore interface {
	EnqueueBatchIfAbsent(ctx context.Context, messages []Message) error
	MarkAckedBatch(ctx context.Context, acknowledgements []Acknowledgement) error
}

func (s *SQLStore) EnqueueBatchIfAbsent(ctx context.Context, messages []Message) error {
	args := make([][]any, len(messages))
	for i, msg := range messages {
		var err error
		args[i], err = messageArgs(msg)
		if err != nil {
			return err
		}
	}
	return s.execBatch(ctx, writeMessageSQL("transport_outbox_messages", false), args)
}

func (s *SQLStore) MarkAckedBatch(ctx context.Context, acknowledgements []Acknowledgement) error {
	args := make([][]any, len(acknowledgements))
	for i, ack := range acknowledgements {
		var err error
		args[i], err = markDoneArgs(ack.ID, StatusAcked, ack.Result, "")
		if err != nil {
			return err
		}
	}
	return s.execBatch(ctx, markDoneSQL("transport_outbox_messages"), args)
}

func (s *SQLStore) execBatch(ctx context.Context, query string, args [][]any) error {
	if len(args) == 0 {
		return nil
	}
	// Prepare before acquiring SQLite's sole connection for the transaction.
	stmt, err := s.statement(ctx, query)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	bound := tx.StmtContext(ctx, stmt)
	defer bound.Close()
	changed := false
	for _, values := range args {
		result, err := bound.ExecContext(ctx, SQLArgs(s.dialect, values)...)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		changed = changed || n > 0
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if changed {
		s.NotifyOutbox()
	}
	return nil
}

var _ BatchStore = (*SQLStore)(nil)
