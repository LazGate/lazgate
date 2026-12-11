package transport

import (
	"context"
	"database/sql"
	"laz/internal/common/diagnostics"
	"laz/internal/server/storage/securequeue"
	"sync"
	"time"

	"laz/internal/common/persistence"
	"laz/internal/common/persistence/sqlutil"
	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/common/encryption"
	"laz/internal/server/common/model"
)

type CleanupPolicy struct {
	DeliveredTTL time.Duration
	ExpiredTTL   time.Duration
}

func DefaultCleanupPolicy() CleanupPolicy {
	return CleanupPolicy{
		DeliveredTTL: 15 * time.Minute,
		ExpiredTTL:   time.Hour,
	}
}

type Store struct {
	configurationStore  workqueue.ConfigurationStore
	problemMu           sync.Mutex
	problemResolved     map[string]bool
	rebind              func(string) string
	db                  *sql.DB
	transport           *transportstore.SQLStore
	dialect             persistence.Dialect
	box                 *encryption.Cipher
	operationRecipients func() []util.UUID
	releaseRecipients   func() ([]util.UUID, error)
}

func New(transport *transportstore.SQLStore, secretKey string) (*Store, error) {
	st := &Store{db: transport.DB(), dialect: transport.Dialect(), transport: transport}
	rebind, err := sqlutil.NewRebinder(st.dialect)
	if err != nil {
		return nil, err
	}
	st.rebind = rebind
	box, err := encryption.New(secretKey)
	if err != nil {
		return nil, err
	}
	st.box = box
	if err := securequeue.VerifyEncryptionKey(context.Background(), transport, box); err != nil {
		return nil, err
	}
	if err := applyMigrations(st.db, st.dialect); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *Store) CreateEvent(event model.Event) (model.Event, error) {
	normalizeEvent(&event)
	_, err := s.exec(context.Background(), `insert into server_events(id, topic, status, type, entity_type, entity_id, actor, message, payload_json, created_at_ms, delivered_at_ms, expires_at_ms) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		event.ID, event.Topic, event.Status, event.Type, event.EntityType, event.EntityID, event.Actor, event.Message, event.PayloadJSON, event.CreatedAtMS, nilMS(event.DeliveredAtMS), nilMS(event.ExpiresAtMS))
	return event, err
}

func (s *Store) Cleanup(ctx context.Context, policy CleanupPolicy) error {
	if _, err := s.exec(ctx, `update server_events set status=? where status=? and expires_at_ms is not null and expires_at_ms<=?`, model.EventExpired, model.EventPending, nowMS()); err != nil {
		return err
	}
	if policy.DeliveredTTL > 0 {
		if _, err := s.exec(ctx, `delete from server_events where status = ? and delivered_at_ms < ?`, model.EventDelivered, nowMS()-policy.DeliveredTTL.Milliseconds()); err != nil {
			return err
		}
	}
	if policy.ExpiredTTL > 0 {
		if _, err := s.exec(ctx, `delete from server_events where status = ? and created_at_ms < ?`, model.EventExpired, nowMS()-policy.ExpiredTTL.Milliseconds()); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Complete(ctx context.Context, msg transportstore.Message, result workqueue.Result) error {
	result.PublicReason = diagnostics.Text(result.PublicReason)
	if result.Status == transportstore.StatusFailed {
		result.Output = []byte(diagnostics.Text(string(result.Output)))
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize completion with expiration. A late reply must not advance a
	// workflow whose deadline already triggered rollback.
	if _, err := s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set status=status where actor_id=? and id=?`), msg.ActorID, msg.ID); err != nil {
		return err
	}
	var status string
	var base int64
	var typ string
	if err := s.queryRowTx(ctx, tx, s.bind(`select status,expiration_base_ms,type from transport_outbox_messages where actor_id=? and id=?`), msg.ActorID, msg.ID).Scan(&status, &base, &typ); err != nil {
		return err
	}
	deadline := workqueue.ExpirationPolicy().Deadline(transportstore.Message{Type: typ, ExpirationBase: time.UnixMilli(base)})
	if status != string(transportstore.StatusPending) && status != string(transportstore.StatusInFlight) || !deadline.After(time.Now()) {
		return nil
	}
	current, err := s.operationMessageCurrent(ctx, tx, msg)
	if err != nil {
		return err
	}
	if !current {
		return nil
	}
	for _, next := range result.Next {
		if err := s.enqueueOutboxTx(ctx, tx, next); err != nil {
			return err
		}
	}
	for _, event := range result.Events {
		normalizeEvent(&event)
		if _, err := s.execTx(ctx, tx, s.bind(`insert into server_events(id, topic, status, type, entity_type, entity_id, actor, message, payload_json, created_at_ms, delivered_at_ms, expires_at_ms) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
			event.ID, event.Topic, event.Status, event.Type, event.EntityType, event.EntityID, event.Actor, event.Message, event.PayloadJSON, event.CreatedAtMS, nilMS(event.DeliveredAtMS), nilMS(event.ExpiresAtMS)); err != nil {
			return err
		}
	}
	if err := s.completeMessageTx(ctx, tx, msg.ID, result); err != nil {
		return err
	}
	if err := s.finishOperationStep(ctx, tx, msg, result); err != nil {
		return err
	}
	var operationID util.UUID
	err = s.queryRowTx(ctx, tx, s.bind(`select id from server_operations where current_message_id=? or id in (select operation_id from server_operation_results where message_id=?)`), msg.ID, msg.ID).Scan(&operationID)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if !operationID.IsZero() {
		// Cancellation may arrive after the worker's last flag check but before
		// this completion. Bound the next wait without stealing any active lease
		// or spinning while the remote certificate transaction is still running.
		cancelWake := time.Now().Add(15 * time.Second).UnixMilli()
		if _, err := s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set available_at_ms=? where actor_id=? and status='pending' and available_at_ms>? and id=(select current_message_id from server_operations where id=? and cancel_requested=1)`), cancelWake, transportstore.ServerActorID, cancelWake, operationID); err != nil {
			return err
		}
		if err := s.operationChanged(ctx, tx, operationID); err != nil {
			return err
		}
	}
	return s.commitOutbox(tx)
}

