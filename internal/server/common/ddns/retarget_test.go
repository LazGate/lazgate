package ddns

import (
	"context"
	"laz/internal/common/util"
	"testing"
)

type hostMap struct {
	*memoryStore
	hosts map[string]Host
}

func (s *hostMap) ReserveDDNSHost(_ context.Context, h Host) (Host, error) {
	if old, ok := s.hosts[h.Name]; ok {
		if old.EntryID != h.EntryID || old.NodeID != h.NodeID || old.IPv4 != h.IPv4 || old.IPv6 != h.IPv6 {
			return old, ErrOccupied
		}
		return old, nil
	}
	s.hosts[h.Name] = h
	return h, nil
}
func (s *hostMap) ReadyDDNSHost(_ context.Context, h Host) error {
	h.Ready = true
	s.hosts[h.Name] = h
	return nil
}
func (s *hostMap) GetDDNSHost(_ context.Context, name string) (*Host, error) {
	h, ok := s.hosts[name]
	if !ok {
		return nil, nil
	}
	return &h, nil
}
func (s *hostMap) UpdateDDNSHost(_ context.Context, h Host) error { s.hosts[h.Name] = h; return nil }
func (s *hostMap) DeleteDDNSHost(_ context.Context, h Host) error {
	delete(s.hosts, h.Name)
	return nil
}

type recordMap map[string][]Record

func (r recordMap) Connect(context.Context, Entry, bool) (ZoneRef, error) { return "42", nil }
func (r recordMap) Records(_ context.Context, e Entry, name string) ([]Record, error) {
	return r[name+"."+e.Zone()], nil
}
func (r recordMap) CreateRecord(_ context.Context, e Entry, name string, v Record) error {
	k := name + "." + e.Zone()
	r[k] = append(r[k], v)
	return nil
}
func (r recordMap) DeleteRecord(_ context.Context, e Entry, name string, v Record) error {
	k := name + "." + e.Zone()
	for i, row := range r[k] {
		if row == v {
			r[k] = append(r[k][:i], r[k][i+1:]...)
			break
		}
	}
	return nil
}

func TestRetargetKeepsOldDNSUntilCleanupAndCanRollback(t *testing.T) {
	ctx := context.Background()
	node := util.New()
	a := Entry{ID: util.New(), Provider: Dynv6, Domain: "v6.rocks", Subdomain: "first"}
	b := Entry{ID: util.New(), Provider: Dynv6, Domain: "dynv6.com", Subdomain: "second"}
	st := &hostMap{memoryStore: &memoryStore{entries: map[util.UUID]Entry{a.ID: a, b.ID: b}}, hosts: map[string]Host{}}
	s := New(st)
	records := recordMap{}
	s.providers[Dynv6] = records
	old := &Installation{EntryID: a.ID, Subdomain: "silver", IPMode: "v4", IPv4: "8.8.8.8"}
	next := &Installation{EntryID: b.ID, Subdomain: "golden", IPMode: "v6", IPv6: "2606:4700:4700::1111"}
	if err := s.Publish(ctx, node, old); err != nil {
		t.Fatal(err)
	}
	for _, rollback := range []bool{true, false} {
		if err := s.Reconcile(ctx, node, next, old); err != nil {
			t.Fatal(err)
		}
		if len(records["silver.first.v6.rocks"]) != 1 || len(records["golden.second.dynv6.com"]) != 1 {
			t.Fatal("old address removed before apply")
		}
		if rollback {
			if err := s.Reconcile(ctx, node, old, next); err != nil {
				t.Fatal(err)
			}
			if err := s.Remove(ctx, node, next); err != nil {
				t.Fatal(err)
			}
			if len(records["silver.first.v6.rocks"]) != 1 || len(records["golden.second.dynv6.com"]) != 0 {
				t.Fatal("rollback did not preserve old address")
			}
		} else {
			if err := s.Remove(ctx, node, old); err != nil {
				t.Fatal(err)
			}
			if len(records["silver.first.v6.rocks"]) != 0 || len(records["golden.second.dynv6.com"]) != 1 {
				t.Fatal("cleanup removed wrong address")
			}
		}
	}
}
