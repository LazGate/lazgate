package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"laz/internal/common/diagnostics"
	"laz/internal/common/persistence"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/storageerrors"
	"maps"
	"strings"
	"time"

	workqueue "laz/internal/server/agent/operations"
)

const operationColumns = "id, node_id, node_name, kind, initiator, state, current_step, started_at_ms, coalesce(finished_at_ms, 0),release_version"

func (s *Store) ReserveBootstrap(ctx context.Context, op workqueue.Operation, lockKey string) error {
	if s.box == nil {
		return errors.New("install operations require transport encryption")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := s.execTx(ctx, tx, s.bind(`insert into server_operations
(id,node_id,node_name,kind,initiator,state,current_step,current_message_id,lock_key,started_at_ms)
values(?,?,?,?,?,'running','install.bootstrap',?,?,?) on conflict(lock_key) do nothing`),
		op.ID, op.ID, op.NodeName, op.Kind, op.Initiator, util.New(), lockKey, nowMS())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return workqueue.ErrOperationBusy
	}
	if err != nil {
		return err
	}
	if op.AdmissionConfiguration != nil {
		attempt := util.New()
		if _, err = s.execTx(ctx, tx, s.bind("insert into server_operation_attempts(id,operation_id,number,initiator,started_at_ms,step) values(?,?,1,?,?,'install.bootstrap')"), attempt, op.ID, op.Initiator, nowMS()); err != nil {
			return err
		}
		if err = op.AdmissionConfiguration.ResolveReferences(ctx, s.configurationStore); err != nil {
			return err
		}
		raw, e := json.Marshal(op.AdmissionConfiguration)
		if e != nil {
			return e
		}
		if _, err = s.execTx(ctx, tx, s.bind("insert into server_operation_configurations(attempt_id,version,configuration,outcome) values(?,1,?,'running')"), attempt, string(raw)); err != nil {
			return err
		}
	}
	if err := s.operationChanged(ctx, tx, op.ID); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func (s *Store) FinishBootstrap(ctx context.Context, id, nodeID util.UUID, reason string, next *queue.Message) error {
	reason = diagnostics.Text(reason)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var bootstrapID util.UUID
	if err := s.queryRowTx(ctx, tx, s.bind("select current_message_id from server_operations where id=? and current_step='install.bootstrap'"), id).Scan(&bootstrapID); err != nil {
		return err
	}
	state := "applied"
	if next == nil {
		state = "failed"
	}
	now := nowMS()
	if _, err := s.execTx(ctx, tx, s.bind(`insert into server_operation_results(message_id,operation_id,step,state,reason,completed_at_ms)
values(?,?,'install.bootstrap',?,?,?)`), bootstrapID, id, state, reason, now); err != nil {
		return err
	}
	if next == nil {
		_, err = s.execTx(ctx, tx, s.bind("update server_operations set state='failed',finished_at_ms=?,lock_key=null where id=?"), now, id)
	} else {
		if err = s.reserveOperationNodes(ctx, tx, workqueue.Operation{ID: id, NodeID: nodeID}); err != nil {
			return err
		}
		if err = s.enqueueOutboxTx(ctx, tx, *next); err != nil {
			return err
		}
		_, err = s.execTx(ctx, tx, s.bind("update server_operations set node_id=?,current_step=?,current_message_id=? where id=?"), nodeID, next.Type, next.ID, id)
	}
	if err != nil {
		return err
	}
	if err := s.operationChanged(ctx, tx, id); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func (s *Store) StartOperation(ctx context.Context, op workqueue.Operation, lockKey string, first queue.Message) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = s.startOperationTx(ctx, tx, op, lockKey, first); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func (s *Store) startOperationTx(ctx context.Context, tx *sql.Tx, op workqueue.Operation, lockKey string, first queue.Message) error {
	return s.insertOperationTx(ctx, tx, op, lockKey, first, true)
}
func (s *Store) insertOperationTx(ctx context.Context, tx *sql.Tx, op workqueue.Operation, lockKey string, first queue.Message, reserveNodes bool) error {
	var draft string
	if first.Type == workqueue.SettingsCheck || first.Type == workqueue.SettingsApply || first.Type == workqueue.SettingsNetwork || first.Type == workqueue.CascadePrepare || first.Type == workqueue.CascadeReinstallPrepare {
		if s.box == nil {
			return errors.New("settings operations require transport encryption")
		}
		sealed, err := s.seal(first.Payload)
		if err != nil {
			return err
		}
		draft = string(sealed)
	}
	result, err := s.execTx(ctx, tx, s.bind(`insert into server_operations
(id,node_id,node_name,kind,initiator,state,current_step,current_message_id,lock_key,draft,started_at_ms,release_version)
values(?,?,?,?,?,'running',?,?,?,?,?,?) on conflict(lock_key) do nothing`),
		op.ID, op.NodeID, op.NodeName, op.Kind, op.Initiator, first.Type, first.ID, lockKey, draft, nowMS(), op.ReleaseVersion)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return workqueue.ErrOperationBusy
	}
	if reserveNodes {
		if err := s.reserveOperationNodes(ctx, tx, op); err != nil {
			return err
		}
	}
	for _, node := range op.LockNodeIDs {
		if node.IsZero() {
			continue
		}
		if _, err := s.execTx(ctx, tx, s.bind("insert into server_operation_related_nodes(operation_id,node_id) values(?,?) on conflict do nothing"), op.ID, node); err != nil {
			return err
		}
	}
	// A previous cleanup may already have removed the SSH account. Only
	// reuse a confirmed receipt for this exact node and agent installation.
	if op.Kind == "vpn.cleanup" && first.Type == "hysteria.uninstall.cleanup" {
		var p struct {
			Removal json.RawMessage `json:"removal"`
			State   struct {
				InstallationID util.UUID `json:"installation_id"`
			} `json:"state"`
		}
		if err := json.Unmarshal(first.Payload, &p); err != nil {
			return err
		}
		if len(p.Removal) > 0 && !p.State.InstallationID.IsZero() {
			if _, err := s.execTx(ctx, tx, s.bind(`insert into server_operation_cleanup_receipts(operation_id,installation_id,observed_at_ms)
    select ?,r.installation_id,r.observed_at_ms from server_operation_cleanup_receipts r join server_operations o on r.operation_id=o.id
    where o.node_id=? and o.kind='vpn.cleanup' and o.state='done' and r.installation_id=? order by r.observed_at_ms desc limit 1`), op.ID, op.NodeID, p.State.InstallationID); err != nil {
				return err
			}
		}
	}
	if err := s.saveContinuationCheckpoint(ctx, tx, op.ID, first); err != nil {
		return err
	}
	if err := s.recordConfiguration(ctx, tx, op.ID, first); err != nil {
		return err
	}
	if err := s.checkpointInstallation(ctx, tx, op.ID, first); err != nil {
		return err
	}
	if err := s.enqueueOutboxTx(ctx, tx, first); err != nil {
		return err
	}
	if err := s.operationChanged(ctx, tx, op.ID); err != nil {
		return err
	}
	return nil
}

func (s *Store) OperationDraft(ctx context.Context, id util.UUID) (workqueue.SettingsUpdate, error) {
	var raw string
	var draft workqueue.SettingsUpdate
	err := s.queryRow(ctx, s.bind("select draft from server_operations where id=? and (state='restored' or (state in ('failed','expired','cancelled') and current_step like 'settings.%')) and draft<>''"), id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return draft, storageerrors.ErrNotFound
	}
	if err != nil {
		return draft, err
	}
	plain, err := s.box.Decrypt([]byte(raw))
	if err != nil {
		return draft, err
	}
	return draft, json.Unmarshal(plain, &draft)
}

func (s *Store) RetryRollback(ctx context.Context, id util.UUID) error {
	return s.RetryRollbackAs(ctx, id, util.UUID{})
}
func (s *Store) RetryRollbackAs(ctx context.Context, id, initiator util.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw, step string
	err = s.queryRowTx(ctx, tx, s.bind("select draft,current_step from server_operations where id=? and state='restore_failed' and lock_key is not null"), id).Scan(&raw, &step)
	if errors.Is(err, sql.ErrNoRows) {
		return storageerrors.ErrConflict
	}
	if err != nil {
		return err
	}
	plain, err := s.box.Decrypt([]byte(raw))
	if err != nil {
		return err
	}
	message, err := restorationMessage(step, plain, time.Now())
	if err != nil {
		return err
	}
	message.ID = util.New()
	result, err := s.execTx(ctx, tx, s.bind("update server_operations set state='restoring',finished_at_ms=null,current_message_id=? where id=? and state='restore_failed'"), message.ID, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return storageerrors.ErrConflict
	}
	var previous util.UUID
	if err = s.queryRowTx(ctx, tx, s.bind("select attempt_id from server_operation_checkpoints where operation_id=?"), id).Scan(&previous); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if initiator.IsZero() {
		if err = s.queryRowTx(ctx, tx, s.bind("select initiator from server_operations where id=?"), id).Scan(&initiator); err != nil {
			return err
		}
	}
	if err = s.startNextAttempt(ctx, tx, id, previous, util.New(), initiator, message); err != nil {
		return err
	}
	if err := s.enqueueOutboxTx(ctx, tx, message); err != nil {
		return err
	}
	if err := s.operationChanged(ctx, tx, id); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func scanOperation(row interface{ Scan(...any) error }) (workqueue.Operation, error) {
	var op workqueue.Operation
	err := row.Scan(&op.ID, &op.NodeID, &op.NodeName, &op.Kind, &op.Initiator, &op.State, &op.CurrentStep, &op.StartedAtMS, &op.FinishedAtMS, &op.ReleaseVersion)
	if errors.Is(err, sql.ErrNoRows) {
		err = storageerrors.ErrNotFound
	}
	return op, err
}

func (s *Store) ActiveOperation(ctx context.Context, nodeID util.UUID) (workqueue.Operation, error) {
	return scanOperation(s.queryRow(ctx, s.bind("select "+operationColumns+" from server_operations where (node_id=? or id in (select operation_id from server_operation_resources where node_id=?)) and lock_key is not null and kind<>'agent.settings'"), nodeID, nodeID))
}

func (s *Store) ListOperations(ctx context.Context, nodeID util.UUID) ([]workqueue.Operation, error) {
	query := "select " + operationColumns + " from server_operations"
	var args []any
	if !nodeID.IsZero() {
		query += " where (node_id=? or id in (select operation_id from server_operation_related_nodes where node_id=?))"
		args = append(args, nodeID, nodeID)
	}
	query += " order by case when lock_key is null then 1 else 0 end, started_at_ms desc,id desc"
	return s.listOperations(ctx, query, args...)
}

func (s *Store) ListReleaseOperations(ctx context.Context) ([]workqueue.Operation, error) {
	// All unfinished releases plus the recent history, independent of other jobs.
	return s.listOperations(ctx, "select "+operationColumns+" from server_operations where kind in ('release.vps','release.lazgate') order by started_at_ms desc,id desc")
}

func (s *Store) listOperations(ctx context.Context, query string, args ...any) ([]workqueue.Operation, error) {
	rows, err := s.query(ctx, s.bind(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ops := []workqueue.Operation{}
	for rows.Next() {
		op, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, rows.Err()
}

func (s *Store) ListActiveOperations(ctx context.Context) ([]workqueue.Operation, error) {
	rows, err := s.query(ctx, `select `+operationColumns+` from server_operations where finished_at_ms is null or finished_at_ms=0 or lock_key is not null order by started_at_ms desc,id desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []workqueue.Operation{}
	for rows.Next() {
		op, err := scanOperation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		related, err := s.query(ctx, s.bind("select node_id from server_operation_related_nodes where operation_id=?"), out[i].ID)
		if err != nil {
			return nil, err
		}
		for related.Next() {
			var node util.UUID
			if err := related.Scan(&node); err != nil {
				related.Close()
				return nil, err
			}
			out[i].RelatedNodeIDs = append(out[i].RelatedNodeIDs, node)
		}
		err = related.Err()
		related.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) GetOperation(ctx context.Context, id util.UUID) (workqueue.Operation, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return workqueue.Operation{}, err
	}
	defer tx.Rollback()
	op, err := scanOperation(s.queryRowTx(ctx, tx, s.bind("select "+operationColumns+" from server_operations where id=?"), id))
	if err != nil {
		return op, err
	}
	if strings.HasSuffix(op.Kind, ".install") || strings.HasSuffix(op.Kind, ".reinstall") && op.Kind != "cascade.reinstall" {
		var raw string
		if err = s.queryRowTx(ctx, tx, s.bind("select draft from server_operations where id=?"), id).Scan(&raw); err != nil {
			return op, err
		}
		if raw != "" {
			plain, e := s.box.Decrypt([]byte(raw))
			if e != nil {
				return op, e
			}
			var checkpoint installationCheckpoint
			if e = json.Unmarshal(plain, &checkpoint); e != nil {
				return op, e
			}
			op.CleanupOperationID = checkpoint.CleanupOperationID
		}
	}
	if op.Kind == "cascade.update" || strings.HasSuffix(op.Kind, ".update") {
		var raw string
		if err = s.queryRowTx(ctx, tx, s.bind("select draft from server_operations where id=?"), id).Scan(&raw); err != nil {
			return op, err
		}
		if raw != "" {
			plain, e := s.box.Decrypt([]byte(raw))
			if e != nil {
				return op, e
			}
			if op.Kind == "cascade.update" {
				var p workqueue.CascadeUpdate
				if e = json.Unmarshal(plain, &p); e != nil {
					return op, e
				}
				op.PlannedSteps = p.PlannedSteps()
			} else {
				var p workqueue.SettingsUpdate
				if e = json.Unmarshal(plain, &p); e != nil {
					return op, e
				}
				op.PlannedSteps = p.PlannedSteps()
			}
		}
	}
	rows, err := s.queryTx(ctx, tx, s.bind(`select r.step,r.state,r.reason,r.completed_at_ms,am.attempt_id from server_operation_results r left join server_operation_attempt_messages am on am.message_id=r.message_id where r.operation_id=? order by r.completed_at_ms,r.message_id`), id)
	if err != nil {
		return op, err
	}
	defer rows.Close()
	for rows.Next() {
		var step workqueue.OperationStep
		if err := rows.Scan(&step.Type, &step.State, &step.Reason, &step.CompletedAtMS, &step.AttemptID); err != nil {
			return op, err
		}
		step.Reason = diagnostics.Text(step.Reason)
		op.Steps = append(op.Steps, step)
	}
	if err := rows.Err(); err != nil {
		return op, err
	}
	if err := rows.Close(); err != nil {
		return op, err
	}
	var cancelled int
	if err = s.queryRowTx(ctx, tx, s.bind("select cancel_requested from server_operations where id=?"), id).Scan(&cancelled); err != nil {
		return op, err
	}
	op.CancelRequested = cancelled != 0
	if err = s.queryRowTx(ctx, tx, s.bind("select wait_reason,retry_at_ms from server_operations where id=?"), id).Scan(&op.WaitReason, &op.RetryAtMS); err != nil {
		return op, err
	}
	op.WaitReason = diagnostics.Text(op.WaitReason)

	var snapshot string
	if err = s.queryRowTx(ctx, tx, s.bind("select snapshot from server_operations where id=?"), id).Scan(&snapshot); err != nil {
		return op, err
	}
	if err = json.Unmarshal([]byte(snapshot), &op.Snapshot); err != nil {
		return op, err
	}
	op.Actions, err = s.operationActions(ctx, tx, id)
	if err != nil {
		return op, err
	}
	op.Continuation = s.continuationCapability(ctx, tx, op)
	op.Reinstallation = s.reinstallationCapability(ctx, tx, op)
	attempts, e := s.queryTx(ctx, tx, s.bind("select a.id,a.number,a.initiator,a.started_at_ms,a.step,coalesce(c.effective,c.configuration,''),coalesce(c.outcome,''),coalesce(c.confirmed,''),c.source_operation_id from server_operation_attempts a left join server_operation_configurations c on c.attempt_id=a.id where a.operation_id=? order by a.number"), id)
	if e != nil {
		return op, e
	}
	facts := map[string]json.RawMessage{}
	sources := map[string]int{}
	for attempts.Next() {
		var attempt workqueue.OperationAttempt
		var raw, confirmed string
		if e = attempts.Scan(&attempt.ID, &attempt.Number, &attempt.Initiator, &attempt.StartedAtMS, &attempt.Step, &raw, &attempt.Outcome, &confirmed, &attempt.SourceOperationID); e != nil {
			attempts.Close()
			return op, e
		}
		if raw != "" {
			if e = json.Unmarshal([]byte(raw), &attempt.Configuration); e != nil {
				attempts.Close()
				return op, e
			}
			if confirmed != "" && confirmed != "{}" {
				var delta map[string]json.RawMessage
				if e = json.Unmarshal([]byte(confirmed), &delta); e != nil {
					attempts.Close()
					return op, e
				}
				for key, value := range delta {
					facts[key] = value
					sources[key] = attempt.Number
				}
			}
			if len(facts) > 0 {
				attempt.Confirmed, e = json.Marshal(facts)
				if e != nil {
					attempts.Close()
					return op, e
				}
				attempt.ConfirmedBy = maps.Clone(sources)
			}
		}
		op.Attempts = append(op.Attempts, attempt)
		op.AttemptID = attempt.ID
	}
	e = attempts.Err()
	attempts.Close()
	if e != nil {
		return op, e
	}

	if strings.HasSuffix(op.Kind, ".install") {
		seen := map[string]bool{}
		for _, step := range op.Steps {
			if !seen[step.Type] {
				op.PlannedSteps = append(op.PlannedSteps, step.Type)
				seen[step.Type] = true
			}
		}
		if !seen[op.CurrentStep] {
			op.PlannedSteps = append(op.PlannedSteps, op.CurrentStep)
		}
	}
	return op, err
}

func (s *Store) finishOperationStep(ctx context.Context, tx *sql.Tx, msg queue.Message, result workqueue.Result) error {
	var id util.UUID
	err := s.queryRowTx(ctx, tx, s.bind("select id from server_operations where current_message_id=? and lock_key is not null"), msg.ID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(msg.Payload) > 0 {
		if err := s.saveContinuationCheckpoint(ctx, tx, id, msg); err != nil {
			return err
		}
	}
	if err := s.checkpointInstallation(ctx, tx, id, msg); err != nil {
		return err
	}
	if err := s.mergeConfigurationEvidence(ctx, tx, msg.ID, result.ConfigurationEvidence); err != nil {
		return err
	}
	if !result.RetryAt.IsZero() {
		if _, err := s.execTx(ctx, tx, s.bind("update server_operations set state='waiting',wait_reason=?,retry_at_ms=? where id=?"), diagnostics.Text(result.PublicReason), result.RetryAt.UnixMilli(), id); err != nil {
			return err
		}
		return s.operationChanged(ctx, tx, id)
	}
	if _, err := s.execTx(ctx, tx, s.bind("update server_operations set wait_reason='',retry_at_ms=0 where id=?"), id); err != nil {
		return err
	}
	state := string(result.Status)
	if state == "" {
		state = string(queue.StatusApplied)
	}
	now := nowMS()
	if _, err := s.execTx(ctx, tx, s.bind(`insert into server_operation_results(message_id,operation_id,step,state,reason,completed_at_ms) values(?,?,?,?,?,?)`),
		msg.ID, id, msg.Type, state, result.PublicReason, now); err != nil {
		return err
	}
	if len(result.Next) == 1 {
		next := result.Next[0]
		if s.box == nil {
			if _, err = s.execTx(ctx, tx, s.bind(`insert into server_operation_attempt_messages(message_id,attempt_id) select ?,attempt_id from server_operation_attempt_messages where message_id=? on conflict do nothing`), next.ID, msg.ID); err != nil {
				return err
			}
		}
		if err := s.saveContinuationCheckpoint(ctx, tx, id, next); err != nil {
			return err
		}
		if err := s.checkpointInstallation(ctx, tx, id, next); err != nil {
			return err
		}
		if strings.HasPrefix(msg.Type, "settings.") || strings.HasPrefix(msg.Type, "cascade.") {
			sealed, err := s.seal(next.Payload)
			if err != nil {
				return err
			}
			if _, err = s.execTx(ctx, tx, s.bind("update server_operations set draft=? where id=?"), string(sealed), id); err != nil {
				return err
			}
		}
		state := "running"
		if next.Type == workqueue.SettingsRollback || next.Type == workqueue.CascadeRollback {
			state = "restoring"
		}
		_, err := s.execTx(ctx, tx, s.bind("update server_operations set current_step=?,current_message_id=?,state=? where id=?"), next.Type, next.ID, state, id)
		return err
	}
	if len(result.Next) > 1 {
		return errors.New("server operation must have a single next step")
	}
	final := "done"
	if result.Status == queue.StatusFailed || result.Status == queue.StatusExpired {
		final = "failed"
	}
	if result.OperationState != "" {
		final = result.OperationState
	}
	if result.KeepOperationLock {
		_, err := s.execTx(ctx, tx, s.bind("update server_operations set state=?,finished_at_ms=? where id=?"), final, now, id)
		return err
	}
	var child util.UUID
	var hostLock string
	if final == "done" && (msg.Type == workqueue.FinishOperationMarker || strings.HasPrefix(msg.Type, "release.")) {
		err = s.queryRowTx(ctx, tx, s.bind(`select child.id, panel.lock_key from server_operations panel
            join server_operations child on child.lock_key=?
            where panel.id=? and panel.kind='release.lazgate' and child.kind='release.vps'`),
			"release-after-panel:"+id.String(), id).Scan(&child, &hostLock)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	_, err = s.execTx(ctx, tx, s.bind("update server_operations set state=?,finished_at_ms=?,lock_key=null where id=?"), final, now, id)
	if err != nil {
		return err
	}
	if !child.IsZero() {
		// Transfer both reservations before the panel completion becomes visible.
		if _, err = s.execTx(ctx, tx, s.bind("update server_operations set lock_key=? where id=?"), hostLock, child); err != nil {
			return err
		}
		if _, err = s.execTx(ctx, tx, s.bind(`update server_operation_resources set operation_id=? where operation_id=? and node_id in
            (select node_id from server_operation_related_nodes where operation_id=? union select node_id from server_operations where id=?)`), child, id, child, child); err != nil {
			return err
		}
		if _, err = s.execTx(ctx, tx, s.bind("update server_operation_checkpoints set lock_key=? where operation_id=?"), hostLock, child); err != nil {
			return err
		}
	}
	if final == "done" {
		return s.releaseCleanedUpdateReservations(ctx, tx, id)
	}
	return nil
}

func (s *Store) CleanupOperations(ctx context.Context, ttl time.Duration) error {
	return s.cleanupOperationsAt(ctx, ttl, time.Now())
}
func (s *Store) cleanupOperationsAt(ctx context.Context, ttl time.Duration, at time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := at.UnixMilli()
	expiredFilter, expiredArgs := workqueue.ExpirationPolicy().FilterSQL("m", time.UnixMilli(now), true)
	if err := s.expireSettingsSteps(ctx, tx, now); err != nil {
		return err
	}
	if _, err := s.execTx(ctx, tx, s.bind(`insert into server_operation_results(message_id,operation_id,step,state,reason,completed_at_ms)
select current_message_id,id,current_step,'expired','Подготовка SSH прервана до передачи установки в очередь',?
from server_operations where lock_key is not null and current_step='install.bootstrap' and started_at_ms<?
on conflict(message_id) do nothing`), now, now-(10*time.Minute).Milliseconds()); err != nil {
		return err
	}
	if _, err := s.execTx(ctx, tx, s.bind(`insert into server_operation_results(message_id,operation_id,step,state,reason,completed_at_ms)
select o.current_message_id,o.id,o.current_step,'expired','Истекло время ожидания операции',?
from server_operations o join transport_outbox_messages m on m.id=o.current_message_id and m.actor_id=?
where o.lock_key is not null and o.kind not like '%.update' and `+expiredFilter+`
and m.status in ('pending','in_flight','expired')
on conflict(message_id) do nothing`), append([]any{now, queue.ServerActorID}, expiredArgs...)...); err != nil {
		return err
	}
	rows, err := s.queryTx(ctx, tx, `select id from server_operations where lock_key is not null and kind not like '%.update' and state in ('running','waiting') and current_message_id in (select message_id from server_operation_results where state='expired')`)
	if err != nil {
		return err
	}
	var expired []util.UUID
	for rows.Next() {
		var id util.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		expired = append(expired, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if _, err := s.execTx(ctx, tx, s.bind(`update server_operations set state='failed',finished_at_ms=?,lock_key=case when kind like '%.install' or kind like '%.reinstall' or kind like 'release.%' then lock_key else null end
where lock_key is not null and kind not like '%.update' and state in ('running','waiting') and current_message_id in
(select message_id from server_operation_results where state='expired')`), now); err != nil {
		return err
	}
	for _, id := range expired {
		if err := s.operationChanged(ctx, tx, id); err != nil {
			return err
		}
	}
	if ttl <= 0 {
		return s.commitOutbox(tx)
	}
	cutoff := now - ttl.Milliseconds()
	const finished = "finished_at_ms>0 and finished_at_ms<=? and state in ('done','restored','failed','restore_failed','expired','cancelled')"
	const expiredOperations = "select id from server_operations where lock_key is null and " + finished
	// Serialize expiry against continuation before touching any child rows.
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set state=state where "+finished), cutoff); err != nil {
		return err
	}
	const outputRetention = 30 * 24 * time.Hour
	if ttl > outputRetention {
		const terminal = "select id from server_operations where lock_key is null and " + finished
		for _, q := range []string{"delete from server_operation_output_chunks where operation_id in (" + terminal + ")", "update server_operation_actions set full_output=0,output='',command='',truncated=0 where (full_output<>0 or output<>'' or command<>'') and operation_id in (" + terminal + ")"} {
			if _, err = s.execTx(ctx, tx, s.bind(q), now-outputRetention.Milliseconds()); err != nil {
				return err
			}
		}
	}
	// SQLite queue connections can have foreign key enforcement disabled.
	// Delete children in dependency order on both supported backends.
	for _, q := range []string{
		"delete from server_operation_configurations where attempt_id in (select id from server_operation_attempts where operation_id in (select id from server_operations where " + finished + "))",
		"delete from server_operation_attempt_messages where attempt_id in (select id from server_operation_attempts where operation_id in (" + expiredOperations + "))",
	} {
		if _, err = s.execTx(ctx, tx, s.bind(q), cutoff); err != nil {
			return err
		}
	}
	for _, table := range []string{"output_chunks", "actions", "journal_cursors", "results", "checkpoints", "attempts", "related_nodes", "resources", "cleanup_receipts"} {
		if _, err = s.execTx(ctx, tx, s.bind("delete from server_operation_"+table+" where operation_id in ("+expiredOperations+")"), cutoff); err != nil {
			return err
		}
	}
	deleted, err := s.execTx(ctx, tx, s.bind("delete from server_operations where id in ("+expiredOperations+")"), cutoff)
	if err != nil {
		return err
	}
	n, err := deleted.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 {
		if err := s.operationChanged(ctx, tx, util.UUID{}); err != nil {
			return err
		}
	}
	return s.commitOutbox(tx)
}

func (s *Store) expireSettingsSteps(ctx context.Context, tx *sql.Tx, now int64) error {
	expiredFilter, expiredArgs := workqueue.ExpirationPolicy().FilterSQL("m", time.UnixMilli(now), true)
	query := `select o.id,o.current_message_id,o.current_step,o.draft from server_operations o
join transport_outbox_messages m on m.actor_id=? and m.id=o.current_message_id
where o.lock_key is not null and o.kind like '%.update' and o.state not in ('restore_failed','failed','expired')
and ` + expiredFilter + ` and m.status in ('pending','in_flight','expired')`
	if s.dialect == persistence.DialectPostgres {
		query += " for update of m,o"
	}
	rows, err := s.queryTx(ctx, tx, s.bind(query), append([]any{queue.ServerActorID}, expiredArgs...)...)
	if err != nil {
		return err
	}
	type expiredStep struct {
		id, message util.UUID
		step, draft string
	}
	var steps []expiredStep
	for rows.Next() {
		var v expiredStep
		if err := rows.Scan(&v.id, &v.message, &v.step, &v.draft); err != nil {
			rows.Close()
			return err
		}
		steps = append(steps, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, v := range steps {
		result := workqueue.Result{Status: queue.StatusExpired, PublicReason: "Истекло время ожидания шага; запускается откат"}
		if v.step == workqueue.SettingsDNS || v.step == workqueue.SettingsDNSWait || v.step == workqueue.SettingsCleanup {
			result.PublicReason = "DDNS: время этапа истекло; выполненные изменения сохранены. Продолжите этап DNS"
			result.KeepOperationLock = true
		} else if v.step == workqueue.SettingsCheck {
			result.PublicReason = "Истекло время ожидания проверки. Настройки не изменены"
		} else if v.step == workqueue.SettingsRollback || v.step == workqueue.CascadeRollback || v.step == workqueue.CascadeCleanup || v.step == workqueue.SettingsCascadeCleanup {
			result.PublicReason = "Откат не подтверждён до истечения времени ожидания"
			result.OperationState = "restore_failed"
			result.KeepOperationLock = true
			if v.step == workqueue.CascadeCleanup || v.step == workqueue.SettingsCascadeCleanup {
				result.PublicReason = "Завершение операции не подтверждено. Повторите завершение; новые настройки уже применены"
			}
		} else {
			raw, err := s.box.Decrypt([]byte(v.draft))
			if err != nil {
				return err
			}
			next, err := restorationMessage(v.step, raw, time.UnixMilli(now))
			if err != nil {
				return err
			}
			if err := s.enqueueOutboxTx(ctx, tx, next); err != nil {
				return err
			}
			result.Next = []queue.Message{next}
		}
		if _, err := s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set status='expired',terminal_at_ms=coalesce(terminal_at_ms,?),error=? where actor_id=? and id=?`), now, result.PublicReason, queue.ServerActorID, v.message); err != nil {
			return err
		}
		if err := s.finishOperationStep(ctx, tx, queue.Message{ID: v.message, ActorID: queue.ServerActorID, Type: v.step}, result); err != nil {
			return err
		}
		if err := s.operationChanged(ctx, tx, v.id); err != nil {
			return err
		}
	}
	return nil
}
