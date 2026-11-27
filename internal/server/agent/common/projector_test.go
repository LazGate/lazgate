package common

import (
	"context"
	"testing"

	protocol "laz/internal/common/protocol"
	"laz/internal/common/util"
)

func TestStoredConnectionProjectorSelectsFullAndIncrementalCredentials(t *testing.T) {
	store := &storedCredentialSource{credentials: map[util.UUID][]StoredConnection[string]{
		util.MustParse("6e6f6465-2d31-0000-0000-000000000000"): {{ConnectionID: util.MustParse("63726564-2d31-0000-0000-000000000000"), Active: true, UpdatedAtMS: 100, Material: "one"}, {ConnectionID: util.MustParse("63726564-2d32-0000-0000-000000000000"), Active: false, UpdatedAtMS: 300, Material: "two"}},
		util.MustParse("6e6f6465-2d32-0000-0000-000000000000"): {{ConnectionID: util.MustParse("63726564-2d33-0000-0000-000000000000"), Active: true, UpdatedAtMS: 400, Material: "three"}},
	}}
	projector := StoredConnectionProjector[string, string]{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), Source: store, Builder: StoredConnectionChangeBuilderFunc[string, string](func(_ context.Context, c StoredConnection[string]) (string, error) { return c.Material, nil })}
	full, err := projector.ListSyncChanges(context.Background(), Query{Full: true, PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(full) != 1 || full[0].ConnectionID != util.MustParse("63726564-2d31-0000-0000-000000000000") || full[0].Operation != protocol.OperationUpsert {
		t.Fatalf("full changes = %#v", full)
	}
	incremental, err := projector.ListSyncChanges(context.Background(), Query{SinceManifestStartedAtMS: 250, PageSize: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(incremental) != 1 || incremental[0].ConnectionID != util.MustParse("63726564-2d32-0000-0000-000000000000") || incremental[0].Operation != protocol.OperationDelete {
		t.Fatalf("incremental changes = %#v", incremental)
	}
}

type storedCredentialSource struct {
	credentials map[util.UUID][]StoredConnection[string]
}

func (s *storedCredentialSource) ListStoredConnections(_ context.Context, nodeID util.UUID, query Query) ([]StoredConnection[string], error) {
	var out []StoredConnection[string]
	for _, c := range s.credentials[nodeID] {
		if c.ConnectionID.String() > query.FromConnectionID.String() {
			out = append(out, c)
		}
	}
	return out, nil
}
