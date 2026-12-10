package transport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"

	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/storageerrors"
)

// RecordActionBatch commits the cursor, previews and full masked output together.
// A lost acknowledgement can redeliver the same batch without duplicating bytes.
func (s *Store) RecordActionBatch(ctx context.Context, messageID, operationID util.UUID, batch provisioning.ActionBatch) error {
	if len(batch.Events) == 0 || len(batch.Events) > 8 || batch.Through != batch.Events[len(batch.Events)-1].Sequence {
		return errors.New("invalid journal page")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize imports for this operation, on both SQLite and PostgreSQL.
	result, err := s.execTx(ctx, tx, s.bind(`update server_operations set current_step=current_step where id=? and current_message_id=?`), operationID, messageID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("journal operation is no longer current")
	}
	var cursor int64
	err = s.queryRowTx(ctx, tx, s.bind(`select sequence from server_operation_journal_cursors where operation_id=?`), operationID).Scan(&cursor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	for _, event := range batch.Events {
		event.Output = diagnostics.FullOutput(event.Output)
		if event.Sequence <= 0 || event.Action.ID.IsZero() || len(event.Output) > 128*1024 {
			return errors.New("invalid journal event")
		}
		if event.Sequence <= cursor {
			var actionID util.UUID
			var output string
			if err = s.queryRowTx(ctx, tx, s.bind(`select action_id,output from server_operation_output_chunks where operation_id=? and sequence=?`), operationID, event.Sequence).Scan(&actionID, &output); err != nil {
				return err
			}
			if actionID != event.Action.ID || diagnostics.FullOutput(output) != event.Output {
				return errors.New("journal sequence content changed")
			}
			continue
		}
		if event.Sequence != cursor+1 {
			return fmt.Errorf("journal gap after %d", cursor)
		}
		action := event.Action
		if err = s.writeOperationAction(ctx, tx, operationID, action); err != nil {
			return err
		}
		// Output is already masked by the root executor before disk persistence.
		// Repeat credential filtering without applying the preview size limit.
		if _, err = s.execTx(ctx, tx, s.bind(`insert into server_operation_output_chunks(operation_id,sequence,action_id,output) values(?,?,?,?)`), operationID, event.Sequence, action.ID, event.Output); err != nil {
			return err
		}
		cursor = event.Sequence
	}
	if _, err = s.execTx(ctx, tx, s.bind(`insert into server_operation_journal_cursors(operation_id,sequence) values(?,?) on conflict(operation_id) do update set sequence=excluded.sequence`), operationID, cursor); err != nil {
		return err
	}
	if err = s.operationChanged(ctx, tx, operationID); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

// WriteActionOutput streams the committed prefix of a log without assembling it
// in memory. An active command may have further chunks on its next observation.
func (s *Store) WriteActionOutput(ctx context.Context, operationID, actionID util.UUID, out io.Writer) error {
	var available int
	err := s.db.QueryRowContext(ctx, s.bind(`select full_output from server_operation_actions where operation_id=? and id=?`), operationID, actionID).Scan(&available)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && available == 0) {
		return storageerrors.ErrNotFound
	}
	if err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, s.bind(`select output from server_operation_output_chunks where operation_id=? and action_id=? order by sequence`), operationID, actionID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var output string
		if err = rows.Scan(&output); err != nil {
			return err
		}
		if _, err = io.WriteString(out, output); err != nil {
			return err
		}
	}
	return rows.Err()
}
