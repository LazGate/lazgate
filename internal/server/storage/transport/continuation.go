package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"laz/internal/common/digest"
	"strings"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
)

func (s *Store) saveContinuationCheckpoint(ctx context.Context, tx *sql.Tx, id util.UUID, m queue.Message) error {
	if s.box == nil {
		return nil
	}
	var lock string
	var initiator util.UUID
	if err := s.queryRowTx(ctx, tx, s.bind("select coalesce(lock_key,''),initiator from server_operations where id=?"), id).Scan(&lock, &initiator); err != nil {
		return err
	}
	if lock == "" {
		return nil
	}
	var attempt util.UUID
	err := s.queryRowTx(ctx, tx, s.bind("select attempt_id from server_operation_checkpoints where operation_id=?"), id).Scan(&attempt)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.queryRowTx(ctx, tx, s.bind("select id from server_operation_attempts where operation_id=? and number=1"), id).Scan(&attempt)
		if errors.Is(err, sql.ErrNoRows) {
			attempt = util.New()
			if _, err = s.execTx(ctx, tx, s.bind("insert into server_operation_attempts(id,operation_id,number,initiator,started_at_ms,step) values(?,?,1,?,?,?)"), attempt, id, initiator, nowMS(), m.Type); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	sealed, err := s.seal(raw)
	if err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind(`insert into server_operation_checkpoints(operation_id,version,payload,lock_key,attempt_id,marker_initial_message_id,marker_claim_started) values(?,1,?,?,?,?,0)
 on conflict(operation_id) do update set payload=excluded.payload,lock_key=excluded.lock_key`), id, string(sealed), lock, attempt, m.ID); err != nil {
		return err
	}
	_, err = s.execTx(ctx, tx, s.bind("insert into server_operation_attempt_messages(message_id,attempt_id) values(?,?) on conflict do nothing"), m.ID, attempt)
	return err
}

func (s *Store) continuationCheckpoint(ctx context.Context, tx *sql.Tx, op operations.Operation) (queue.Message, string, error) {
	var raw, lock string
	var version int
	err := s.queryRowTx(ctx, tx, s.bind("select version,payload,lock_key from server_operation_checkpoints where operation_id=?"), op.ID).Scan(&version, &raw, &lock)
	if errors.Is(err, sql.ErrNoRows) {
		return queue.Message{}, "", errors.New("Старый checkpoint не содержит сохранённого сообщения и попытки; безопасное продолжение недоступно")
	}

	if err != nil {
		return queue.Message{}, "", err
	}
	if version == -1 {
		return queue.Message{}, "", errors.New("installation cleanup was requested; checkpoint cannot be resumed")
	}
	if version != 1 {
		return queue.Message{}, "", errors.New("This panel does not support the saved checkpoint version")
	}
	plain, err := s.box.Decrypt([]byte(raw))
	if err != nil {
		return queue.Message{}, "", err
	}
	var m queue.Message
	err = json.Unmarshal(plain, &m)
	return m, lock, err
}

func (s *Store) continuationCapability(ctx context.Context, tx *sql.Tx, op operations.Operation) operations.ContinuationCapability {
	deny := func(reason string) operations.ContinuationCapability {
		return operations.ContinuationCapability{Reason: reason}
	}
	if op.State != "failed" && op.State != "expired" && op.State != "cancelled" {
		return deny("Операция не остановлена или уже завершена")
	}
	if !op.CleanupOperationID.IsZero() {
		return deny("Запрошена очистка; прежняя установка больше не может продолжаться")
	}
	if reason := operations.ContinuationReason(op.Kind, op.CurrentStep); reason != "" {
		return deny(reason)
	}
	m, lock, err := s.continuationCheckpoint(ctx, tx, op)
	if err != nil {
		return deny(err.Error())
	}
	if lock == "" || m.Type != op.CurrentStep {
		return deny("Checkpoint не соответствует текущему этапу")
	}
	if _, err = operations.PrepareContinuation(op.Kind, m, util.New(), time.Now()); err != nil {
		return deny(err.Error())
	}
	return operations.ContinuationCapability{Available: true}
}

