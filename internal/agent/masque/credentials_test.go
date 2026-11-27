package masque

import (
	"context"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
	commonpb "laz/generated/nodeproto/agentcommon"
	pb "laz/generated/nodeproto/masque"
	"laz/internal/agent/common/localauth"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type manifestClient struct{ response *pb.AuthManifestResponse }

func (c *manifestClient) AuthManifest(context.Context, protocol.Request) (*pb.AuthManifestResponse, error) {
	return c.response, nil
}

func TestCredentialSyncAndOfflineAuthorization(t *testing.T) {
	ctx := context.Background()
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id := util.MustParse("63000000-0000-4000-8000-000000000001")
	hash, _ := bcrypt.GenerateFromPassword([]byte("test-secret"), bcrypt.MinCost)
	client := &manifestClient{response: &pb.AuthManifestResponse{Full: true, ManifestStartedAt: 100, Changes: []*pb.CredentialChange{{ConnectionId: protocol.ToProtoUUID(id), Op: commonpb.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT, Payload: &pb.Credential{PasswordHash: string(hash)}}}}}
	client.response.NodeId = protocol.ToProtoUUID(util.New())
	sync := newCredentialSync(st, client)
	for _, active := range []bool{true, false, true} {
		client.response.ManifestStartedAt++
		if active {
			client.response.Changes[0].Op = commonpb.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT
		} else {
			client.response.Changes[0].Op = commonpb.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE
		}
		cursor, err := sync.Sync(ctx, true)
		if err != nil || cursor != client.response.ManifestStartedAt {
			t.Fatal(cursor, err)
		}
		_, err = localauth.Verify(ctx, st, id.String(), "test-secret")
		if (err == nil) != active {
			t.Fatalf("active=%v err=%v", active, err)
		}
	}
	client.response.ManifestStartedAt++
	client.response.Changes[0].Payload.PasswordHash = "invalid"
	if _, err := sync.Sync(ctx, true); err == nil {
		t.Fatal("invalid hash accepted")
	}
	if _, err := localauth.Verify(ctx, st, id.String(), "test-secret"); err != nil {
		t.Fatal("failed snapshot replaced credentials", err)
	}
}
