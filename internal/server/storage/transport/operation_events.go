package transport

import (
	"context"
	"database/sql"
	"encoding/json"

	"laz/internal/common/util"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
	"laz/internal/server/common/notifications"
	"laz/internal/server/common/problems"
)

// Configure once before starting workers. Every recipient gets an independent event.
func (s *Store) SetOperationRecipients(recipients func() []util.UUID) {
	s.operationRecipients = recipients
}

func (s *Store) operationChanged(ctx context.Context, tx *sql.Tx, id util.UUID) error {
	var op workqueue.Operation
	if !id.IsZero() {
		var err error
		op, err = scanOperation(s.queryRowTx(ctx, tx, s.bind("select "+operationColumns+" from server_operations where id=?"), id))
		if err != nil {
			return err
		}
		if _, err = s.execTx(ctx, tx, s.bind(`update server_operation_configurations set outcome=? where attempt_id=(select id from server_operation_attempts where operation_id=? order by number desc limit 1) and outcome<>?`), op.State, id, op.State); err != nil {
			return err
		}
		if err := s.operationProblem(ctx, tx, op); err != nil {
			return err
		}
		if op.State == "restored" {
			if err := s.notifyTx(ctx, tx, "operation:"+op.ID.String()+":restored", notifications.Item{Kind: problems.Rollback, Phase: notifications.Restored, Subject: op.NodeName, NodeID: op.NodeID, OperationID: op.ID}); err != nil {
				return err
			}
		}
	}
	if s.operationRecipients == nil {
		return nil
	}
	seen := map[util.UUID]bool{}
	for _, recipient := range s.operationRecipients() {
		if recipient.IsZero() || seen[recipient] {
			continue
		}
		seen[recipient] = true
		message := ""
		if recipient == op.Initiator {
			switch op.State {
			case "done":
				message = "Операция завершена: " + op.NodeName
			case "failed", "expired":
				message = "Ошибка операции: " + op.NodeName
			case "restored":
				message = "Ошибка применения. Предыдущие настройки восстановлены: " + op.NodeName
			case "restore_failed":
				message = "Не удалось восстановить настройки: " + op.NodeName
			}
		}
		payload, err := json.Marshal(map[string]any{"operation_id": id, "node_id": op.NodeID, "node_name": op.NodeName, "kind": op.Kind, "state": op.State, "notify": message != ""})
		if err != nil {
			return err
		}
		event := model.Event{Topic: events.AdminTopic(recipient), Type: "operations.changed", EntityType: "node_operation", EntityID: id, Message: message, PayloadJSON: string(payload)}
		normalizeEvent(&event)
		if _, err := s.execTx(ctx, tx, s.bind(`insert into server_events(id,topic,status,type,entity_type,entity_id,actor,message,payload_json,created_at_ms,delivered_at_ms,expires_at_ms) values(?,?,?,?,?,?,?,?,?,?,?,?)`), event.ID, event.Topic, event.Status, event.Type, event.EntityType, event.EntityID, event.Actor, event.Message, event.PayloadJSON, event.CreatedAtMS, nil, nilMS(event.ExpiresAtMS)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) operationProblem(ctx context.Context, tx *sql.Tx, op workqueue.Operation) error {
	key := "operation:" + op.ID.String()
	// A successful retry of rollback confirms recovery; a failed requested update
	// that was rolled back still requires attention and is not called successful.
	if op.State == "restored" || op.State == "done" {
		var previous string
		err := s.queryRowTx(ctx, tx, s.bind(`select kind from server_problems where correlation_key=?`), key).Scan(&previous)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if previous == string(problems.Rollback) {
			return s.resolveProblemTx(ctx, tx, key, "rollback_succeeded")
		}
	}
	kind := problems.Operation
	switch op.State {
	case "failed", "expired", "restored":
	case "restore_failed":
		kind = problems.Rollback
	default:
		return nil
	}
	var detail string
	err := s.queryRowTx(ctx, tx, s.bind(`select reason from server_operation_results where operation_id=? and state in ('failed','expired') order by completed_at_ms desc,message_id desc limit 1`), op.ID).Scan(&detail)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	return s.reportProblemTx(ctx, tx, problems.Observation{Key: key, Kind: kind, Subject: op.NodeName, NodeID: op.NodeID, OperationID: op.ID, Detail: detail, Token: op.State + ":" + op.CurrentStep})
}
