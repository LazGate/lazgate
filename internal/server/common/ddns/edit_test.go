package ddns

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"testing"
)

func (s *hostMemory) GetDDNSHost(_ context.Context, name string) (*Host, error) {
	if s.host == nil || s.host.Name != name {
		return nil, nil
	}
	v := *s.host
	return &v, nil
}
func (s *hostMemory) UpdateDDNSHost(_ context.Context, h Host) error {
	if s.host == nil || s.host.Name != h.Name || s.host.NodeID != h.NodeID {
		return ErrOccupied
	}
	s.host = &h
	return nil
}
func (s *hostMemory) DeleteDDNSHost(_ context.Context, h Host) error {
	if s.host != nil && s.host.Name == h.Name && s.host.NodeID == h.NodeID {
		s.host = nil
	}
	return nil
}
func (r *recordsMemory) DeleteRecord(_ context.Context, _ Entry, _ string, want Record) error {
	for i, v := range r.rows {
		if v == want {
			r.rows = append(r.rows[:i], r.rows[i+1:]...)
			break
		}
	}
	return nil
}
func TestEditDNSReplayAndRollback(t *testing.T) {
	ctx := context.Background()
	id := util.New()
	e := Entry{ID: util.New(), Provider: Dynv6, Domain: "v6.rocks", Subdomain: "harbor"}
	st := &hostMemory{memoryStore: &memoryStore{entries: map[util.UUID]Entry{e.ID: e}}}
	s := New(st)
	p := &recordsMemory{}
	s.providers[Dynv6] = p
	old := &Installation{EntryID: e.ID, Subdomain: "silver", IPMode: "v4", IPv4: "8.8.8.8"}
	if err := s.Publish(ctx, id, old); err != nil {
		t.Fatal(err)
	}
	next := *old
	next.IPMode = "dual"
	next.IPv4 = "1.1.1.1"
	next.IPv6 = "2606:4700:4700::1111"
	p.failAfterWrite = true
	if err := s.Reconcile(ctx, id, &next, old); err == nil {
		t.Fatal("expected lost provider response")
	}
	if err := s.Reconcile(ctx, id, &next, old); err != nil {
		t.Fatal(err)
	}
	if st.host.IPv4 != next.IPv4 || st.host.IPv6 != next.IPv6 || len(p.rows) != 2 {
		t.Fatalf("not updated: %+v %+v", st.host, p.rows)
	}
	if err := s.Reconcile(ctx, id, &next, old); err != nil || len(p.rows) != 2 {
		t.Fatal("replay", err)
	}
	if err := s.Reconcile(ctx, id, old, &next); err != nil {
		t.Fatal("rollback", err)
	}
	if st.host.IPv4 != old.IPv4 || st.host.IPv6 != "" || len(p.rows) != 1 || p.rows[0].Value != old.IPv4 {
		t.Fatal("not restored")
	}
	if err := s.Remove(ctx, util.New(), old); !errors.Is(err, ErrOccupied) {
		t.Fatal("foreign owner", err)
	}
	p.rows = append(p.rows, Record{"TXT", "external"})
	if err := s.Reconcile(ctx, id, &next, old); !errors.Is(err, ErrOccupied) {
		t.Fatal("foreign record", err)
	}
	if err := s.Remove(ctx, id, old); !errors.Is(err, ErrOccupied) {
		t.Fatal("foreign record deleted", err)
	}
	p.rows = p.rows[:1]
	if err := s.Remove(ctx, id, old); err != nil {
		t.Fatal(err)
	}
	if st.host != nil || len(p.rows) != 0 {
		t.Fatal("cleanup failed")
	}
	if err := s.Remove(ctx, id, old); err != nil {
		t.Fatal("cleanup replay", err)
	}
}
func TestUnconfirmedReservationDoesNotOwnRecords(t *testing.T) {
	ctx := context.Background()
	id := util.New()
	e := Entry{ID: util.New(), Provider: Dynv6, Domain: "v6.rocks", Subdomain: "harbor"}
	st := &hostMemory{memoryStore: &memoryStore{entries: map[util.UUID]Entry{e.ID: e}}}
	s := New(st)
	p := &recordsMemory{rows: []Record{{"A", "8.8.8.8"}}}
	s.providers[Dynv6] = p
	in := &Installation{EntryID: e.ID, Subdomain: "silver", IPMode: "v4", IPv4: "8.8.8.8"}
	if err := s.Publish(ctx, id, in); !errors.Is(err, ErrOccupied) {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, id, in); err != nil {
		t.Fatal(err)
	}
	if len(p.rows) != 1 {
		t.Fatal("deleted record not created by operation")
	}
}
