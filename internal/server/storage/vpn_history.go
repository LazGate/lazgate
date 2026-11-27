package store

import (
	"errors"
	"sort"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func (s *SQLStore) ApplyVPNState(v model.NodeStatusInterval) error {
	if v.ID.IsZero() || v.NodeInstanceID.IsZero() || v.AgentInstallationID.IsZero() || v.StartedAtMS <= 0 || v.EndedAtMS <= v.StartedAtMS || v.EndedAtMS > time.Now().Add(time.Minute).UnixMilli() {
		return errors.New("invalid VPN interval")
	}
	switch v.Status {
	case "active", "inactive", "failed", "activating", "deactivating", "reloading", "unknown":
	default:
		return errors.New("invalid VPN status")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(s.rebind(`insert into vpn_state_intervals(id,agent_installation_id,node_instance_id,status,started_at_ms,ended_at_ms) values(?,?,?,?,?,?) on conflict(node_instance_id,id) do nothing`), s.sqlArgs(v.ID, v.AgentInstallationID, v.NodeInstanceID, v.Status, v.StartedAtMS, v.EndedAtMS)...)
	if err != nil {
		return err
	}
	var saved model.NodeStatusInterval
	err = tx.QueryRow(s.rebind(`select agent_installation_id,node_instance_id,status,started_at_ms,ended_at_ms from vpn_state_intervals where node_instance_id=? and id=?`), s.sqlArgs(v.NodeInstanceID, v.ID)...).Scan(&saved.AgentInstallationID, &saved.NodeInstanceID, &saved.Status, &saved.StartedAtMS, &saved.EndedAtMS)
	if err != nil {
		return err
	}
	if saved.AgentInstallationID != v.AgentInstallationID || saved.NodeInstanceID != v.NodeInstanceID || saved.Status != v.Status || saved.StartedAtMS != v.StartedAtMS || saved.EndedAtMS != v.EndedAtMS {
		return errors.New("VPN interval ID conflict")
	}
	return tx.Commit()
}

func (s *SecureStore) ApplyVPNState(v model.NodeStatusInterval) error {
	return s.inner.ApplyVPNState(v)
}

// Overlay only observed VPN segments; the underlying agent connectivity
// intervals remain intact and can still be inspected independently.
func overlayVPNHistory(base []model.NodeStatusInterval, observed []model.NodeStatusInterval) []model.NodeStatusInterval {
	byInstance := map[util.UUID][]model.NodeStatusInterval{}
	for _, v := range observed {
		v.VPNObserved = true
		if v.Status == "active" {
			v.Status = "online"
		} else if v.Status != "unknown" {
			v.Status = "offline"
		}
		byInstance[v.NodeInstanceID] = append(byInstance[v.NodeInstanceID], v)
	}
	var result []model.NodeStatusInterval
	for _, b := range base {
		history := byInstance[b.NodeInstanceID]
		if len(history) == 0 {
			if b.VPNObserved && b.Status != "online" {
				b.Status = "unknown"
			}
			result = append(result, b)
			continue
		}
		b.VPNObserved = true
		if b.Status != "online" {
			b.Status = "unknown"
		}
		end := b.EndedAtMS
		if end == 0 {
			end = 1<<63 - 1
		}
		i := sort.Search(len(history), func(i int) bool { return history[i].EndedAtMS > b.StartedAtMS })
		start := b.StartedAtMS
		for ; i < len(history) && history[i].StartedAtMS < end; i++ {
			v := history[i]
			if start < v.StartedAtMS {
				part := b
				part.StartedAtMS = start
				part.EndedAtMS = min(end, v.StartedAtMS)
				result = append(result, part)
			}
			start = max(start, v.EndedAtMS)
		}
		if start < end {
			b.StartedAtMS = start
			result = append(result, b)
		}
	}
	for _, history := range byInstance {
		result = append(result, history...)
	}
	sort.Slice(result, func(i int, j int) bool {
		if result[i].NodeInstanceID != result[j].NodeInstanceID {
			return result[i].NodeInstanceID.String() < result[j].NodeInstanceID.String()
		}
		return result[i].StartedAtMS < result[j].StartedAtMS
	})
	merged := result[:0]
	for _, v := range result {
		if len(merged) > 0 {
			last := &merged[len(merged)-1]
			if last.NodeInstanceID == v.NodeInstanceID && last.AgentInstallationID == v.AgentInstallationID && last.Status == v.Status && last.EndedAtMS == v.StartedAtMS && last.VPNObserved == v.VPNObserved {
				last.EndedAtMS = v.EndedAtMS
				continue
			}
		}
		merged = append(merged, v)
	}
	return merged
}

func (s *SQLStore) vpnHistory(filter string, args ...any) ([]model.NodeStatusInterval, error) {
	rows, err := s.query(`select id,agent_installation_id,node_instance_id,status,started_at_ms,ended_at_ms from vpn_state_intervals `+filter+` order by started_at_ms,id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NodeStatusInterval
	for rows.Next() {
		var v model.NodeStatusInterval
		if err = rows.Scan(&v.ID, &v.AgentInstallationID, &v.NodeInstanceID, &v.Status, &v.StartedAtMS, &v.EndedAtMS); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
