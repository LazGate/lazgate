package store

import (
	"context"
	"database/sql"
	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDDNSPlansSurviveReopenAndExcludeConcurrentOwners(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenSQLiteWithAuth(dir+"/main.db", dir+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	node := util.New()
	p := ddns.Plan{ID: util.New(), NodeID: node, EntryID: util.New(), Name: "vpn.example", Provider: ddns.Desec, Started: true, Pending: true, ObservedAt: time.Now(), Initial: []ddns.Record{{Type: "A", Value: "1.1.1.1"}}, Desired: []ddns.Record{{Type: "A", Value: "8.8.8.8"}}}
	if err = s.SaveDDNSPlan(ctx, p); err != nil {
		t.Fatal(err)
	}
	var size int
	var raw string
	if err = s.db.QueryRow("select length(id),payload from ddns_plans").Scan(&size, &raw); err != nil || size != 16 || strings.Contains(raw, "token") {
		t.Fatal(size, err)
	}
	competitor := p
	competitor.ID = util.New()
	competitor.NodeID = util.New()
	if err = s.SaveDDNSPlan(ctx, competitor); err == nil {
		t.Fatal("concurrent plan accepted")
	}
	s.Close()
	s, err = OpenSQLiteWithAuth(dir+"/main.db", dir+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.ActiveDDNSPlan(ctx, p.Name, node)
	if err != nil || got == nil || !got.Pending || got.ID != p.ID || got.Desired[0].Value != "8.8.8.8" {
		t.Fatal(got, err)
	}
	p.Done = true
	if err = s.SaveDDNSPlan(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDDNSPlan(ctx, competitor); err != nil {
		t.Fatal(err)
	}
	preview := ddns.Plan{ID: util.New(), Name: "another.example", ObservedAt: time.Now()}
	if err = s.SaveDDNSPlan(ctx, preview); err != nil {
		t.Fatal("nullable preview owner", err)
	}
}

func TestAcceptedPreviewIsNotPrunedDuringLongInstallation(t *testing.T) {
	s := openTargetSQLite(t)
	ctx := context.Background()
	p := ddns.Plan{ID: util.New(), Name: "vpn.example", ObservedAt: time.Now().Add(-time.Hour), Accepted: true}
	if err := s.SaveDDNSPlan(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveDDNSPlan(ctx, ddns.Plan{ID: util.New(), Name: "other.example", ObservedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetDDNSPlan(ctx, p.ID); err != nil {
		t.Fatal("accepted preview was removed", err)
	}
}

func TestDDNSPostgresUpgradeAndPlanRecovery(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	admin, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := strings.ToLower(util.New().String())
	if _, err = admin.Exec("create schema " + quotePostgresIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("drop schema " + quotePostgresIdentifier(schema) + " cascade")
	databaseURL := postgresURLWithSchema(t, base, schema)
	s, err := OpenPostgres(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	entry := ddns.Entry{ID: util.New(), Name: "fixture", Provider: ddns.Desec, Domain: "owned.example", ZoneID: "owned.example", Token: "fixture-only"}
	if _, err = WrapSecrets(s, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDDNS(ctx, entry, true); err != nil {
		t.Fatal(err)
	}
	host := ddns.Host{Name: "vpn.owned.example", NodeID: util.New(), EntryID: entry.ID, IPv4: "8.8.8.8"}
	if _, err = s.ReserveDDNSHost(ctx, host); err != nil {
		t.Fatal(err)
	}
	if err = s.ReadyDDNSHost(ctx, host); err != nil {
		t.Fatal(err)
	}
	// Recreate the version-2 boundary in this disposable schema, then upgrade.
	if _, err = s.db.Exec("drop table ddns_plans"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec("delete from goose_db_version where version_id=3"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = OpenPostgres(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err = WrapSecrets(s, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetDDNS(ctx, entry.ID)
	if err != nil || got.ZoneID != entry.ZoneID || got.Token != entry.Token {
		t.Fatal("entry lost", err)
	}
	binding, err := s.GetDDNSHost(ctx, host.Name)
	if err != nil || binding == nil || !binding.Ready || binding.NodeID != host.NodeID {
		t.Fatal("binding lost", err)
	}
	p := ddns.Plan{ID: util.New(), Name: host.Name, EntryID: entry.ID, NodeID: host.NodeID, Started: true, Pending: true, ObservedAt: time.Now()}
	if err = s.SaveDDNSPlan(ctx, p); err != nil {
		t.Fatal(err)
	}
	other := p
	other.ID = util.New()
	other.NodeID = util.New()
	if err = s.SaveDDNSPlan(ctx, other); err == nil {
		t.Fatal("conflicting PostgreSQL plan accepted")
	}
	restored, err := s.ActiveDDNSPlan(ctx, host.Name, host.NodeID)
	if err != nil || restored == nil || restored.ID != p.ID || !restored.Pending {
		t.Fatal(restored, err)
	}
	var typ string
	if err = s.db.QueryRow("select pg_typeof(id)::text from ddns_plans").Scan(&typ); err != nil || typ != "uuid" {
		t.Fatal(typ, err)
	}
	p.Done = true
	if err = s.SaveDDNSPlan(ctx, p); err != nil {
		t.Fatal(err)
	}
	preview := ddns.Plan{ID: util.New(), Name: "preview.owned.example", ObservedAt: time.Now()}
	if err = s.SaveDDNSPlan(ctx, preview); err != nil {
		t.Fatal(err)
	}
}
