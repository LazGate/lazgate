package transport

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"time"
)

// RetryDNS resumes the saved step and addresses, without re-running earlier VPN
// changes or rebuilding a plan from guessed ownership.
func (s *Store) RetryDNS(ctx context.Context, id util.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set state=state where id=?"), id); err != nil {
		return err
	}
	var raw, step, state, kind string
	var node util.UUID
	if err = s.queryRowTx(ctx, tx, s.bind("select draft,current_step,state,kind,node_id from server_operations where id=? and lock_key is not null"), id).Scan(&raw, &step, &state, &kind, &node); err != nil {
		return err
	}
	if state != "failed" && state != "expired" {
		return errors.New("DNS operation is not stopped")
	}
	if step != operations.SettingsDNS && step != operations.SettingsDNSWait && step != operations.SettingsCleanup {
		return errors.New("operation is not at a resumable DNS step")
	}
	plain, err := s.box.Decrypt([]byte(raw))
	if err != nil {
		return err
	}
	var p operations.SettingsUpdate
	if err = json.Unmarshal(plain, &p); err != nil {
		return err
	}
	if p.OperationID != id || p.NodeID != node {
		return errors.New("DNS operation identity changed")
	}
	p.DNSDeadlineMS = time.Now().Add(2 * time.Hour).UnixMilli()
	message := p.Message(step)
	message.ID = util.New()
	sealed, err := s.seal(message.Payload)
	if err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set state='running',finished_at_ms=null,lock_key=?,current_message_id=?,draft=?,wait_reason='',retry_at_ms=0 where id=?"), "node:"+node.String(), message.ID, string(sealed), id); err != nil {
		return operations.ErrOperationBusy
	}
	if err = s.enqueueOutboxTx(ctx, tx, message); err != nil {
		return err
	}
	if err = s.operationChanged(ctx, tx, id); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}