// ContinueOperation serializes with completion and admission. Expected attempt
// makes a delayed HTTP retry unable to resume a later failure accidentally.
func (s *Store) ContinueOperation(ctx context.Context, id, initiator, expected util.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = s.execTx(ctx, tx, s.bind("update transport_outbox_messages set status=status where actor_id=? and id=(select current_message_id from server_operations where id=?)"), queue.ServerActorID, id); err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set state=state where id=?"), id); err != nil {
		return err
	}
	op, err := scanOperation(s.queryRowTx(ctx, tx, s.bind("select "+operationColumns+" from server_operations where id=?"), id))
	if err != nil {
		return err
	}
	cap := s.continuationCapability(ctx, tx, op)
	if !cap.Available {
		return errors.New(cap.Reason)
	}
	var current util.UUID
	err = s.queryRowTx(ctx, tx, s.bind("select attempt_id from server_operation_checkpoints where operation_id=?"), id).Scan(&current)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if expected != current {
		return errors.New("Попытка уже изменена; обновите журнал")
	}
	m, lock, err := s.continuationCheckpoint(ctx, tx, op)
	if err != nil {
		return err
	}
	// Do not steal a worker that may still be inside a mutating action.
	var inflight int
	if err = s.queryRowTx(ctx, tx, s.bind("select count(*) from transport_outbox_messages where actor_id=? and id=(select current_message_id from server_operations where id=?) and status='in_flight' and available_at_ms>?"), queue.ServerActorID, id, nowMS()).Scan(&inflight); err != nil {
		return err
	}
	if inflight > 0 {
		return errors.New("Исполнитель ещё работает; дождитесь результата")
	}
	if initiator.IsZero() {
		initiator = op.Initiator
	}
	attempt := util.New()
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set lock_key=? where id=?"), lock, id); err != nil {
		return operations.ErrOperationBusy
	}
	// Preserve all participants, not only the primary node.
	rows, err := s.queryTx(ctx, tx, s.bind("select node_id from server_operation_related_nodes where operation_id=?"), id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var node util.UUID
		if err = rows.Scan(&node); err != nil {
			rows.Close()
			return err
		}
		op.LockNodeIDs = append(op.LockNodeIDs, node)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if err = s.reserveOperationNodes(ctx, tx, op); err != nil {
		return err
	}
	if current.IsZero() {
		if err = s.saveContinuationCheckpoint(ctx, tx, id, m); err != nil {
			return err
		}
	}
	m, err = operations.PrepareContinuation(op.Kind, m, attempt, time.Now())
	if err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set state='running',finished_at_ms=null,current_step=?,current_message_id=?,cancel_requested=0,wait_reason='',retry_at_ms=0 where id=?"), m.Type, m.ID, id); err != nil {
		return err
	}
	if err = s.checkpointInstallation(ctx, tx, id, m); err != nil {
		return err
	}
	if err = s.startNextAttempt(ctx, tx, id, current, attempt, initiator, m); err != nil {
		return err
	}
	if m.Type == operations.SettingsDNS || m.Type == operations.SettingsDNSWait || m.Type == operations.SettingsCleanup {
		sealed, e := s.seal(m.Payload)
		if e != nil {
			return e
		}
		if _, e = s.execTx(ctx, tx, s.bind("update server_operations set draft=? where id=?"), string(sealed), id); e != nil {
			return e
		}
	}
	if err = s.enqueueOutboxTx(ctx, tx, m); err != nil {
		return err
	}
	if err = s.operationChanged(ctx, tx, id); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func (s *Store) OperationMessageCurrent(ctx context.Context, m queue.Message) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	return s.operationMessageCurrent(ctx, tx, m)
}
func (s *Store) operationMessageCurrent(ctx context.Context, tx *sql.Tx, m queue.Message) (bool, error) {
	var id, current util.UUID
	var lock, kind string
	err := s.queryRowTx(ctx, tx, s.bind(`select o.id,o.current_message_id,coalesce(o.lock_key,''),o.kind from server_operations o
 where o.current_message_id=? or o.id in (select a.operation_id from server_operation_attempts a join server_operation_attempt_messages am on am.attempt_id=a.id where am.message_id=?)`), m.ID, m.ID).Scan(&id, &current, &lock, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	} // Background messages do not belong to a journal operation.
	if err != nil {
		return false, err
	}
	if current != m.ID || lock == "" {
		return false, nil
	}
	if kind == "agent.settings" || strings.HasSuffix(kind, ".restart") {
		return true, nil
	}

	return true, nil
}

