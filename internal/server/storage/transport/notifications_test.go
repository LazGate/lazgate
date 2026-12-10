package transport

import (
	"context"
	"database/sql"
	"fmt"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/notifications"
	"laz/internal/server/common/problems"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestNotificationsLifecycleAndPersonalReads(t *testing.T) {
	q, s := newTestStores(t)
	testNotificationsLifecycle(t, q, s)
}
func testNotificationsLifecycle(t *testing.T, q *queue.SQLStore, s *Store) {
	ctx := context.Background()
	a, b := util.New(), util.New()
	s.SetOperationRecipients(func() []util.UUID { return []util.UUID{a, b} })
	v := problems.Observation{Key: "node:offline", Kind: problems.Connection, Subject: "node", NodeID: util.New(), Condition: true}
	for range 3 {
		if err := s.ReportProblem(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	page, e := s.ListNotifications(ctx, a, false, 0)
	if e != nil || len(page.Items) != 1 || page.Unread != 1 {
		t.Fatal(page, e)
	}
	n := page.Items[0]
	if n.Phase != notifications.Opened {
		t.Fatal(n)
	}
	for _, id := range []util.UUID{a, b} {
		events, e := collectDeliveredEvents(s, "admin:"+id.String(), 10)
		if e != nil || len(events) != 1 || events[0].Type != "notifications.changed" || events[0].Message != "" {
			t.Fatal(events, e)
		}
	}
	if e = s.ReadNotifications(ctx, a, n.ID); e != nil {
		t.Fatal(e)
	}
	reopened, e := New(q, "")
	if e != nil {
		t.Fatal(e)
	}
	page, e = reopened.ListNotifications(ctx, a, true, 0)
	if e != nil || page.Unread != 0 || len(page.Items) != 0 {
		t.Fatal(page, e)
	}
	page, e = reopened.ListNotifications(ctx, b, true, 0)
	if e != nil || page.Unread != 1 {
		t.Fatal(page, e)
	}
	if e = s.CloseProblem(ctx, n.ProblemID, "owner"); e != nil {
		t.Fatal(e)
	}
	if e = s.ResolveProblem(ctx, v.Key, "connection_restored"); e != nil {
		t.Fatal(e)
	}
	if e = s.ResolveProblem(ctx, v.Key, "connection_restored"); e != nil {
		t.Fatal(e)
	}
	page, e = s.ListNotifications(ctx, b, false, 0)
	if e != nil || len(page.Items) != 2 || page.Unread != 2 {
		t.Fatal(page, e)
	}
	found := false
	for _, item := range page.Items {
		found = found || item.Phase == notifications.Resolved
	}
	if !found {
		t.Fatal(page)
	}
	if e = s.ReadNotifications(ctx, b, util.UUID{}); e != nil {
		t.Fatal(e)
	}
	page, e = s.ListNotifications(ctx, b, true, 0)
	if e != nil || page.Unread != 0 {
		t.Fatal(page, e)
	}
	if e = s.ReportProblem(ctx, v); e != nil {
		t.Fatal(e)
	}
	page, e = s.ListNotifications(ctx, b, true, 0)
	if e != nil || page.Unread != 1 {
		t.Fatal(page, e)
	}
	if e = s.CleanupProblems(ctx, time.Now().Add(31*24*time.Hour)); e != nil {
		t.Fatal(e)
	}
	page, e = s.ListNotifications(ctx, a, false, 0)
	if e != nil || len(page.Items) != 0 {
		t.Fatal(page, e)
	}
	var reads int
	if e = q.DB().QueryRow(`select count(*) from admin_notification_reads`).Scan(&reads); e != nil || reads != 0 {
		t.Fatal(reads, e)
	}
	if e = s.ReportProblem(ctx, v); e != nil {
		t.Fatal(e)
	}
	page, e = s.ListNotifications(ctx, a, false, 0)
	if e != nil || len(page.Items) != 0 {
		t.Fatal("TTL recreated repeated notification", page, e)
	}
}

func TestPostgresNotifications(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	db, e := sql.Open("pgx", base)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	schema := fmt.Sprintf("notifications_%d", time.Now().UnixNano())
	if _, e = db.Exec("create schema " + schema); e != nil {
		t.Fatal(e)
	}
	defer db.Exec("drop schema " + schema + " cascade")
	u, e := url.Parse(base)
	if e != nil {
		t.Fatal(e)
	}
	p := u.Query()
	p.Set("search_path", schema)
	u.RawQuery = p.Encode()
	q, e := queue.OpenPostgres(u.String())
	if e != nil {
		t.Fatal(e)
	}
	defer q.Close()
	s, e := New(q, "")
	if e != nil {
		t.Fatal(e)
	}
	testNotificationsLifecycle(t, q, s)
	testCatalogAndReleaseNotifications(t, q, s)
}

func TestNotificationsAtomicWithProblems(t *testing.T) {
	q, s := newTestStores(t)
	s.SetOperationRecipients(func() []util.UUID { return []util.UUID{util.New()} })
	if _, e := q.DB().Exec(`drop table server_events`); e != nil {
		t.Fatal(e)
	}
	if e := s.ReportProblem(context.Background(), problems.Observation{Key: "x", Kind: problems.Background}); e == nil {
		t.Fatal("expected failure")
	}
	for _, table := range []string{"server_problems", "admin_notifications"} {
		var n int
		if e := q.DB().QueryRow(`select count(*) from ` + table).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
}

func TestAvailabilityNotificationsOnlyOnChange(t *testing.T) {
	_, s := newTestStores(t)
	ctx := context.Background()
	v := problems.Observation{Key: "country:CN", Kind: problems.Availability, Subject: "CN", Condition: true}
	for _, state := range []string{"partial", "partial", "unavailable", "unavailable", "partial"} {
		v.Detail = state
		if e := s.ReportProblem(ctx, v); e != nil {
			t.Fatal(e)
		}
	}
	page, e := s.ListNotifications(ctx, util.New(), false, 0)
	if e != nil || len(page.Items) != 3 {
		t.Fatal(page, e)
	}
}
