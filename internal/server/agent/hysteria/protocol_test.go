package hysteria

import (
	"context"
	"testing"

	commonproto "laz/generated/nodeproto/agentcommon"
	protocol "laz/internal/common/protocol"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
)

func TestBuildHysteriaCredentialChangeUsesStoredPasswordHash(t *testing.T) {
	const passwordHash = "$2a$10$stable-password-hash"
	change, err := buildHysteriaCredentialChange(context.Background(), agentprotocol.StoredConnection[string]{
		ConnectionID: util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000"),
		Active:       true,
		Material:     passwordHash,
	})
	if err != nil {
		t.Fatal(err)
	}
	if protocol.UUIDValue(change.GetConnectionId()) != util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000") || change.GetOp() != commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT {
		t.Fatalf("unexpected credential change: %+v", change)
	}
	if change.GetPayload().GetPasswordHash() != passwordHash {
		t.Fatalf("manifest changed stored password hash: got %q want %q", change.GetPayload().GetPasswordHash(), passwordHash)
	}
}