// MarkerOperation supplies routing and delivery identity, not remote ownership.
func (s *Store) MarkerOperation(ctx context.Context, message util.UUID) (operations.MarkerOperation, error) {
	var out operations.MarkerOperation
	var initial util.UUID
	var claimStarted int
	var baselines string
	err := s.queryRow(ctx, s.bind(`select o.id,o.node_id,o.kind,c.marker_initial_message_id,c.marker_claim_started,c.marker_claim_baselines from server_operations o
 join server_operation_checkpoints c on c.operation_id=o.id where o.current_message_id=? and o.lock_key is not null`), message).Scan(&out.ID, &out.NodeID, &out.Kind, &initial, &claimStarted, &baselines)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Initial = initial == message
	if err = json.Unmarshal([]byte(baselines), &out.Baselines); err != nil {
		return out, err
	}
	out.RecoveringClaim = claimStarted == 1 && len(out.Baselines) > 0
	out.CanClaim = claimStarted == 0 || claimStarted == 1 && len(out.Baselines) > 0
	rows, err := s.query(ctx, s.bind("select node_id from server_operation_related_nodes where operation_id=?"), out.ID)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var node util.UUID
		if err = rows.Scan(&node); err != nil {
			return out, err
		}
		out.Nodes = append(out.Nodes, node)
	}
	return out, rows.Err()
}

// Record dispatch only after pinning the remote generation. An uncertain reply
// permits a compare-and-swap retry, never an unconditional new admission.
func (s *Store) StartMarkerClaim(ctx context.Context, message util.UUID) error {
	result, err := s.exec(ctx, s.bind(`update server_operation_checkpoints set marker_claim_started=1 where operation_id in (select id from server_operations where current_message_id=? and lock_key is not null)`), message)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("operation changed before marker claim")
	}
	return nil
}

func (s *Store) SaveMarkerBaseline(ctx context.Context, message util.UUID, host string, baseline digest.SHA256) error {
	if baseline.IsZero() {
		return errors.New("missing marker baseline")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize against supersession and other participants before read-modify-write.
	result, err := s.execTx(ctx, tx, s.bind(`update server_operations set state=state where current_message_id=? and lock_key is not null`), message)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return errors.New("operation changed before marker baseline")
	}
	var raw string
	if err = s.queryRowTx(ctx, tx, s.bind(`select marker_claim_baselines from server_operation_checkpoints where operation_id in (select id from server_operations where current_message_id=?)`), message).Scan(&raw); err != nil {
		return err
	}
	var values map[string]digest.SHA256
	if err = json.Unmarshal([]byte(raw), &values); err != nil {
		return err
	}
	if old, ok := values[host]; ok && old != baseline {
		return errors.New("marker baseline already pinned")
	}
	values[host] = baseline
	data, _ := json.Marshal(values)
	if _, err = s.execTx(ctx, tx, s.bind(`update server_operation_checkpoints set marker_claim_baselines=? where operation_id in (select id from server_operations where current_message_id=?)`), string(data), message); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) ConfirmMarkerClaim(ctx context.Context, message util.UUID) error {
	result, err := s.exec(ctx, s.bind(`update server_operation_checkpoints set marker_claim_started=2 where operation_id in (select id from server_operations where current_message_id=? and lock_key is not null)`), message)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return errors.New("operation changed before marker confirmation")
	}
	return nil
}

func (s *Store) startNextAttempt(ctx context.Context, tx *sql.Tx, id, current, attempt, initiator util.UUID, m queue.Message) error {
	var err error
	if _, err = s.execTx(ctx, tx, s.bind(`insert into server_operation_attempts(id,operation_id,number,initiator,started_at_ms,step)
 select ?,?,coalesce(max(number),0)+1,?,?,? from server_operation_attempts where operation_id=?`), attempt, id, initiator, nowMS(), m.Type, id); err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind("update server_operation_checkpoints set attempt_id=? where operation_id=?"), attempt, id); err != nil {
		return err
	}
	if err = s.saveContinuationCheckpoint(ctx, tx, id, m); err != nil {
		return err
	}
	if err := s.recordConfiguration(ctx, tx, id, m); err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind(`update server_operation_configurations set source_operation_id=(select source_operation_id from server_operation_configurations where attempt_id=?) where attempt_id=?`), current, attempt); err != nil {
		return err
	}
	return nil
}
