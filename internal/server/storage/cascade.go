package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"strings"
)

type cascadeQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *SQLStore) cascadeState(ctx context.Context, q cascadeQuery) (cascade.State, error) {
	var state cascade.State
	rows, err := q.QueryContext(ctx, `select n.id,h.host_id,n.type,n.status,
coalesce((select i.host from node_instances i where i.node_id=n.id and i.status='active' order by i.activated_at desc,i.created_at desc limit 1),'')
from nodes n left join cascade_hosts h on h.node_id=n.id`)
	if err != nil {
		return state, err
	}
	for rows.Next() {
		var n cascade.Node
		if err = rows.Scan(&n.ID, &n.HostID, &n.Type, &n.Status, &n.ManagementHost); err != nil {
			rows.Close()
			return state, err
		}
		state.Nodes = append(state.Nodes, n)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return state, err
	}
	rows, err = q.QueryContext(ctx, `select id,host_id,exit_node_id,user_id,connection_id from cascade_links order by id`)
	if err != nil {
		return state, err
	}
	for rows.Next() {
		var l cascade.Link
		if err = rows.Scan(&l.ID, &l.HostID, &l.ExitNodeID, &l.UserID, &l.ConnectionID); err != nil {
			rows.Close()
			return state, err
		}
		state.Links = append(state.Links, l)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return state, err
	}
	rows, err = q.QueryContext(ctx, `select node_id,link_id,policy,id,name,created_at_ms,updated_at_ms from cascades order by created_at_ms,id`)
	if err != nil {
		return state, err
	}
	for rows.Next() {
		var m cascade.Membership
		var raw string
		if err = rows.Scan(&m.NodeID, &m.LinkID, &raw, &m.ID, &m.Name, &m.CreatedAtMS, &m.UpdatedAtMS); err == nil {
			err = json.Unmarshal([]byte(raw), &m.Policy)
		}
		if err != nil {
			rows.Close()
			return state, err
		}
		state.Memberships = append(state.Memberships, m)
	}
	err = rows.Err()
	rows.Close()
	return state, err
}

func (s *SQLStore) CascadeState(ctx context.Context) (cascade.State, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return cascade.State{}, err
	}
	defer tx.Rollback()
	state, err := s.cascadeState(ctx, tx)
	if err != nil {
		return state, err
	}
	return state, tx.Commit()
}

func (s *SQLStore) SaveCascadeHost(ctx context.Context, nodeID, hostID util.UUID, machineID string) error {
	if nodeID.IsZero() || hostID.IsZero() || len(machineID) != 32 || strings.Trim(machineID, "0123456789abcdef") != "" {
		return errors.New("invalid cascade host identity")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	identity, err := tx.ExecContext(ctx, s.rebind(`insert into cascade_host_identities(host_id,machine_id) values(?,?) on conflict(host_id) do update set machine_id=excluded.machine_id where cascade_host_identities.machine_id=excluded.machine_id`), s.sqlArgs(hostID, machineID)...)
	if err != nil {
		return err
	}
	count, err := identity.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("cloned cascade host identity: machine identity differs")
	}
	// Never silently move an enrolled VPN to another host.
	result, err := tx.ExecContext(ctx, s.rebind(`insert into cascade_hosts(node_id,host_id,machine_id) values(?,?,?) on conflict(node_id) do update set host_id=excluded.host_id,machine_id=excluded.machine_id where cascade_hosts.host_id=excluded.host_id and cascade_hosts.machine_id=excluded.machine_id`), s.sqlArgs(nodeID, hostID, machineID)...)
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
	return tx.Commit()
}

