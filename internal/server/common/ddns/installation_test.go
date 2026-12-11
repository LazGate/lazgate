package ddns

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"laz/internal/common/util"
)

type hostMemory struct {
	*memoryStore
	host *Host
}

func (s *hostMemory) ReserveDDNSHost(_ context.Context, h Host) (Host, error) {
	if s.host == nil {
		s.host = &h
	}
	saved := *s.host
	if saved.Name != h.Name || saved.NodeID != h.NodeID || saved.EntryID != h.EntryID || saved.IPv4 != h.IPv4 || saved.IPv6 != h.IPv6 {
		return saved, ErrOccupied
	}
	return saved, nil
}
func (s *hostMemory) ReadyDDNSHost(_ context.Context, h Host) error { s.host.Ready = true; return nil }

type recordsMemory struct {
	rows           []Record
	writes         int
	failAfterWrite bool
}

func (r *recordsMemory) Connect(context.Context, Entry, bool) (ZoneRef, error)    { return "1", nil }
func (r *recordsMemory) Records(context.Context, Entry, string) ([]Record, error) { return r.rows, nil }
func (r *recordsMemory) CreateRecord(_ context.Context, _ Entry, _ string, record Record) error {
	r.writes++
	r.rows = append(r.rows, record)
	if r.failAfterWrite {
		r.failAfterWrite = false
		return errors.New("lost response")
	}
	return nil
}
func TestPublishRecoveryAndOwnership(t *testing.T) {
	ctx := context.Background()
	entry := Entry{ID: util.New(), Provider: Dynv6, Domain: "v6.rocks", Subdomain: "harbor", Token: "secret"}
	store := &hostMemory{memoryStore: &memoryStore{entries: map[util.UUID]Entry{entry.ID: entry}}}
	service := New(store)
	provider := &recordsMemory{failAfterWrite: true}
	service.providers[Dynv6] = provider
	in := &Installation{EntryID: entry.ID, Subdomain: "silver-comet", IPMode: "dual", IPv4: "8.8.8.8", IPv6: "2001:4860:4860::8888"}
	node := util.New()
	if err := service.Publish(ctx, node, in); err == nil {
		t.Fatal("expected interrupted provider write")
	}
	if !store.host.Ready || provider.writes != 1 {
		t.Fatal("ownership must precede writes")
	}
	if err := service.Publish(ctx, node, in); err != nil {
		t.Fatal(err)
	}
	if provider.writes != 2 || len(provider.rows) != 2 {
		t.Fatal("duplicated record on replay")
	}
	if err := service.Publish(ctx, node, in); err != nil || provider.writes != 2 {
		t.Fatal("replay was not idempotent", err)
	}
	if err := service.Publish(ctx, util.New(), in); !errors.Is(err, ErrOccupied) {
		t.Fatal("another node adopted hostname", err)
	}
	provider.rows = append(provider.rows, Record{"A", "1.1.1.1"})
	if err := service.Publish(ctx, node, in); !errors.Is(err, ErrPlanChanged) {
		t.Fatal("external record was overwritten", err)
	}
}
func TestPublishRejectsPreexistingRecords(t *testing.T) {
	e := Entry{ID: util.New(), Provider: Dynv6, Domain: "v6.rocks", Subdomain: "harbor"}
	st := &hostMemory{memoryStore: &memoryStore{entries: map[util.UUID]Entry{e.ID: e}}}
	s := New(st)
	p := &recordsMemory{rows: []Record{{"A", "8.8.8.8"}}}
	s.providers[Dynv6] = p
	err := s.Publish(context.Background(), util.New(), &Installation{EntryID: e.ID, Subdomain: "silver", IPMode: "v4", IPv4: "8.8.8.8"})
	if !errors.Is(err, ErrOccupied) || p.writes != 0 || st.host != nil && st.host.Ready {
		t.Fatal("adopted pre-existing record", err)
	}
}
func TestInstallationValidation(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "192.0.2.1", "::1", "fe80::1", "fc00::1", "2001:db8::1", "::ffff:8.8.8.8", "224.0.0.1", "2001:4860::1%eth0"} {
		if PublicIP(ip, !containsColon(ip)) {
			t.Fatal(ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "2001:4860::1"} {
		if !PublicIP(ip, !containsColon(ip)) {
			t.Fatal(ip)
		}
	}
	in := &Installation{EntryID: util.New(), Subdomain: "Name", IPMode: "v4", IPv4: "auto", IPv6: "bad"}
	if err := in.Validate(); err != nil || in.Subdomain != "name" || in.IPv6 != "" {
		t.Fatal(in, err)
	}
	in.IPv4 = ""
	if in.Validate() == nil {
		t.Fatal("empty selected address accepted")
	}
}
func containsColon(s string) bool {
	for _, c := range s {
		if c == ':' {
			return true
		}
	}
	return false
}

type fakeResolver map[string][]netip.Addr

func (r fakeResolver) LookupNetIP(_ context.Context, family, host string) ([]netip.Addr, error) {
	return r[family], nil
}
func TestObserveDNSRequiresAllSelectedAddresses(t *testing.T) {
	r := fakeResolver{"ip4": {netip.MustParseAddr("8.8.8.8")}, "ip6": {netip.MustParseAddr("2001:4860::1")}}
	in := &Installation{IPv4: "8.8.8.8", IPv6: "2001:4860::1"}
	if _, matched := ObserveDNS(context.Background(), r, "vpn.example", in); !matched {
		t.Fatal("matching DNS rejected")
	}
	in.IPv6 = ""
	if _, matched := ObserveDNS(context.Background(), r, "vpn.example", in); matched {
		t.Fatal("unexpected AAAA accepted")
	}
}

func TestExplicitRecordAdoption(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		allow, changed, foreign bool
	}{
		{name: "explicit", allow: true}, {name: "implicit"}, {name: "changed", allow: true, changed: true}, {name: "foreign", allow: true, foreign: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := Entry{ID: util.New(), Provider: Dynv6, Domain: "owned.example", Token: "fixture"}
			store := &hostMemory{memoryStore: &memoryStore{entries: map[util.UUID]Entry{entry.ID: entry}}}
			service := New(store)
			record := Record{"A", "8.8.8.8"}
			if tc.foreign {
				record = Record{"TXT", "external"}
			}
			provider := &recordsMemory{rows: []Record{record}}
			service.providers[Dynv6] = provider
			in := &Installation{EntryID: entry.ID, Subdomain: "vpn", IPMode: "v4", IPv4: "8.8.8.8", AdoptExisting: tc.allow, ExpectedRecords: []Record{record}}
			if tc.changed {
				in.ExpectedRecords = []Record{{"A", "1.1.1.1"}}
			}
			if tc.allow {
				p, err := service.Preview(context.Background(), in)
				if err != nil {
					t.Fatal(err)
				}
				in.PlanID = p.ID
				if tc.changed {
					provider.rows = []Record{{"A", "1.1.1.1"}}
				}
			}
			err := service.Publish(context.Background(), util.New(), in)
			if (err == nil) != (tc.allow && !tc.changed) {
				t.Fatal(err)
			}
			if provider.writes != 0 && !tc.foreign {
				t.Fatal("adoption modified provider data")
			}
		})
	}
}
