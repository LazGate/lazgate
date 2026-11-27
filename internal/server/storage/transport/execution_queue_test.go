package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/storage/securequeue"
	"net/url"
	"os"
	"testing"
	"time"
)

func TestExecutionQueueLifecycle(t *testing.T) {
	q, st := newTestStores(t)
	testExecutionQueueLifecycle(t, q, st)
}

func testExecutionQueueLifecycle(t *testing.T, q queue.Store, st *Store) {
	ctx := context.Background()
	now := time.Now()
	nodeID := util.New()
	msg := operations.NewAuthRefreshMessage(operations.AuthRefreshPayload{NodeID: nodeID})
	if err := q.Enqueue(ctx, msg); err != nil {
		t.Fatal(err)
	}
	get := func() operations.ExecutionTask {
		t.Helper()
		items, more, err := st.ListExecutionQueue(ctx, 0)
		if err != nil || more || len(items) != 1 {
			t.Fatalf("%+v %v %v", items, more, err)
		}
		return items[0]
	}
	if v := get(); v.NodeID != nodeID || v.Attempts != 0 || v.State != operations.ExecutionWaiting || !v.OperationID.IsZero() {
		t.Fatal(v)
	}
	leased, err := q.LeasePending(ctx, queue.ServerActorID, 10, time.Minute, operations.ExpirationPolicy())
	if err != nil || len(leased) != 1 {
		t.Fatal(err)
	}
	if v := get(); v.Attempts != 1 || v.State != operations.ExecutionRunning || v.NextAttemptMS != 0 {
		t.Fatal(v)
	}
	if err := st.Complete(ctx, leased[0], operations.Result{Status: queue.StatusPending, RetryAt: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if v := get(); v.WaitReason != operations.WaitSync || v.State != operations.ExecutionWaiting || v.LastError != "" {
		t.Fatal(v)
	}
	if err := q.MarkFailed(ctx, msg.ID, "password=private", now.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if v := get(); v.State != operations.ExecutionRetry || v.LastError != "<redacted>" {
		t.Fatal(v)
	}
	_, err = q.LeasePending(ctx, queue.ServerActorID, 10, time.Minute, operations.ExpirationPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if get().Attempts != 2 {
		t.Fatal("attempt counter")
	}
	if err := q.MarkApplied(ctx, msg.ID, nil); err != nil {
		t.Fatal(err)
	}
	items, _, err := st.ListExecutionQueue(ctx, 0)
	if err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
}

func TestEncryptedExecutionQueue(t *testing.T) {
	const key = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	raw, err := queue.OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := New(raw, key)
	if err != nil {
		t.Fatal(err)
	}
	q, err := securequeue.WrapSecrets(raw, key)
	if err != nil {
		t.Fatal(err)
	}
	testExecutionQueueLifecycle(t, q, st)
}

func TestPostgresExecutionQueue(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("execution_queue_%d", time.Now().UnixNano())
	if _, err = db.Exec("create schema " + schema); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("drop schema " + schema + " cascade")
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	params := u.Query()
	params.Set("search_path", schema)
	u.RawQuery = params.Encode()
	q, err := queue.OpenPostgres(u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	st, err := New(q, "")
	if err != nil {
		t.Fatal(err)
	}
	testExecutionQueueLifecycle(t, q, st)
}

func TestExecutionQueueFiltersAndPagination(t *testing.T) {
	q, st := newTestStores(t)
	ctx := context.Background()
	now := time.Now()
	for _, status := range []queue.Status{queue.StatusApplied, queue.StatusFailed, queue.StatusExpired, queue.StatusAcked, queue.StatusSuperseded} {
		if err := q.Enqueue(ctx, queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: operations.RestartVPN, Status: status, ExpirationBase: now}); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []queue.Message{
		{ID: util.New(), ActorID: queue.ServerActorID, Type: operations.RestartVPN, ExpirationBase: now.Add(-2 * time.Hour)},
		{ID: util.New(), ActorID: util.New(), Type: operations.RestartVPN, ExpirationBase: now},
		{ID: util.New(), ActorID: queue.ServerActorID, Type: "traffic", ExpirationBase: now},
	} {
		if err := q.Enqueue(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	items, _, err := st.ListExecutionQueue(ctx, 0)
	if err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
	for range 51 {
		if err := q.Enqueue(ctx, operations.NewAuthRefreshMessage(operations.AuthRefreshPayload{NodeID: util.New()})); err != nil {
			t.Fatal(err)
		}
	}
	items, more, err := st.ListExecutionQueue(ctx, 0)
	if err != nil || !more || len(items) != 50 {
		t.Fatal(len(items), more, err)
	}
	last, more, err := st.ListExecutionQueue(ctx, 50)
	if err != nil || more || len(last) != 1 {
		t.Fatal(last, more, err)
	}
	for _, item := range items {
		if item.ID == last[0].ID {
			t.Fatal("pagination duplicate")
		}
	}
}

func TestExecutionQueueOperationLinkAndPrivacy(t *testing.T) {
	_, st := newTestStores(t)
	ctx := context.Background()
	nodeID, opID := util.New(), util.New()
	msg := operations.RestartPayload{ID: util.New(), NodeID: nodeID}.Message()
	msg.Payload = []byte(`{"password":"not-for-ui"}`)
	if err := st.StartOperation(ctx, operations.Operation{ID: opID, NodeID: nodeID, NodeName: "test-node", Kind: "hysteria2.restart", Initiator: util.New()}, "node:"+nodeID.String(), msg); err != nil {
		t.Fatal(err)
	}
	items, _, err := st.ListExecutionQueue(ctx, 0)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	if items[0].OperationID != opID || items[0].NodeID != nodeID || items[0].NodeName != "test-node" {
		t.Fatal(items)
	}
	raw, _ := json.Marshal(items)
	var values []map[string]any
	_ = json.Unmarshal(raw, &values)
	if _, ok := values[0]["payload"]; ok {
		t.Fatal("payload leak")
	}
}
