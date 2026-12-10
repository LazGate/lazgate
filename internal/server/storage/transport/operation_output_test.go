package transport

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
)

func TestJournalBatchCommitReplayDownloadAndRetention(t *testing.T) {
	ctx := context.Background()
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "journal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	op := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: util.New(), Kind: "release.vps"}
	msg := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: operations.ReleaseObserve, Payload: []byte(`{}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err = st.StartOperation(ctx, op, "journal-test", msg); err != nil {
		t.Fatal(err)
	}
	action := provisioning.Action{FullOutput: true, ID: util.New(), Step: operations.ReleaseObserve, State: "running", StartedAtMS: 1, Output: "preview"}
	expected := ""
	for i := int64(1); i <= 5; i++ {
		if i == 5 {
			action.State = "done"
		}
		output := strings.Repeat(string(rune('a'+i)), 16000)
		expected += output
		batch := provisioning.ActionBatch{Through: i, Events: []provisioning.ActionEvent{{Sequence: i, Action: action, Output: output}}}
		if err = st.RecordActionBatch(ctx, msg.ID, op.ID, batch); err != nil {
			t.Fatal(err)
		}
		// Simulate a lost host acknowledgement and a new process with the same DB.
		reopened, e := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
		if e != nil {
			t.Fatal(e)
		}
		if e = reopened.RecordActionBatch(ctx, msg.ID, op.ID, batch); e != nil {
			t.Fatal(e)
		}
	}
	oldAction := action
	oldAction.State = "running"
	if err = st.RecordActionBatch(ctx, msg.ID, op.ID, provisioning.ActionBatch{Through: 1, Events: []provisioning.ActionEvent{{Sequence: 1, Action: oldAction, Output: strings.Repeat("b", 16000)}}}); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err = st.WriteActionOutput(ctx, op.ID, action.ID, &output); err != nil || output.String() != expected {
		t.Fatalf("full output lost/duplicated: %d %v", output.Len(), err)
	}
	got, err := st.GetOperation(ctx, op.ID)
	if err != nil || len(got.Actions) != 1 || !got.Actions[0].FullOutput || got.Actions[0].State != "done" {
		t.Fatalf("missing full-output availability: %+v %v", got, err)
	}
	if err = st.WriteActionOutput(ctx, util.New(), action.ID, &bytes.Buffer{}); err == nil {
		t.Fatal("cross-operation download accepted")
	}
	// The first event of an invalid page must also roll back.
	bad := provisioning.ActionBatch{Through: 8, Events: []provisioning.ActionEvent{{Sequence: 6, Action: action, Output: "rollback"}, {Sequence: 8, Action: action, Output: "gap"}}}
	if err = st.RecordActionBatch(ctx, msg.ID, op.ID, bad); err == nil {
		t.Fatal("gap accepted")
	}
	var cursor int64
	if err = raw.DB().QueryRow("select sequence from server_operation_journal_cursors where operation_id=?", op.ID).Scan(&cursor); err != nil || cursor != 5 {
		t.Fatalf("partial page committed: %d %v", cursor, err)
	}
	for i, label := range []string{"psk=", "api_key=", "Cookie: ", "passwd="} {
		sequence := int64(6 + i)
		batch := provisioning.ActionBatch{Through: sequence, Events: []provisioning.ActionEvent{{Sequence: sequence, Action: action, Output: label + "fixture-sensitive-value"}}}
		if err = st.RecordActionBatch(ctx, msg.ID, op.ID, batch); err != nil {
			t.Fatal(err)
		}
		if err = st.RecordActionBatch(ctx, msg.ID, op.ID, batch); err != nil {
			t.Fatal("masked replay rejected", err)
		}
		expected += "<redacted>"
	}
	if _, err = raw.DB().Exec("update server_operations set lock_key=null,finished_at_ms=1 where id=?", op.ID); err != nil {
		t.Fatal(err)
	}
	if err = st.CleanupOperations(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	output.Reset()
	if err = st.WriteActionOutput(ctx, op.ID, action.ID, &output); err != nil || output.String() != expected {
		t.Fatalf("release log removed by implicit retention: %v", err)
	}
}

func TestPostgresJournalWithNUL(t *testing.T) {
	dsn := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("journal_%d", time.Now().UnixNano())
	if _, err = db.Exec("create schema " + schema); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("drop schema " + schema + " cascade")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	params := u.Query()
	params.Set("search_path", schema)
	u.RawQuery = params.Encode()
	raw, err := queue.OpenPostgres(u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := New(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	op := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: util.New(), Kind: "release.vps"}
	msg := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: operations.ReleaseObserve, Payload: []byte("{}"), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err = st.StartOperation(ctx, op, op.ID.String(), msg); err != nil {
		t.Fatal(err)
	}
	action := provisioning.Action{ID: util.New(), FullOutput: true, State: "running", Output: "preview\x00text"}
	batch := provisioning.ActionBatch{Through: 1, Events: []provisioning.ActionEvent{{Sequence: 1, Action: action, Output: "first\x00last"}}}
	for range 2 {
		if err := st.RecordActionBatch(ctx, msg.ID, op.ID, batch); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := st.WriteActionOutput(ctx, op.ID, action.ID, &out); err != nil || out.String() != "first�last" {
		t.Fatal(out.String(), err)
	}
}
