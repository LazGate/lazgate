package queue

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestProcessingLifecycle(t *testing.T) {
	st, err := OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	testProcessingLifecycle(t, st)
}
func testProcessingLifecycle(t *testing.T, st *SQLStore) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	actor, id := util.New(), util.New()
	var claims atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			saved, claimed, err := AcquireProcessing(ctx, st, actor, id, "command")
			if err != nil {
				t.Error(err)
				return
			}
			if claimed {
				claims.Add(1)
				if err := st.CompleteProcessing(ctx, actor, id, "command", StatusFailed, []byte("same failure"), "failed to apply"); err != nil {
					t.Error(err)
				}
			} else if saved.Status != StatusFailed || string(saved.Result) != "same failure" {
				t.Errorf("wrong replay: %+v", saved)
			}
		}()
	}
	wg.Wait()
	if claims.Load() != 1 {
		t.Fatalf("claims=%d", claims.Load())
	}
	if err := st.ReleaseProcessing(ctx, actor, id); err != nil {
		t.Fatal(err)
	}
	if claimed, err := st.BeginProcessing(ctx, actor, id, "command"); err != nil || claimed {
		t.Fatal("terminal outcome reclaimed", claimed, err)
	}

	abandoned := util.New()
	if claimed, err := st.BeginProcessing(ctx, actor, abandoned, "command"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	waitCtx, stop := context.WithTimeout(ctx, 20*time.Millisecond)
	if _, _, err := AcquireProcessing(waitCtx, st, actor, abandoned, "command"); err == nil {
		t.Fatal("processing did not wait")
	}
	stop()
	// Startup reset leaves terminal receipts intact, makes interrupted work retryable.
	if err := st.ResetProcessing(ctx); err != nil {
		t.Fatal(err)
	}
	saved, _, _ := st.GetProcessedResult(ctx, actor, abandoned)
	if saved.Status != StatusUnprocessed {
		t.Fatal(saved)
	}
	if _, claimed, err := AcquireProcessing(ctx, st, actor, abandoned, "command"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	if err := st.ReleaseProcessing(ctx, actor, abandoned); err != nil {
		t.Fatal(err)
	}
	if _, claimed, err := AcquireProcessing(ctx, st, actor, abandoned, "command"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	if err := st.CompleteProcessing(ctx, actor, abandoned, "command", StatusSucceeded, nil, ""); err != nil {
		t.Fatal(err)
	}
	saved, claimed, err := AcquireProcessing(ctx, st, actor, id, "command")
	if err != nil || claimed || saved.Status != StatusFailed {
		t.Fatal(saved, claimed, err)
	}
	// A cleanup pass must never delete processing, even with an old timestamp.
	active := util.New()
	_, err = st.BeginProcessing(ctx, actor, active, "traffic_batch")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.exec(ctx, `update transport_processed_messages set processed_at_ms=? where actor_id=? and id=?`, time.Now().Add(-30*24*time.Hour).UnixMilli(), actor, active); err != nil {
		t.Fatal(err)
	}
	if err := st.Cleanup(ctx, DefaultCleanupPolicy()); err != nil {
		t.Fatal(err)
	}
	if saved, found, err := st.GetProcessedResult(ctx, actor, active); err != nil || !found || saved.Status != StatusProcessing {
		t.Fatal("cleanup removed processing", saved, err)
	}
}
