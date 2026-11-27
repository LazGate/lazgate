package hysteria

import (
	"context"
	"testing"

	hysteriaproto "laz/generated/nodeproto/hysteria"
	protocol "laz/internal/common/protocol"
	"laz/internal/common/util"
)

func TestEditServerConfigRejectsUnconfiguredReconciler(t *testing.T) {
	command := &hysteriaproto.EditServerConfig{NodeId: protocol.ToProtoUUID(util.MustParse("6e6f6465-2d31-0000-0000-000000000000")), Revision: 42, ServerConfig: &hysteriaproto.ServerConfig{}}
	result := newConfiguration(util.UUID{}, nil).EditServerConfig(context.Background(), command)

	if result.GetStatus() != "failed" || protocol.UUIDValue(result.GetNodeId()) != util.MustParse("6e6f6465-2d31-0000-0000-000000000000") || result.GetDesiredRevision() != 42 || result.GetAppliedRevision() != 0 || result.GetError() == "" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestEditServerConfigRejectsMissingCommand(t *testing.T) {
	result := newConfiguration(util.UUID{}, nil).EditServerConfig(context.Background(), nil)
	if result.GetStatus() != "rejected" || result.GetError() == "" {
		t.Fatalf("unexpected result: %+v", result)
	}
}
