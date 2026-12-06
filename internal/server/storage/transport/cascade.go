package transport

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"reflect"
)

// CascadeDraft is internal. HTTP callers must never expose Snapshot to a client.
func (s *Store) CascadeDraft(ctx context.Context, id util.UUID) (operations.CascadeUpdate, error) {
	var p operations.CascadeUpdate
	var raw string
	err := s.queryRow(ctx, s.bind(`select draft from server_operations where id=? and kind in ('cascade.update','cascade.reinstall')`), id).Scan(&raw)
	if err != nil {
		return p, err
	}
	plain, err := s.box.Decrypt([]byte(raw))
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(plain, &p)
	return p, err
}

func (s *Store) EditCascadeInput(ctx context.Context, id, attempt util.UUID, candidate operations.CascadeUpdate) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := s.execTx(ctx, tx, s.bind(`update server_operations set state=state where id=? and node_id=? and kind in ('cascade.update','cascade.reinstall') and state in ('failed','expired','cancelled')`), id, candidate.NodeID)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return errors.New("cascade operation must be stopped")
	}
	op := operations.Operation{ID: id}
	if err = s.queryRowTx(ctx, tx, s.bind(`select o.kind,o.current_step,c.attempt_id from server_operations o join server_operation_checkpoints c on c.operation_id=o.id where o.id=? and c.version=1`), id).Scan(&op.Kind, &op.CurrentStep, &op.AttemptID); err != nil {
		return err
	}
	if attempt != op.AttemptID {
		return errors.New("operation attempt changed")
	}
	if reason := operations.ContinuationReason(op.Kind, op.CurrentStep); reason != "" {
		return errors.New(reason)
	}
	m, _, err := s.continuationCheckpoint(ctx, tx, op)
	if err != nil {
		return err
	}
	var p operations.CascadeUpdate
	if err = json.Unmarshal(m.Payload, &p); err != nil {
		return err
	}
	if p.Rotate && (candidate.Name != p.Name || candidate.Plan.Link.ExitNodeID != p.Plan.Link.ExitNodeID || !reflect.DeepEqual(candidate.Plan.Membership.Policy, p.Plan.Membership.Policy)) {
		return errors.New("Ротация меняет только ключи каскада. Имя, выход и политику измените отдельной операцией после её завершения")
	}
	if candidate.Plan.Link.ExitNodeID != p.Plan.Link.ExitNodeID {
		if m.Type != operations.CascadePrepare && m.Type != operations.CascadeReinstallPrepare {
			return errors.New("exit server is already pinned by a completed stage; use reinstallation")
		}
		p.Plan.Link.ExitNodeID = candidate.Plan.Link.ExitNodeID
	}
	draft := p
	draft.Name = candidate.Name
	draft.Plan.Membership.Name = candidate.Name
	draft.Plan.Membership.Policy = candidate.Plan.Membership.Policy
	switch m.Type {
	case operations.CascadePrepare, operations.CascadeReinstallPrepare, operations.CascadeCredentials, operations.CascadeWaitCredentials, operations.CascadeTunnel, operations.CascadeTunnelVerify, operations.CascadeApply, operations.CascadeReinstallRouting, operations.CascadeReinstallTunnel:
		if !reflect.DeepEqual(p.Plan.Membership.Policy, candidate.Plan.Membership.Policy) {
			p.ExtendRoutingBackup = p.ExtendRoutingBackup || len(p.Snapshot) > 0 && !p.UpdateRouting
			p.UpdateRouting = true
		}
		p.Plan.Membership.Policy = candidate.Plan.Membership.Policy
	}
	if m.Type != operations.CascadeCleanup {
		p.Name = candidate.Name
		p.Plan.Membership.Name = candidate.Name
	}
	m.Payload, err = json.Marshal(p)
	if err != nil {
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
	if _, err = s.execTx(ctx, tx, s.bind(`update server_operation_checkpoints set payload=? where operation_id=?`), string(sealed), id); err != nil {
		return err
	}
	raw, err = json.Marshal(draft)
	if err != nil {
		return err
	}
	sealed, err = s.seal(raw)
	if err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind(`update server_operations set draft=? where id=?`), string(sealed), id); err != nil {
		return err
	}
	return tx.Commit()
}