func (s *SQLStore) PublishCascade(ctx context.Context, p cascade.Plan) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	state, err := s.cascadeState(ctx, tx)
	if err != nil {
		return err
	}
	// Revalidate against durable state; another host may have acquired an exit.
	countries := map[string]bool{}
	for _, r := range p.Membership.Policy.Rules {
		if r.Kind == cascade.Country {
			for _, v := range r.Values {
				countries[v] = true
			}
		}
	}
	check, err := state.Attach(p.Membership.NodeID, p.Link.ExitNodeID, p.Membership.Policy, countries)
	if err != nil {
		return err
	}
	if check.ReplaceExit {
		check.Link.ConnectionID = p.Link.ConnectionID
	}
	if check.Link.HostID != p.Link.HostID || (!check.CreateLink && check.Link != p.Link) || p.Membership.LinkID != p.Link.ID || p.Link.ID.IsZero() || p.Link.UserID.IsZero() || p.Link.ConnectionID.IsZero() {
		return storageerrors.ErrConflict
	}
	if check.CreateLink {
		protocol := "amneziawg"
		for _, n := range state.Nodes {
			if n.ID == p.Link.ExitNodeID && (n.Type == model.NodeTypeNativeHy2 || n.Type == model.NodeTypeNativeShoes) {
				protocol = "hysteria2"
			}
		}
		_, err = tx.ExecContext(ctx, s.rebind(`insert into cascade_links(id,host_id,exit_node_id,protocol,user_id,connection_id) values(?,?,?,?,?,?)`), s.sqlArgs(p.Link.ID, p.Link.HostID, p.Link.ExitNodeID, protocol, p.Link.UserID, p.Link.ConnectionID)...)
		if err != nil {
			return err
		}
	}
	if check.ReplaceExit {
		if _, err = tx.ExecContext(ctx, s.rebind(`update cascade_links set exit_node_id=?,connection_id=? where id=?`), s.sqlArgs(p.Link.ExitNodeID, p.Link.ConnectionID, p.Link.ID)...); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(p.Membership.Policy)
	if err != nil {
		return err
	}
	if p.Membership.ID.IsZero() {
		p.Membership.ID = p.Membership.NodeID
	}
	for _, m := range state.Memberships {
		if m.NodeID == p.Membership.NodeID && m.ID != p.Membership.ID {
			return storageerrors.ErrConflict
		}
	}
	if p.Membership.Name == "" {
		p.Membership.Name = "Cascade"
	}
	if p.Membership.CreatedAtMS == 0 {
		p.Membership.CreatedAtMS = now().UnixMilli()
	}
	_, err = tx.ExecContext(ctx, s.rebind(`insert into cascades(node_id,link_id,policy,id,name,created_at_ms,updated_at_ms) values(?,?,?,?,?,?,?) on conflict(node_id) do update set policy=excluded.policy,name=excluded.name,updated_at_ms=excluded.updated_at_ms where cascades.link_id=excluded.link_id and cascades.id=excluded.id`), s.sqlArgs(p.Membership.NodeID, p.Link.ID, string(raw), p.Membership.ID, p.Membership.Name, p.Membership.CreatedAtMS, now().UnixMilli())...)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) RemoveCascade(ctx context.Context, nodeID util.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = s.removeCascade(ctx, tx, nodeID); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *SQLStore) removeCascade(ctx context.Context, tx *sql.Tx, nodeID util.UUID) error {
	var id util.UUID
	err := tx.QueryRowContext(ctx, s.rebind(`select link_id from cascades where node_id=?`), s.sqlArgs(nodeID)...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, s.rebind(`delete from cascades where node_id=?`), s.sqlArgs(nodeID)...); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, s.rebind(`delete from cascade_links where id=? and not exists(select 1 from cascades where link_id=?)`), s.sqlArgs(id, id)...); err != nil {
		return err
	}
	return nil
}

func (s *SecureStore) CascadeState(ctx context.Context) (cascade.State, error) {
	return s.inner.CascadeState(ctx)
}
func (s *SecureStore) SaveCascadeHost(ctx context.Context, n, h util.UUID, m string) error {
	return s.inner.SaveCascadeHost(ctx, n, h, m)
}
func (s *SecureStore) PublishCascade(ctx context.Context, p cascade.Plan) error {
	return s.inner.PublishCascade(ctx, p)
}
func (s *SecureStore) RemoveCascade(ctx context.Context, n util.UUID) error {
	return s.inner.RemoveCascade(ctx, n)
}

// CascadeExitRegion returns the current exit's region for an ingress node.
func (s *SQLStore) CascadeExitRegion(nodeID util.UUID) (string, error) {
	var region string
	err := s.queryRow(`select n.region from cascades c join cascade_links l on l.id=c.link_id join nodes n on n.id=l.exit_node_id where c.node_id=?`, nodeID).Scan(&region)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return region, err
}

func (s *SecureStore) CascadeExitRegion(nodeID util.UUID) (string, error) {
	return s.inner.CascadeExitRegion(nodeID)
}
