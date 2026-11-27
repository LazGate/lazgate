package store

import (
	"context"
	"errors"
	"testing"

	"laz/internal/common/util"
)

func TestAuthIdentityBatches(t *testing.T) {
	st := optimizedStore(t, false)
	ctx := context.Background()
	ids := make([]util.UUID, AuthIdentityBatchSize+1)
	for i := range ids {
		ids[i] = util.New()
		if err := st.UpsertAuthUser(ctx, AuthUser{ConnectionID: ids[i], NativeAuthID: ids[i].String(), NativeMeta: []byte(`{"private":"metadata"}`)}); err != nil {
			t.Fatal(err)
		}
	}
	found, err := st.GetAuthIdentities(ctx, ids[:AuthIdentityBatchSize])
	if err != nil || len(found) != AuthIdentityBatchSize {
		t.Fatalf("identities: %d %v", len(found), err)
	}
	for _, u := range found {
		if u.NativeAuthID != u.ConnectionID.String() {
			t.Fatal("incorrect native identity")
		}
	}
	if _, err := st.GetAuthIdentities(ctx, ids); err == nil {
		t.Fatal("oversized lookup accepted")
	}
	if err := st.DeleteAuthUsers(ctx, ids); err == nil {
		t.Fatal("oversized deletion accepted")
	}
	if err := st.DeleteAuthUsers(ctx, []util.UUID{ids[0], {}}); err == nil {
		t.Fatal("invalid identity accepted")
	}
	if _, err := st.GetAuthUserByConnectionID(ctx, ids[0]); err != nil {
		t.Fatal("invalid batch partially deleted data")
	}
	if err := st.DeleteAuthUsers(ctx, ids[:AuthIdentityBatchSize]); err != nil {
		t.Fatal(err)
	}
	remaining, err := st.ListAuthUserIDs(ctx)
	if err != nil || len(remaining) != 1 || remaining[0] != ids[AuthIdentityBatchSize] {
		t.Fatalf("remaining: %v %v", remaining, err)
	}
	if _, err := st.GetAuthUserByConnectionID(ctx, ids[0]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("not deleted: %v", err)
	}
	if err := st.DeleteAuthUsers(ctx, nil); err != nil {
		t.Fatal(err)
	}
}
