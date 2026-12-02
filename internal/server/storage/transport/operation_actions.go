package transport

import (
	"context"
	"database/sql"
	"errors"

	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

// Actions belong to the existing operation journal and share its retention and
// notification path. Commands and output have already passed the execution filter.
func (s *Store) RecordAction(ctx context.Context, messageID util.UUID, action provisioning.Action) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var operationID util.UUID
	err = s.queryRowTx(ctx, tx, s.bind(`select id from server_operations where current_message_id=? or (id=? and current_step='install.bootstrap')`), messageID, messageID).Scan(&operationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} // Non-journal background jobs.
	if err != nil {
		return err
	}
	_, err = s.execTx(ctx, tx, s.bind(`insert into server_operation_actions(id,operation_id,name,step,executor,state,started_at_ms,finished_at_ms,exit_code,host,command,output,truncated,kind,http_status) values(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
on conflict(id) do update set name=excluded.name,command=excluded.command,host=excluded.host,state=excluded.state,finished_at_ms=excluded.finished_at_ms,exit_code=excluded.exit_code,output=excluded.output,truncated=excluded.truncated,http_status=excluded.http_status`), action.ID, operationID, diagnostics.Text(action.Name), diagnostics.Text(action.Step), diagnostics.Text(action.Executor), action.State, action.StartedAtMS, action.FinishedAtMS, action.ExitCode, diagnostics.Text(action.Host), diagnostics.Text(action.Command), diagnostics.Text(action.Output), boolAction(action.Truncated), action.Kind, action.HTTPStatus)
	if err != nil {
		return err
	}
	// Retain the latest 500 actions per operation, including interrupted attempts.
	_, err = s.execTx(ctx, tx, s.bind(`delete from server_operation_actions where id in (select id from server_operation_actions where operation_id=? order by started_at_ms desc,id desc limit 1000000 offset 500)`), operationID)
	if err != nil {
		return err
	}
	if err = s.operationChanged(ctx, tx, operationID); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func (s *Store) operationActions(ctx context.Context, tx *sql.Tx, id util.UUID) ([]provisioning.Action, error) {
	rows, err := s.queryTx(ctx, tx, s.bind(`select id,name,step,executor,state,started_at_ms,finished_at_ms,exit_code,host,command,output,truncated,kind,http_status from server_operation_actions where operation_id=? order by started_at_ms,id`), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var actions []provisioning.Action
	for rows.Next() {
		var a provisioning.Action
		var truncated int
		if err := rows.Scan(&a.ID, &a.Name, &a.Step, &a.Executor, &a.State, &a.StartedAtMS, &a.FinishedAtMS, &a.ExitCode, &a.Host, &a.Command, &a.Output, &truncated, &a.Kind, &a.HTTPStatus); err != nil {
			return nil, err
		}
		a.Truncated = truncated != 0
		actions = append(actions, a)
	}
	return actions, rows.Err()
}

func boolAction(value bool) int {
	if value {
		return 1
	}
	return 0
}
