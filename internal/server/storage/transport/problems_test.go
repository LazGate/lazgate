package transport

import (
	"context"
	"database/sql"
	"fmt"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/common/problems"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"
)

func TestProblemLifecycle(t *testing.T) {
	_, st := newTestStores(t)
	testProblemLifecycle(t, st)
}

func testProblemLifecycle(t *testing.T, st *Store) {
	ctx := context.Background()
	report := problems.Observation{Key: "task:test", Kind: problems.Background, Subject: "cleanup", Detail: "password=secret"}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := st.ReportProblem(ctx, report); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	items, _, err := st.ListProblems(ctx, problems.Active, 0)
	if err != nil || len(items) != 1 || items[0].Count != 20 || items[0].Detail != "<redacted>" {
		t.Fatalf("repeats: %+v %v", items, err)
	}
	if err := st.ResolveProblem(ctx, report.Key, "task_succeeded"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReportProblem(ctx, report); err != nil {
		t.Fatal(err)
	}
	items, _, err = st.ListProblems(ctx, "", 0)
	if err != nil || len(items) != 2 || items[0].State != problems.Active {
		t.Fatalf("new episode: %+v %v", items, err)
	}
	if err := st.CloseProblem(ctx, items[0].ID, "owner"); err != nil {
		t.Fatal(err)
	}
	if err := st.CleanupProblems(ctx, time.Now().Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	items, _, err = st.ListProblems(ctx, "", 0)
	if err != nil || len(items) != 0 {
		t.Fatalf("retention: %+v %v", items, err)
	}
}

func TestPostgresProblemLifecycle(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("problems_%d", time.Now().UnixNano())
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
	testProblemLifecycle(t, st)
}

func TestConditionCloseSurvivesRetentionAndRestart(t *testing.T) {
	queue, st := newTestStores(t)
	ctx := context.Background()
	v := problems.Observation{Key: "vpn:test", Kind: problems.VPN, Condition: true}
	for range 3 {
		if err := st.ReportProblem(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	items, _, _ := st.ListProblems(ctx, "", 0)
	if len(items) != 1 || items[0].Count != 1 {
		t.Fatalf("condition: %+v", items)
	}
	if err := st.CloseProblem(ctx, items[0].ID, "owner"); err != nil {
		t.Fatal(err)
	}
	if err := st.CleanupProblems(ctx, time.Now().Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	st, err := New(queue, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ReportProblem(ctx, v); err != nil {
		t.Fatal(err)
	}
	items, _, _ = st.ListProblems(ctx, "", 0)
	if len(items) != 0 {
		t.Fatal("closed ongoing outage reappeared")
	}
	if err := st.ResolveProblem(ctx, v.Key, "vpn_active"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReportProblem(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err := st.CleanupProblems(ctx, time.Now().Add(100*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	items, _, _ = st.ListProblems(ctx, "", 0)
	if len(items) != 1 || items[0].State != problems.Active {
		t.Fatal("new active outage was lost")
	}
}

func TestOperationProblemsTransactionAndRollbackRecovery(t *testing.T) {
	_, st := newTestStores(t)
	ctx := context.Background()
	op := workqueue.Operation{ID: util.New(), NodeID: util.New(), NodeName: "test", State: "restore_failed", CurrentStep: "settings.rollback"}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.operationProblem(ctx, tx, op); err != nil {
		t.Fatal(err)
	}
	tx.Rollback()
	items, _, _ := st.ListProblems(ctx, "", 0)
	if len(items) != 0 {
		t.Fatal("rolled back write leaked")
	}
	for range 2 {
		tx, err = st.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.operationProblem(ctx, tx, op); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	items, _, _ = st.ListProblems(ctx, "", 0)
	if len(items) != 1 || items[0].Count != 1 {
		t.Fatal("duplicate operation observation")
	}
	op.State = "restored"
	tx, err = st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.operationProblem(ctx, tx, op); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	items, _, _ = st.ListProblems(ctx, "", 0)
	if len(items) != 1 || items[0].State != problems.Resolved {
		t.Fatalf("rollback recovery: %+v", items)
	}
}
