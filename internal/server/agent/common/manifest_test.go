package common

import (
	"context"
	"errors"
	"reflect"
	"testing"

	commonproto "laz/generated/nodeproto/agentcommon"
	protocol "laz/internal/common/protocol"
	"laz/internal/common/util"
)

func TestManifestResponseBuilderMapsCommonResponse(t *testing.T) {
	builder := protocol.NewManifestResponseBuilder(func(values protocol.ManifestResponseValues[string]) protocol.ManifestResponseValues[string] {
		return values
	})

	empty := builder.EmptySyncResponse()
	if !reflect.DeepEqual(empty, protocol.ManifestResponseValues[string]{}) {
		t.Fatalf("unexpected empty response: %+v", empty)
	}

	failed := builder.ErrorSyncResponse(util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), true, errors.New("failed"))
	if failed.NodeID != util.MustParse("6e6f6465-2d31-0000-0000-000000000000") || !failed.Full || failed.Error != "failed" {
		t.Fatalf("unexpected error response: %+v", failed)
	}

	built := builder.BuildSyncResponse(util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), protocol.Response[string]{
		ManifestStartedAtMS: 123,
		Full:                true,
		Changes: []protocol.Change[string]{
			{ConnectionID: util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000"), Payload: "first"},
			{ConnectionID: util.MustParse("636f6e6e-6563-7469-6f6e-2d3200000000"), Payload: "second"},
		},
	})
	if built.NodeID != util.MustParse("6e6f6465-2d31-0000-0000-000000000000") || built.ManifestStartedAtMS != 123 || !built.Full || !reflect.DeepEqual(built.Changes, []string{"first", "second"}) || built.Error != "" {
		t.Fatalf("unexpected built response: %+v", built)
	}
}

func TestNewStoredManifestHandlerWiresCommonFlow(t *testing.T) {
	builder := protocol.NewManifestResponseBuilder(func(values protocol.ManifestResponseValues[string]) protocol.ManifestResponseValues[string] {
		return values
	})
	handler := NewStoredManifestHandler(
		func(_ context.Context, nodeID util.UUID, query Query) ([]StoredConnection[string], error) {
			if nodeID != util.MustParse("6e6f6465-2d31-0000-0000-000000000000") || !query.FromConnectionID.IsZero() {
				t.Fatalf("unexpected source query: node=%q from=%q", nodeID, query.FromConnectionID)
			}
			return []StoredConnection[string]{{ConnectionID: util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000"), Active: true, UpdatedAtMS: 10, Material: "material"}}, nil
		},
		func(_ context.Context, connection StoredConnection[string]) (string, error) {
			return connection.Material, nil
		},
		builder,
	)
	response := handler.BuildAuthManifestResponse(context.Background(), &commonproto.AuthManifestRequest{NodeId: protocol.ToProtoUUID(util.MustParse("6e6f6465-2d31-0000-0000-000000000000")), Full: true, PageSize: 10})
	if response.NodeID != util.MustParse("6e6f6465-2d31-0000-0000-000000000000") || !response.Full || !reflect.DeepEqual(response.Changes, []string{"material"}) || response.ManifestStartedAtMS == 0 {
		t.Fatalf("unexpected stored manifest response: %+v", response)
	}
}
