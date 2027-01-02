package shoes

import (
	"context"
	"encoding/json"
	"errors"

	"golang.org/x/crypto/bcrypt"
	pb "laz/generated/nodeproto/shoes"
	agentcommon "laz/internal/agent/common"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type manifestClient interface {
	AuthManifest(context.Context, protocol.Request) (*pb.AuthManifestResponse, error)
}
type credentialRuntime struct {
	*agentcommon.CredentialRevocations
}

func newCredentialSync(st agentcommon.AuthStore, client manifestClient, kick func(context.Context, []util.UUID) error) agentcommon.CredentialSync[*pb.CredentialChange] {
	return agentcommon.CredentialSync[*pb.CredentialChange]{Store: st, Source: agentcommon.ManifestSource[*pb.CredentialChange, *pb.AuthManifestResponse]{Fetch: client.AuthManifest}, Runtime: credentialRuntime{&agentcommon.CredentialRevocations{Store: st, KickBatch: kick}}}
}
func (credentialRuntime) ApplyCredential(_ context.Context, change *pb.CredentialChange) (agentstore.AuthUser, error) {
	id, err := protocol.FromProtoUUID(change.GetConnectionId())
	if err != nil || id.IsZero() {
		return agentstore.AuthUser{}, errors.New("invalid Shoes connection ID")
	}
	hash := change.GetPayload().GetPasswordHash()
	if _, err = bcrypt.Cost([]byte(hash)); err != nil {
		return agentstore.AuthUser{}, errors.New("invalid Shoes password verifier")
	}
	meta, _ := json.Marshal(struct {
		PasswordHash string `json:"password_hash"`
	}{hash})
	return agentstore.AuthUser{ConnectionID: id, NativeAuthID: id.String(), NativeMeta: meta}, nil
}
func (credentialRuntime) RemoveCredential(context.Context, agentstore.AuthUser) error { return nil }
