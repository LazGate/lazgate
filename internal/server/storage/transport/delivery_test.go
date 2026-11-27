package transport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/server/common/model"
)

func TestPostgresEventDelivery(t *testing.T) {
	dsn := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set LAZ_TEST_POSTGRES_URL")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("delivery_%d", time.Now().UnixNano())
	if _, err := db.Exec("create schema " + schema); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("drop schema " + schema + " cascade")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	q, err := queue.OpenPostgres(u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	s, err := New(q, "")
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.CreateEvent(model.Event{Topic: "admin:one", Type: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	failure := errors.New("write failed")
	if err := s.DeliverPending(ctx, e.Topic, 1, func(model.Event) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	var count atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.DeliverPending(ctx, e.Topic, 1, func(model.Event) error { count.Add(1); time.Sleep(20 * time.Millisecond); return nil }); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal("duplicate delivery", count.Load())
	}
}

func TestDeliveryFailureAndCompetingConnections(t *testing.T) {
	path := t.TempDir() + "/events.db"
	q, err := queue.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	first, err := New(q, "")
	if err != nil {
		t.Fatal(err)
	}
	q2, err := queue.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer q2.Close()
	second, err := New(q2, "")
	if err != nil {
		t.Fatal(err)
	}
	event, err := first.CreateEvent(model.Event{Topic: "admin:one", Type: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := second.DeliverPending(ctx, "admin:two", 10, func(model.Event) error {
		t.Fatal("another administrator received a pending event")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("flush failed")
	if err := first.DeliverPending(ctx, event.Topic, 1, func(model.Event) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	var count atomic.Int32
	var wg sync.WaitGroup
	for _, st := range []*Store{first, second} {
		wg.Add(1)
		go func(s *Store) {
			defer wg.Done()
			if err := s.DeliverPending(ctx, event.Topic, 10, func(model.Event) error { count.Add(1); time.Sleep(10 * time.Millisecond); return nil }); err != nil {
				t.Error(err)
			}
		}(st)
	}
	wg.Wait()
	if count.Load() != 1 {
		t.Fatal("duplicate delivery", count.Load())
	}
	var status string
	var delivered int64
	if err := q.DB().QueryRow(`select status,delivered_at_ms from server_events where id=?`, event.ID).Scan(&status, &delivered); err != nil || status != "delivered" || delivered == 0 {
		t.Fatal(status, delivered, err)
	}
	if err := first.DeliverPending(ctx, "admin:two", 10, func(model.Event) error { t.Fatal("wrong recipient"); return nil }); err != nil {
		t.Fatal(err)
	}
}
func TestDeliveredRetentionStartsAtDelivery(t *testing.T) {
	q, err := queue.OpenSQLite(t.TempDir() + "/events.db")
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	s, err := New(q, "")
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.CreateEvent(model.Event{Topic: "client:u", Type: "test", CreatedAtMS: time.Now().Add(-time.Hour).UnixMilli(), ExpiresAtMS: time.Now().Add(time.Hour).UnixMilli()})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeliverPending(context.Background(), e.Topic, 1, func(model.Event) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := s.Cleanup(context.Background(), DefaultCleanupPolicy()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := q.DB().QueryRow(`select count(*) from server_events where id=?`, e.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("recently delivered event removed", count, err)
	}
}
