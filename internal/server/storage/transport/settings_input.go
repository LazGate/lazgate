package transport

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"reflect"
)

func (s *Store) EditSettingsInput(ctx context.Context, id, attempt util.UUID, candidate operations.SettingsUpdate) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := s.execTx(ctx, tx, s.bind(`update server_operations set state=state where id=? and node_id=? and state in ('failed','expired','cancelled') and current_step like 'settings.%'`), id, candidate.NodeID)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return errors.New("settings operation is not stopped")
	}
	var op operations.Operation
	op.ID = id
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
	var p operations.SettingsUpdate
	if err = json.Unmarshal(m.Payload, &p); err != nil {
		return err
	}
	if (candidate.Shoes != nil) != (p.Shoes != nil) || (candidate.Hysteria != nil) != (p.Hysteria != nil) || (candidate.Amnezia != nil) != (p.Amnezia != nil) || (candidate.Masque != nil) != (p.Masque != nil) {
		return errors.New("settings protocol differs")
	}
	if (p.AddressChange == nil) != (candidate.AddressChange == nil) {
		return errors.New("Используйте редактор адресов текущей операции")
	}
	addressChanged := !reflect.DeepEqual(p.AddressChange, candidate.AddressChange)
	if addressChanged {
		if m.Type != operations.SettingsCheck && m.Type != operations.SettingsNetwork && m.Type != operations.SettingsDNS {
			return errors.New("Адреса уже использованы завершённым этапом; их нельзя изменить в этой попытке")
		}
		if candidate.AddressChange.Endpoint != p.AddressChange.Endpoint || candidate.AddressChange.IPMode != p.AddressChange.IPMode {
			return errors.New("Смена IP не меняет домен или выбранный тип адресов")
		}
		change := *candidate.AddressChange
		change.Resolved = nil
		if candidate.Network != nil && candidate.Network.DDNS != nil {
			network := *candidate.Network
			binding := *network.DDNS
			binding.IPv4, binding.IPv6 = change.IPv4, change.IPv6
			network.DDNS = &binding
			candidate.Network = &network
		}
		candidate.AddressChange = &change
		p.AddressChange = &change
		p.ResolvedDDNS = nil
		p.DNSDeadlineMS = 0
		if m.Type == operations.SettingsDNS {
			p.RefreshNetwork = true
			p.RefreshRelated = true
		}
	}
	draft := p
	draft.Shoes = candidate.Shoes
	draft.Hysteria, draft.Amnezia, draft.Masque = candidate.Hysteria, candidate.Amnezia, candidate.Masque
	draft.Network = candidate.Network
	draft.AddressChange = candidate.AddressChange
	switch m.Type {
	case operations.SettingsCheck, operations.SettingsNetwork, operations.SettingsDNS, operations.SettingsDNSWait, operations.SettingsCascadePrepare, operations.SettingsApply:
		p.Shoes = candidate.Shoes
		p.Hysteria, p.Amnezia, p.Masque = candidate.Hysteria, candidate.Amnezia, candidate.Masque
		if m.Type == operations.SettingsApply {
			p.RefreshRelated = true
			for i := range p.Related {
				job := &p.Related[i]
				if job.Plan.Link.ExitNodeID == p.NodeID {
					job.ExitHysteria, job.ExitAmnezia = p.Hysteria, p.Amnezia
					job.ExtendTunnelBackup = job.ExtendTunnelBackup || !job.UpdateTunnel
					job.ExtendRoutingBackup = job.ExtendRoutingBackup || !job.UpdateRouting
					job.UpdateTunnel, job.UpdateRouting = true, true
				}
			}
		}
	}
	if m.Type == operations.SettingsDNS && !reflect.DeepEqual(p.Network, candidate.Network) {
		p.Network = candidate.Network
		p.ResolvedDDNS = nil
		p.RefreshNetwork = true
		p.RefreshRelated = true
	}
	if m.Type == operations.SettingsCheck || m.Type == operations.SettingsNetwork {
		p.Network = candidate.Network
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
