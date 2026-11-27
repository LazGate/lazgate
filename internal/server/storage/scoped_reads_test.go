package store

import (
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

func TestScopedReads(t *testing.T) { testScopedReads(t, openTargetSQLite(t)) }
func TestPostgresScopedReads(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := util.New().String()
	if _, err = db.Exec("create schema " + quotePostgresIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("drop schema " + quotePostgresIdentifier(schema) + " cascade")
	s, err := OpenPostgres(postgresURLWithSchema(t, base, schema))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testScopedReads(t, s)
}

func testScopedReads(t *testing.T, s *SQLStore) {
	t.Helper()
	if err := s.InitializeTelemetry("UTC"); err != nil {
		t.Fatal(err)
	}
	secure, err := WrapSecrets(s, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	a := mustCreateUser(t, s, "scoped-a")
	b := mustCreateUser(t, s, "scoped-b")
	n := mustCreateNode(t, s, model.NodeTypeNativeHy2, "scoped-node")
	inst, err := secure.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.50", SSHKey: "private-key"})
	if err != nil {
		t.Fatal(err)
	}
	var ca, cb model.ConnectionBundle
	ca, err = secure.CreateConnectionBundle(testHysteriaBundle(a.ID, n.ID, "Phone"))
	if err != nil {
		t.Fatal(err)
	}
	cb, err = secure.CreateConnectionBundle(testHysteriaBundle(b.ID, n.ID, "Other"))
	if err != nil {
		t.Fatal(err)
	}
	summary, err := secure.Summary(a.ID)
	if err != nil || len(summary.Connections) != 1 || len(summary.Configs) != 1 || summary.Configs[0].ConnectionID != ca.Connection.ID {
		t.Fatalf("summary: %+v %v", summary, err)
	}
	// A corrupt secret belonging to another entity must not affect a scoped read.
	if _, err = s.exec(`update issued_configs set config_encrypted='invalid' where connection_id=?`, cb.Connection.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = secure.Summary(a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.exec(`update node_instances set ssh_key='invalid' where id=?`, inst.ID); err != nil {
		t.Fatal(err)
	}
	states, err := secure.ListNodeInstanceStates()
	if err != nil || len(states) != 1 || states[0].SSHKey != "" || !states[0].CreatedAt.Equal(inst.CreatedAt) {
		t.Fatalf("states: %+v %v", states, err)
	}
	views, err := secure.ListActiveNodeInstanceViews()
	if err != nil || len(views) != 1 || views[0].Host != "192.0.2.50" || views[0].SSHKey != "" {
		t.Fatalf("views: %+v %v", views, err)
	}
	portal, err := s.CreateUserPortalToken(model.UserPortalToken{UserID: a.ID, Token: token.Token{1}, TokenHash: token.Token{1}.Hash()})
	if err != nil {
		t.Fatal(err)
	}
	gotPortal, err := secure.ReusableUserPortalToken(a.ID, time.Now())
	if err != nil || gotPortal.ID != portal.ID {
		t.Fatal(gotPortal, err)
	}
	if _, err = secure.ReusableUserPortalToken(b.ID, time.Now()); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal(err)
	}
	sub, err := s.CreateConnectionSubscriptionToken(model.ConnectionSubscriptionToken{ConnectionID: ca.Connection.ID, Token: token.Token{2}, TokenHash: token.Token{2}.Hash()})
	if err != nil {
		t.Fatal(err)
	}
	gotSub, err := secure.GetConnectionSubscriptionToken(sub.ID)
	if err != nil || gotSub.ConnectionID != ca.Connection.ID {
		t.Fatal(gotSub, err)
	}
	if _, err = secure.GetConnectionSubscriptionToken(util.New()); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err = secure.ReusableConnectionSubscriptionToken(cb.Connection.ID, time.Now()); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal(err)
	}
	page, total, err := s.UserListPage("", "scoped-", 1, 0)
	if err != nil || total != 2 || len(page) != 1 || page[0].ConnectionCount != 1 || len(page[0].ConnectionNames) != 1 {
		t.Fatalf("page %+v %d %v", page, total, err)
	}
	page2, total, err := s.UserListPage("", "scoped-", 1, 1)
	if err != nil || total != 2 || len(page2) != 1 || page2[0].ID == page[0].ID {
		t.Fatalf("page2 %+v %d %v", page2, total, err)
	}
	if page, total, err = s.UserListPage("", "%", 50, 0); err != nil || total != 0 || len(page) != 0 {
		t.Fatalf("literal search: %+v %d %v", page, total, err)
	}
	start := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	add := func(id util.UUID, at time.Time, rx, tx int64) {
		t.Helper()
		_, _, err := s.ApplyUsageRecords(util.New(), inst.ID, []model.UsageRecord{{ConnectionID: id, FromMS: at.UnixMilli(), ToMS: at.Add(time.Minute).UnixMilli(), RXBytes: rx, TXBytes: tx}})
		if err != nil {
			t.Fatal(err)
		}
	}
	add(ca.Connection.ID, start.Add(time.Hour), 10, 20)
	add(cb.Connection.ID, start.Add(time.Hour), 30, 40)
	// Keep one report raw while the earlier report has already been rolled up.
	if _, err = s.AggregateTelemetryBatch(t.Context(), start.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	add(ca.Connection.ID, start.Add(3*time.Hour), 50, 60)
	if _, err = s.UpdateConnectionDesiredStatus(ca.Connection.ID, model.ConnectionStatusDeleted); err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"summary", "traffic", "usage"} {
		v, err := s.NodeUsageSummary(inst.ID, start.UnixMilli(), end.UnixMilli(), section)
		if err != nil || v.RXBytes != 90 || v.TXBytes != 120 {
			t.Fatalf("%s: %+v %v", section, v, err)
		}
		if section == "traffic" && len(v.Hourly) != 2 {
			t.Fatal(v)
		}
		if section == "usage" && (len(v.Users) != 2 || len(v.Users[0].Connections) != 1) {
			t.Fatal(v)
		}
	}
	u, err := s.UserTelemetry(a.ID, start.UnixMilli(), end.UnixMilli(), false)
	if err != nil || u.RXBytes != 60 || u.TXBytes != 80 || len(u.Hourly) != 0 {
		t.Fatal(u, err)
	}
	totals, err := s.UserTrafficTotalsFor(start.UnixMilli(), end.UnixMilli(), []util.UUID{a.ID})
	if err != nil || len(totals) != 1 || totals[a.ID].TodayBytes != 140 || totals[a.ID].AllTimeBytes != 140 {
		t.Fatal(totals, err)
	}
	top, err := s.DashboardTraffic(start.UnixMilli(), end.UnixMilli(), "hour", "top", 1)
	if err != nil || len(top) != 1 || top[0].UserID != a.ID || top[0].TotalBytes() != 140 {
		t.Fatal(top, err)
	}
	if _, err = s.exec(`update users set "system_user"=1 where id=?`, b.ID); err != nil {
		t.Fatal(err)
	}
	traffic, err := s.DashboardTraffic(start.UnixMilli(), end.UnixMilli(), "hour", "traffic", 10)
	if err != nil {
		t.Fatal(err)
	}
	var regular, transit int64
	for _, r := range traffic {
		if r.Transit {
			transit += r.TotalBytes()
		} else {
			regular += r.TotalBytes()
		}
		if len(r.ActiveConnections) != 0 {
			t.Fatal("unexpected connection details")
		}
	}
	if regular != 140 || transit != 70 {
		t.Fatal(regular, transit)
	}
	top, err = s.DashboardTraffic(start.UnixMilli(), end.UnixMilli(), "hour", "top", 10)
	if err != nil || len(top) != 1 || top[0].UserID != a.ID {
		t.Fatalf("system user in top: %+v %v", top, err)
	}
	if _, err = s.UpdateUserStatus(b.ID, model.UserStatusDeleted); err != nil {
		t.Fatal(err)
	}
	page, total, err = s.UserListPage(model.UserStatusDeleted, "", 50, 0)
	if err != nil || total != 1 || len(page) != 1 || page[0].ID != b.ID || page[0].ConnectionCount != 1 {
		t.Fatalf("deleted users: %+v %d %v", page, total, err)
	}
	page, total, err = s.UserListPage("", "", 50, 50)
	if err != nil || total != 1 || len(page) != 0 {
		t.Fatalf("empty page: %+v %d %v", page, total, err)
	}
	if _, err := s.exec(`update users set display_name=? where id=?`, "ИВАН", a.ID); err != nil {
		t.Fatal(err)
	}
	page, total, err = s.UserListPage("", "иван", 50, 0)
	if err != nil || total != 1 || len(page) != 1 || page[0].ID != a.ID {
		t.Fatalf("unicode search: %+v %d %v", page, total, err)
	}
}
