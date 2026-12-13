package store

import (
	"context"
	"database/sql"
	"errors"

	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
)

func (s *SQLStore) ListDDNS(ctx context.Context) ([]ddns.Entry, util.UUID, error) {
	items := []ddns.Entry{}
	rows, err := s.db.QueryContext(ctx, "select id,name,provider,domain,subdomain,zone_ref,checked_ms from ddns_entries order by name,id")
	if err != nil {
		return nil, util.UUID{}, err
	}
	for rows.Next() {
		var e ddns.Entry
		if err = rows.Scan(&e.ID, &e.Name, &e.Provider, &e.Domain, &e.Subdomain, &e.ZoneID, &e.CheckedMS); err != nil {
			rows.Close()
			return nil, util.UUID{}, err
		}
		items = append(items, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, util.UUID{}, err
	}
	var selected util.UUID
	err = s.db.QueryRowContext(ctx, "select entry_id from ddns_default where id=1").Scan(&selected)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return items, selected, err
}
func (s *SQLStore) GetDDNS(ctx context.Context, id util.UUID) (ddns.Entry, error) {
	var e ddns.Entry
	var encrypted string
	err := s.db.QueryRowContext(ctx, s.rebind("select id,name,provider,domain,subdomain,zone_ref,checked_ms,token_encrypted from ddns_entries where id=?"), s.sqlArgs(id)...).Scan(&e.ID, &e.Name, &e.Provider, &e.Domain, &e.Subdomain, &e.ZoneID, &e.CheckedMS, &encrypted)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ddns.ErrNotFound
	}
	if err != nil {
		return e, err
	}
	if s.tokenBox == nil {
		return e, errors.New("DDNS credentials require an encryption key")
	}
	plain, err := s.tokenBox.Decrypt([]byte(encrypted))
	e.Token = ddns.Token(plain)
	return e, err
}
func (s *SQLStore) SaveDDNS(ctx context.Context, e ddns.Entry, create bool) error {
	if s.tokenBox == nil {
		return errors.New("DDNS credentials require an encryption key")
	}
	cipher, err := s.tokenBox.Encrypt([]byte(e.Token))
	if err != nil {
		return err
	}
	if create {
		res, err := s.db.ExecContext(ctx, s.rebind("insert into ddns_entries(id,name,provider,domain,subdomain,zone_ref,checked_ms,token_encrypted) values(?,?,?,?,?,?,?,?) on conflict(provider,domain,subdomain) do nothing"), s.sqlArgs(e.ID, e.Name, e.Provider, e.Domain, e.Subdomain, e.ZoneID, e.CheckedMS, string(cipher))...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err == nil && n == 0 {
			return ddns.ErrDuplicate
		}
		return err
	}
	res, err := s.db.ExecContext(ctx, s.rebind("update ddns_entries set name=?,zone_ref=?,checked_ms=?,token_encrypted=? where id=? and provider=? and domain=? and subdomain=?"), s.sqlArgs(e.Name, e.ZoneID, e.CheckedMS, string(cipher), e.ID, e.Provider, e.Domain, e.Subdomain)...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return ddns.ErrNotFound
	}
	return err
}
func (s *SQLStore) DeleteDDNS(ctx context.Context, id util.UUID) error {
	var used bool
	if err := s.db.QueryRowContext(ctx, s.rebind("select exists(select 1 from ddns_hosts where entry_id=?)"), s.sqlArgs(id)...).Scan(&used); err != nil {
		return err
	}
	if used {
		return errors.New("DDNS: запись используется серверами или незавершённой установкой")
	}
	res, err := s.db.ExecContext(ctx, s.rebind("delete from ddns_entries where id=? and not exists(select 1 from ddns_default where entry_id=?)"), s.sqlArgs(id, id)...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ddns.ErrDefault
	}
	return err
}

func (s *SQLStore) ReserveDDNSHost(ctx context.Context, h ddns.Host) (ddns.Host, error) {
	_, err := s.db.ExecContext(ctx, s.rebind("insert into ddns_hosts(name,entry_id,node_id,ipv4,ipv6) values(?,?,?,?,?) on conflict(name) do nothing"), s.sqlArgs(h.Name, h.EntryID, h.NodeID, h.IPv4, h.IPv6)...)
	if err != nil {
		return h, err
	}
	var saved ddns.Host
	err = s.db.QueryRowContext(ctx, s.rebind("select name,entry_id,node_id,ipv4,ipv6,ready from ddns_hosts where name=?"), h.Name).Scan(&saved.Name, &saved.EntryID, &saved.NodeID, &saved.IPv4, &saved.IPv6, &saved.Ready)
	if err == nil && (saved.EntryID != h.EntryID || saved.NodeID != h.NodeID || saved.IPv4 != h.IPv4 || saved.IPv6 != h.IPv6) {
		err = ddns.ErrOccupied
	}
	return saved, err
}

func (s *SQLStore) GetDDNSHost(ctx context.Context, name string) (*ddns.Host, error) {
	var h ddns.Host
	err := s.db.QueryRowContext(ctx, s.rebind("select name,entry_id,node_id,ipv4,ipv6,ready from ddns_hosts where name=?"), name).Scan(&h.Name, &h.EntryID, &h.NodeID, &h.IPv4, &h.IPv6, &h.Ready)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &h, err
}
func (s *SQLStore) UpdateDDNSHost(ctx context.Context, h ddns.Host) error {
	res, err := s.db.ExecContext(ctx, s.rebind("update ddns_hosts set ipv4=?,ipv6=?,ready=? where name=? and node_id=? and entry_id=?"), s.sqlArgs(h.IPv4, h.IPv6, h.Ready, h.Name, h.NodeID, h.EntryID)...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return ddns.ErrOccupied
	}
	return err
}
func (s *SQLStore) DeleteDDNSHost(ctx context.Context, h ddns.Host) error {
	_, err := s.db.ExecContext(ctx, s.rebind("delete from ddns_hosts where name=? and node_id=? and entry_id=? and ipv4=? and ipv6=?"), s.sqlArgs(h.Name, h.NodeID, h.EntryID, h.IPv4, h.IPv6)...)
	return err
}
func (s *SecureStore) GetDDNSHost(ctx context.Context, name string) (*ddns.Host, error) {
	return s.inner.GetDDNSHost(ctx, name)
}
func (s *SecureStore) UpdateDDNSHost(ctx context.Context, h ddns.Host) error {
	return s.inner.UpdateDDNSHost(ctx, h)
}
func (s *SecureStore) DeleteDDNSHost(ctx context.Context, h ddns.Host) error {
	return s.inner.DeleteDDNSHost(ctx, h)
}
func (s *SQLStore) ReadyDDNSHost(ctx context.Context, h ddns.Host) error {
	result, err := s.db.ExecContext(ctx, s.rebind("update ddns_hosts set ready=TRUE where name=? and entry_id=? and node_id=? and ipv4=? and ipv6=?"), s.sqlArgs(h.Name, h.EntryID, h.NodeID, h.IPv4, h.IPv6)...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ddns.ErrOccupied
	}
	return err
}
func (s *SecureStore) ReserveDDNSHost(ctx context.Context, h ddns.Host) (ddns.Host, error) {
	return s.inner.ReserveDDNSHost(ctx, h)
}
func (s *SecureStore) ReadyDDNSHost(ctx context.Context, h ddns.Host) error {
	return s.inner.ReadyDDNSHost(ctx, h)
}
func (s *SQLStore) SetDefaultDDNS(ctx context.Context, id util.UUID) error {
	if id.IsZero() {
		_, err := s.db.ExecContext(ctx, "delete from ddns_default where id=1")
		return err
	}
	res, err := s.db.ExecContext(ctx, s.rebind("insert into ddns_default(id,entry_id) select 1,id from ddns_entries where id=? on conflict(id) do update set entry_id=excluded.entry_id"), s.sqlArgs(id)...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return ddns.ErrNotFound
	}
	return err
}
func (s *SecureStore) ListDDNS(ctx context.Context) ([]ddns.Entry, util.UUID, error) {
	return s.inner.ListDDNS(ctx)
}
func (s *SecureStore) GetDDNS(ctx context.Context, id util.UUID) (ddns.Entry, error) {
	return s.inner.GetDDNS(ctx, id)
}
func (s *SecureStore) SaveDDNS(ctx context.Context, e ddns.Entry, create bool) error {
	return s.inner.SaveDDNS(ctx, e, create)
}
func (s *SecureStore) DeleteDDNS(ctx context.Context, id util.UUID) error {
	return s.inner.DeleteDDNS(ctx, id)
}
func (s *SecureStore) SetDefaultDDNS(ctx context.Context, id util.UUID) error {
	return s.inner.SetDefaultDDNS(ctx, id)
}

// ReleaseUnregisteredDDNS runs after confirmed VPS cleanup. Registered nodes
// keep their names. An unfinished provider mutation still owns its reservation.
func (s *SQLStore) ReleaseUnregisteredDDNS(ctx context.Context, node util.UUID) error {
	if node.IsZero() {
		return nil
	}
	_, err := s.db.ExecContext(ctx, s.rebind(`delete from ddns_hosts where node_id=?
 and not exists(select 1 from nodes where id=ddns_hosts.node_id)
 and not exists(select 1 from ddns_plans where name=ddns_hosts.name and active=TRUE)`), s.sqlArgs(node)...)
	return err
}
func (s *SecureStore) ReleaseUnregisteredDDNS(ctx context.Context, node util.UUID) error {
	return s.inner.ReleaseUnregisteredDDNS(ctx, node)
}
