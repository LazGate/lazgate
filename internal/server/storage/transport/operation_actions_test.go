package transport

import (
	"context"
	"fmt"
	queue "laz/internal/common/queue"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
)

func TestActionJournalSurvivesReopenWithoutDroppingActions(t *testing.T) {
	ctx := context.Background()
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "actions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	op := operations.Operation{ID: util.New(), Initiator: util.New(), Kind: "masque.install", NodeName: "VPN"}
	if err := st.ReserveBootstrap(ctx, op, "test-actions"); err != nil {
		t.Fatal(err)
	}
	retainedOutput := strings.Repeat("a", 6000) + "\n...<middle omitted>...\n" + strings.Repeat("z", 5990) + "last error"
	a := provisioning.Action{Output: retainedOutput, Truncated: true, ID: util.New(), Step: "install.bootstrap", Executor: "root", State: "running", StartedAtMS: 1}
	if err := st.RecordAction(ctx, op.ID, a); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.GetOperation(ctx, op.ID)
	if err != nil || len(got.Actions) != 1 || got.Actions[0].ExitCode != nil || got.Actions[0].Output != retainedOutput || !got.Actions[0].Truncated {
		t.Fatalf("reopen: %+v %v", got, err)
	}
	code := 42
	a.State = "failed"
	a.ExitCode = &code
	a.FinishedAtMS = 2
	if err := reopened.RecordAction(ctx, op.ID, a); err != nil {
		t.Fatal(err)
	}
	got, err = reopened.GetOperation(ctx, op.ID)
	if err != nil || len(got.Actions) != 1 || *got.Actions[0].ExitCode != 42 || got.Actions[0].Output != retainedOutput {
		t.Fatalf("completion: %+v %v", got, err)
	}
	a.Output = ""
	for i := 0; i < 502; i++ {
		a.ID = util.New()
		a.StartedAtMS = int64(i + 3)
		if err := reopened.RecordAction(ctx, op.ID, a); err != nil {
			t.Fatal(err)
		}
	}
	got, err = reopened.GetOperation(ctx, op.ID)
	if err != nil || len(got.Actions) != 503 || got.Actions[0].StartedAtMS != 1 {
		t.Fatal(fmt.Sprintf("retention: count=%d err=%v", len(got.Actions), err))
	}
	if _, err := raw.DB().Exec("update server_operations set state='done', lock_key=null, finished_at_ms=1 where id=?", op.ID); err != nil {
		t.Fatal(err)
	}
	if err := reopened.CleanupOperations(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := raw.DB().QueryRow("select count(*) from server_operation_actions").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("cleanup: %d %v", remaining, err)
	}
}
