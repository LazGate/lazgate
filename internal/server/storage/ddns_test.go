package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
)

func TestDDNSStorage(t *testing.T) {
	s := openTargetSQLite(t)
	ctx := context.Background()
	e := ddns.Entry{ID: util.New(), Name: "primary", Provider: ddns.Dynv6, Domain: "v6.rocks", Subdomain: "test", Token: "secret-test-token", ZoneID: "42", CheckedMS: 1000}
	if err := s.SaveDDNS(ctx, e, true); err == nil {
		t.Fatal("stored plaintext without encryption key")
	}
	wrapped, err := WrapSecrets(s, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	if err = wrapped.SaveDDNS(ctx, e, true); err != nil {
		t.Fatal(err)
	}
	var raw string
	var size int
	if err = s.queryRow("select token_encrypted,length(id) from ddns_entries").Scan(&raw, &size); err != nil || strings.Contains(raw, string(e.Token)) || size != 16 {
		t.Fatal("unencrypted token or non-binary UUID", err, size)
	}
	got, err := wrapped.GetDDNS(ctx, e.ID)
	if err != nil || got.Token != e.Token {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(got)
	if strings.Contains(string(encoded), "token") {
		t.Fatal("token in JSON")
	}
	items, selected, err := wrapped.ListDDNS(ctx)
	if err != nil || len(items) != 1 || items[0].Token != "" || !selected.IsZero() {
		t.Fatal(items, selected, err)
	}
	dup := e
	dup.ID = util.New()
	if err = wrapped.SaveDDNS(ctx, dup, true); !errors.Is(err, ddns.ErrDuplicate) {
		t.Fatal(err)
	}
	if err = wrapped.SetDefaultDDNS(ctx, util.New()); !errors.Is(err, ddns.ErrNotFound) {
		t.Fatal(err)
	}
	if err = wrapped.SetDefaultDDNS(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if err = wrapped.DeleteDDNS(ctx, e.ID); !errors.Is(err, ddns.ErrDefault) {
		t.Fatal(err)
	}
	e.Name = "renamed"
	e.Token = "new-secret"
	if err = wrapped.SaveDDNS(ctx, e, false); err != nil {
		t.Fatal(err)
	}
	got, err = wrapped.GetDDNS(ctx, e.ID)
	if err != nil || got.Token != "new-secret" || got.Name != "renamed" {
		t.Fatal(err)
	}
	if err = wrapped.SetDefaultDDNS(ctx, util.UUID{}); err != nil {
		t.Fatal(err)
	}
	if err = wrapped.DeleteDDNS(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	_, err = wrapped.GetDDNS(ctx, e.ID)
	if !errors.Is(err, ddns.ErrNotFound) {
		t.Fatal(err)
	}
	for _, provider := range []ddns.Provider{ddns.Desec, ddns.Cloudflare, ddns.Timeweb} {
		e.ID = util.New()
		e.Provider = provider
		e.ZoneID = ddns.ZoneRef("external-reference-" + string(provider))
		if err = wrapped.SaveDDNS(ctx, e, true); err != nil {
			t.Fatal(err)
		}
		got, err = wrapped.GetDDNS(ctx, e.ID)
		if err != nil || got.ZoneID != e.ZoneID || got.Token != e.Token {
			t.Fatal("provider reference or encrypted token not preserved", provider, err)
		}
	}
}

func TestDDNSHostReservation(t *testing.T) {
	s := openTargetSQLite(t)
	ctx := context.Background()
	wrapped, err := WrapSecrets(s, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	e := ddns.Entry{ID: util.New(), Name: "test", Provider: ddns.Dynv6, Domain: "v6.rocks", Subdomain: "harbor", Token: "secret", ZoneID: "42"}
	if err = wrapped.SaveDDNS(ctx, e, true); err != nil {
		t.Fatal(err)
	}
	var hs ddns.HostStore = wrapped
	h := ddns.Host{Name: "silver.harbor.v6.rocks", EntryID: e.ID, NodeID: util.New(), IPv4: "8.8.8.8"}
	got, err := hs.ReserveDDNSHost(ctx, h)
	if err != nil || got.Ready {
		t.Fatal(got, err)
	}
	if err = hs.ReadyDDNSHost(ctx, h); err != nil {
		t.Fatal(err)
	}
	got, err = hs.ReserveDDNSHost(ctx, h)
	if err != nil || !got.Ready {
		t.Fatal(got, err)
	}
	owner := h.NodeID
	h.NodeID = util.New()
	if _, err = hs.ReserveDDNSHost(ctx, h); !errors.Is(err, ddns.ErrOccupied) {
		t.Fatal(err)
	}
	if err = wrapped.DeleteDDNS(ctx, e.ID); err == nil {
		t.Fatal("deleted a provider used by an installation")
	}
	for _, id := range []util.UUID{owner, owner} {
		if err := wrapped.ReleaseUnregisteredDDNS(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := hs.ReserveDDNSHost(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := wrapped.ReleaseUnregisteredDDNS(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if got, err := wrapped.GetDDNSHost(ctx, h.Name); err != nil || got == nil || got.NodeID != h.NodeID {
		t.Fatal("new owner lost", got, err)
	}
}
