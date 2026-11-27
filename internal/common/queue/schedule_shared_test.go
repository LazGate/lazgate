package queue

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestSQLiteScheduleAcrossStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "queue.db")
	testScheduleAcrossStores(t, func() (*SQLStore, error) { return OpenSQLite(path) })
}

func TestPostgresScheduleAcrossStores(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("set LAZ_TEST_POSTGRES_URL")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("queue_shared_%d", time.Now().UnixNano())
	if _, err := db.Exec("create schema " + schema); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("drop schema " + schema + " cascade")
	dsn := postgresURLWithSearchPath(t, base, schema)
	testScheduleAcrossStores(t, func() (*SQLStore, error) { return OpenPostgres(dsn) })
}

func testScheduleAcrossStores(t *testing.T, open func() (*SQLStore, error)) {
	t.Helper()
	a, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	ctx := context.Background()
	actor := util.New()
	now := time.Now().Truncate(time.Millisecond)
	for i := 0; i < 20; i++ {
		if err := a.Enqueue(ctx, Message{ID: util.New(), ActorID: actor, Type: "test", AvailableAt: now, ExpirationBase: now}); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-b.OutboxWakeup():
		t.Fatal("independent stores unexpectedly share a local wake channel")
	default:
	}
	if next, err := b.NextOutboxWake(ctx, actor, ExpirationPolicy{DefaultLifetime: time.Hour}); err != nil || !next.Equal(now) {
		t.Fatalf("foreign commit not visible to schedule: %v, %v", next, err)
	}
	var wg sync.WaitGroup
	var batches [2][]Message
	var errs [2]error
	for i, st := range []*SQLStore{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			batches[i], errs[i] = st.LeasePending(ctx, actor, 10, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour})
		}()
	}
	wg.Wait()
	seen := map[util.UUID]bool{}
	for i, batch := range batches {
		if errs[i] != nil || len(batch) != 10 {
			t.Fatalf("lease %d: %d messages, %v", i, len(batch), errs[i])
		}
		for _, message := range batch {
			if seen[message.ID] {
				t.Fatal("same message leased by both stores")
			}
			seen[message.ID] = true
		}
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if next, err := reopened.NextOutboxWake(ctx, actor, ExpirationPolicy{DefaultLifetime: time.Hour}); err != nil || !next.After(now) {
		t.Fatalf("restart lost lease deadline: %v, %v", next, err)
	}
	if batch, err := reopened.LeasePending(ctx, actor, 20, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour}); err != nil || len(batch) != 0 {
		t.Fatalf("restart stole unexpired leases: %d, %v", len(batch), err)
	}
}
