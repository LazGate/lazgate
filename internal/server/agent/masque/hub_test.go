package masque

import (
	"context"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	masqueprotocol "laz/internal/common/protocol/masque"
	"laz/internal/common/util"
	common "laz/internal/server/agent/common"
	"testing"
)

func TestCredentialManifest(t *testing.T) {
	id := util.New()
	for _, active := range []bool{true, false} {
		change, err := credentialChange(context.Background(), common.StoredConnection[masqueprotocol.Credential]{ConnectionID: id, Active: active, Material: masqueprotocol.Credential{PasswordHash: "stored-hash"}})
		if err != nil || protocol.UUIDValue(change.GetConnectionId()) != id {
			t.Fatal(change, err)
		}
		if active && (change.Op != cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT || change.Payload.PasswordHash != "stored-hash") {
			t.Fatal(change)
		}
		if !active && (change.Op != cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE || change.Payload != nil) {
			t.Fatal(change)
		}
	}
	if _, err := credentialChange(context.Background(), common.StoredConnection[masqueprotocol.Credential]{ConnectionID: id, Active: true}); err == nil {
		t.Fatal("missing material accepted")
	}
}
