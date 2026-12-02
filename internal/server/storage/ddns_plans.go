package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	"time"
)

func (s *SQLStore) SaveDDNSPlan(ctx context.Context, p ddns.Plan) error {
	if !p.Started {
		if _, err := s.db.ExecContext(ctx, s.rebind("delete from ddns_plans where retained=FALSE and observed_ms<?"), time.Now().Add(-180*time.Second).UnixMilli()); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	var node any
	if !p.NodeID.IsZero() {
		node = p.NodeID
	}
	_, err = s.db.ExecContext(ctx, s.rebind("insert into ddns_plans(id,name,node_id,active,retained,observed_ms,payload) values(?,?,?,?,?,?,?) on conflict(id) do update set node_id=excluded.node_id,active=excluded.active,retained=excluded.retained,payload=excluded.payload"), s.sqlArgs(p.ID, p.Name, node, p.Started && !p.Done, p.Started || p.Accepted, p.ObservedAt.UnixMilli(), string(raw))...)
	return err
}
func (s *SQLStore) GetDDNSPlan(ctx context.Context, id util.UUID) (ddns.Plan, error) {
	var raw string
	var p ddns.Plan
	err := s.db.QueryRowContext(ctx, s.rebind("select payload from ddns_plans where id=?"), s.sqlArgs(id)...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ddns.ErrPlanChanged
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal([]byte(raw), &p)
	return p, err
}
func (s *SQLStore) ActiveDDNSPlan(ctx context.Context, name string, node util.UUID) (*ddns.Plan, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, s.rebind("select payload from ddns_plans where name=? and active=TRUE"), name).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p ddns.Plan
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		return nil, err
	}
	if p.NodeID != node {
		return nil, ddns.ErrOccupied
	}
	return &p, nil
}
func (s *SecureStore) SaveDDNSPlan(ctx context.Context, p ddns.Plan) error {
	return s.inner.SaveDDNSPlan(ctx, p)
}
func (s *SecureStore) GetDDNSPlan(ctx context.Context, id util.UUID) (ddns.Plan, error) {
	return s.inner.GetDDNSPlan(ctx, id)
}
func (s *SecureStore) ActiveDDNSPlan(ctx context.Context, name string, node util.UUID) (*ddns.Plan, error) {
	return s.inner.ActiveDDNSPlan(ctx, name, node)
}

func (s *SQLStore) NodeDDNSPlan(ctx context.Context, node util.UUID) (*ddns.Plan, error) {
	rows, err := s.db.QueryContext(ctx, s.rebind("select payload from ddns_plans where node_id=? and active=TRUE"), s.sqlArgs(node)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result *ddns.Plan
	for rows.Next() {
		if result != nil {
			return nil, errors.New("DDNS: у ноды несколько незавершённых планов")
		}
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		var p ddns.Plan
		if err = json.Unmarshal([]byte(raw), &p); err != nil {
			return nil, err
		}
		result = &p
	}
	return result, rows.Err()
}
func (s *SecureStore) NodeDDNSPlan(ctx context.Context, node util.UUID) (*ddns.Plan, error) {
	return s.inner.NodeDDNSPlan(ctx, node)
}