// Publish only after COMMIT so a woken worker can see the new step or retry.
func (s *Store) commitOutbox(tx *sql.Tx) error {
	if err := tx.Commit(); err != nil {
		return err
	}
	s.transport.NotifyOutbox()
	return nil
}

func (s *Store) enqueueOutboxTx(ctx context.Context, tx *sql.Tx, msg transportstore.Message) error {
	if err := msg.ValidateIdentity(); err != nil {
		return err
	}
	if err := msg.ValidateExpiry(); err != nil {
		return err
	}
	now := time.Now().UTC()
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = now
	}
	if msg.AvailableAt.IsZero() {
		msg.AvailableAt = msg.CreatedAt
	}
	if msg.Status == "" {
		msg.Status = transportstore.StatusPending
	}
	var err error
	msg.Payload, err = s.seal(msg.Payload)
	if err != nil {
		return err
	}
	msg.ResultPayload, err = s.seal(msg.ResultPayload)
	if err != nil {
		return err
	}
	_, err = s.execTx(ctx, tx, s.bind(`insert into transport_outbox_messages(actor_id, id, type, status, available_at_ms, expiration_base_ms, created_at_ms, payload, result, error,terminal_at_ms)
values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
on conflict(actor_id, id) do update set type = excluded.type, terminal_at_ms=case when transport_outbox_messages.status=excluded.status then transport_outbox_messages.terminal_at_ms else excluded.terminal_at_ms end,status = excluded.status, available_at_ms = excluded.available_at_ms, expiration_base_ms = excluded.expiration_base_ms, payload = excluded.payload, result = excluded.result, error = excluded.error`),
		msg.ActorID, msg.ID, msg.Type, string(msg.Status), transportstore.TimeMS(msg.AvailableAt), transportstore.TimeMS(msg.ExpirationBase), transportstore.TimeMS(msg.CreatedAt), msg.Payload, msg.ResultPayload, msg.Error, transportstore.TerminalAt(msg.Status, now))
	return err
}

