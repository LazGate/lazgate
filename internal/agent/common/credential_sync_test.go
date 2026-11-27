package common

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type trackedAuthStore struct {
	*agentstore.DB
	lists, reads int
	batches      []int
}

func (s *trackedAuthStore) ListAuthUserIDs(ctx context.Context) ([]util.UUID, error) {
	s.lists++
	return s.DB.ListAuthUserIDs(ctx)
}
func (s *trackedAuthStore) GetAuthUserByConnectionID(ctx context.Context, id util.UUID) (agentstore.AuthUser, error) {
	s.reads++
	return s.DB.GetAuthUserByConnectionID(ctx, id)
}
func (s *trackedAuthStore) GetAuthIdentities(ctx context.Context, ids []util.UUID) ([]agentstore.AuthIdentity, error) {
	s.batches = append(s.batches, len(ids))
	return s.DB.GetAuthIdentities(ctx, ids)
}

type testCredentialRuntime struct{ failRemove bool }

func (*testCredentialRuntime) ApplyCredential(_ context.Context, u agentstore.AuthUser) (agentstore.AuthUser, error) {
	return u, nil
}
func (r *testCredentialRuntime) RemoveCredential(_ context.Context, u agentstore.AuthUser) error {
	if len(u.NativeMeta) != 0 {
		return errors.New("deletion loaded metadata")
	}
	if r.failRemove {
		return errors.New("native removal failed")
	}
	return nil
}

type credentialSourceFunc func(context.Context, protocol.Request) (protocol.Response[agentstore.AuthUser], error)

func (f credentialSourceFunc) FetchSyncPage(ctx context.Context, req protocol.Request) (protocol.Response[agentstore.AuthUser], error) {
	return f(ctx, req)
}

func authTestStore(t *testing.T, count int) (*trackedAuthStore, []util.UUID) {
	t.Helper()
	db, err := agentstore.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ids := make([]util.UUID, count)
	for i := range ids {
		ids[i] = util.New()
		if err := db.UpsertAuthUser(context.Background(), agentstore.AuthUser{ConnectionID: ids[i], NativeAuthID: ids[i].String(), NativeMeta: []byte(`{"secret":"not needed for deletion"}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetState(context.Background(), AuthSyncCursorKey, "100"); err != nil {
		t.Fatal(err)
	}
	return &trackedAuthStore{DB: db}, ids
}

func TestCredentialSyncScopedReads(t *testing.T) {
	ctx := context.Background()
	st, ids := authTestStore(t, 1201)
	syncer := CredentialSync[agentstore.AuthUser]{Store: st, Runtime: &testCredentialRuntime{}}
	pass, err := syncer.BeginSyncPass(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := pass.ApplySyncChange(ctx, protocol.Change[agentstore.AuthUser]{ConnectionID: ids[0], Operation: protocol.OperationDelete}); err != nil {
		t.Fatal(err)
	}
	if err := pass.FinishSyncPass(ctx, PassResult{}); err != nil {
		t.Fatal(err)
	}
	if st.lists != 0 || st.reads != 0 || len(st.batches) != 1 || st.batches[0] != 1 {
		t.Fatalf("incremental reads: %+v", st)
	}
	st.batches = nil
	pass, err = syncer.BeginSyncPass(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	keep := agentstore.AuthUser{ConnectionID: ids[1], NativeAuthID: ids[1].String(), NativeMeta: []byte(`{}`)}
	if err := pass.ApplySyncChange(ctx, protocol.Change[agentstore.AuthUser]{ConnectionID: ids[1], Operation: protocol.OperationUpsert, Payload: keep}); err != nil {
		t.Fatal(err)
	}
	if err := pass.FinishSyncPass(ctx, PassResult{}); err != nil {
		t.Fatal(err)
	}
	if st.lists != 1 || st.reads != 0 || len(st.batches) != 3 || st.batches[0] != 500 || st.batches[1] != 500 || st.batches[2] != 199 {
		t.Fatalf("full reads: %+v", st)
	}
	remaining, err := st.DB.ListAuthUserIDs(ctx)
	if err != nil || len(remaining) != 1 || remaining[0] != keep.ConnectionID {
		t.Fatalf("remaining: %v %v", remaining, err)
	}
}

func TestCredentialSnapshotInterruptedAndRetried(t *testing.T) {
	ctx := context.Background()
	st, old := authTestStore(t, 2)
	id := util.New()
	u := agentstore.AuthUser{ConnectionID: id, NativeAuthID: id.String(), NativeMeta: []byte(`{}`)}
	calls := 0
	source := credentialSourceFunc(func(_ context.Context, req protocol.Request) (protocol.Response[agentstore.AuthUser], error) {
		calls++
		if calls == 2 {
			return protocol.Response[agentstore.AuthUser]{}, errors.New("connection lost")
		}
		r := protocol.Response[agentstore.AuthUser]{Full: true, ManifestStartedAtMS: 200}
		if req.FromConnectionID.IsZero() {
			r.Changes = []protocol.Change[agentstore.AuthUser]{{ConnectionID: id, Operation: protocol.OperationUpsert, Payload: u}}
		}
		return r, nil
	})
	syncer := CredentialSync[agentstore.AuthUser]{Store: st, Runtime: &testCredentialRuntime{}, Source: source}
	engine := Engine[agentstore.AuthUser]{PageSize: 1, CursorKey: AuthSyncCursorKey, Cursors: authCursor{st}, Source: source, Applier: syncer}
	if err := engine.Run(ctx, true); err == nil {
		t.Fatal("expected interrupted page")
	}
	for _, id := range old {
		if _, err := st.DB.GetAuthUserByConnectionID(ctx, id); err != nil {
			t.Fatalf("deleted before complete snapshot: %v", err)
		}
	}
	if cursor, _ := st.GetState(ctx, AuthSyncCursorKey); cursor != "100" {
		t.Fatal("cursor advanced after interruption")
	}
	if err := engine.Run(ctx, true); err != nil {
		t.Fatal(err)
	}
	if cursor, _ := st.GetState(ctx, AuthSyncCursorKey); cursor != "200" {
		t.Fatal("cursor not advanced after retry")
	}
	remaining, _ := st.DB.ListAuthUserIDs(ctx)
	if len(remaining) != 1 || remaining[0] != id {
		t.Fatalf("retry result: %v", remaining)
	}
}