func (s *Store) completeMessageTx(ctx context.Context, tx *sql.Tx, id util.UUID, result workqueue.Result) error {
	status := result.Status
	if status == "" {
		status = transportstore.StatusApplied
	}
	storedStatus := status
	if !result.RetryAt.IsZero() && status == transportstore.StatusFailed {
		storedStatus = transportstore.StatusPending
	}
	if _, err := s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set terminal_at_ms=case when status=? then terminal_at_ms else ? end where id=?`), string(storedStatus), transportstore.TerminalAt(storedStatus, time.Now()), id); err != nil {
		return err
	}
	switch status {
	case transportstore.StatusApplied, transportstore.StatusAcked:
		sealed, err := s.seal(result.Output)
		if err != nil {
			return err
		}
		_, err = s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set status = ?, result = ?, error = ? where id = ?`), string(status), sealed, "", id)
		return err
	case transportstore.StatusExpired:
		_, err := s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set status = ?, result = ?, error = ? where id = ?`), string(status), []byte(nil), "", id)
		return err
	case transportstore.StatusPending:
		sealed, err := s.seal(result.Output)
		if err != nil {
			return err
		}
		_, err = s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set status=?,available_at_ms=?,result=?,error='' where id=?`), string(transportstore.StatusPending), transportstore.TimeMS(result.RetryAt), sealed, id)
		return err
	case transportstore.StatusFailed:
		now := time.Now().UTC()
		available := result.RetryAt
		if available.IsZero() {
			available = now
		}
		storedStatus := transportstore.StatusFailed
		if !result.RetryAt.IsZero() {
			storedStatus = transportstore.StatusPending
		}
		_, err := s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set status = ?, available_at_ms = ?, error = ? where id = ?`), string(storedStatus), transportstore.TimeMS(available), string(result.Output), id)
		return err
	default:
		_, err := s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set status = ?, available_at_ms = ?, error = ? where id = ?`), string(transportstore.StatusFailed), transportstore.TimeMS(time.Now().UTC()), "unsupported handler status", id)
		return err
	}
}

func (s *Store) seal(raw []byte) ([]byte, error) {
	return s.box.Encrypt(raw)
}

func (s *Store) bind(query string) string {
	return s.rebind(query)
}

func (s *Store) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return s.db.ExecContext(ctx, s.bind(query), transportstore.SQLArgs(s.dialect, args)...)
}

func normalizeEvent(event *model.Event) {
	event.Message = diagnostics.Text(event.Message)
	event.PayloadJSON = diagnostics.JSON(event.PayloadJSON)
	if event.ID.IsZero() {
		event.ID = util.New()
	}
	if event.Topic == "" {
		event.Topic = "admin"
	}
	if event.Status == "" {
		event.Status = model.EventPending
	}
	if event.PayloadJSON == "" {
		event.PayloadJSON = "{}"
	}
	if event.CreatedAtMS == 0 {
		event.CreatedAtMS = nowMS()
	}
	if event.ExpiresAtMS == 0 {
		event.ExpiresAtMS = time.Now().UTC().Add(10 * time.Minute).UnixMilli()
	}
}

func scanEvent(scanner interface{ Scan(...any) error }) (model.Event, error) {
	var event model.Event
	var status string
	var delivered, expires sql.NullInt64
	err := scanner.Scan(&event.ID, &event.Topic, &status, &event.Type, &event.EntityType, &event.EntityID, &event.Actor, &event.Message, &event.PayloadJSON, &event.CreatedAtMS, &delivered, &expires)
	event.Message = diagnostics.Text(event.Message)
	event.PayloadJSON = diagnostics.JSON(event.PayloadJSON)
	event.Status = model.EventStatus(status)
	if delivered.Valid {
		event.DeliveredAtMS = delivered.Int64
	}
	if expires.Valid {
		event.ExpiresAtMS = expires.Int64
	}
	return event, err
}

func nilMS(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

func nowMS() int64 {
	return time.Now().UTC().UnixMilli()
}
