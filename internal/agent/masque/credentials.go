package masque

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/util"

	"golang.org/x/crypto/bcrypt"
	pb "laz/generated/nodeproto/masque"
	agentcommon "laz/internal/agent/common"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	masqueprotocol "laz/internal/common/protocol/masque"
)

type ManifestClient interface {
	AuthManifest(context.Context, protocol.Request) (*pb.AuthManifestResponse, error)
}

type Kicker interface {
	Kick(context.Context, util.UUID) error
}

func newCredentialSync(st agentcommon.AuthStore, client ManifestClient, kickers ...Kicker) agentcommon.CredentialSync[*pb.CredentialChange] {
	var runtime agentcommon.CredentialRuntime[*pb.CredentialChange] = credentialRuntime{}
	if len(kickers) > 0 && kickers[0] != nil {
		runtime = revokingCredentialRuntime{credentialRuntime{}, &agentcommon.CredentialRevocations{Store: st, Kick: kickers[0].Kick}}
	}
	return agentcommon.CredentialSync[*pb.CredentialChange]{Store: st, Source: agentcommon.ManifestSource[*pb.CredentialChange, *pb.AuthManifestResponse]{Fetch: client.AuthManifest}, Runtime: runtime}
}

type revokingCredentialRuntime struct {
	credentialRuntime
	*agentcommon.CredentialRevocations
}

type credentialRuntime struct{}

func (credentialRuntime) ApplyCredential(_ context.Context, change *pb.CredentialChange) (agentstore.AuthUser, error) {
	id, err := protocol.FromProtoUUID(change.GetConnectionId())
	if err != nil || id.IsZero() {
		return agentstore.AuthUser{}, errors.New("invalid MASQUE credential ID")
	}
	hash := change.GetPayload().GetPasswordHash()
	key := change.GetPayload().GetPublicKeySpki()
	if err := (masqueprotocol.Credential{PasswordHash: hash, PublicKeySPKI: key}).Validate(); err != nil {
		return agentstore.AuthUser{}, err
	}
	if len(key) > 0 {
		nativeID, err := masqueprotocol.PublicKeyID(key)
		if err != nil {
			return agentstore.AuthUser{}, err
		}
		return agentstore.AuthUser{ConnectionID: id, NativeAuthID: nativeID, NativeMeta: json.RawMessage(`{}`)}, nil
	}
	if _, err = bcrypt.Cost([]byte(hash)); err != nil {
		return agentstore.AuthUser{}, errors.New("invalid MASQUE credential hash")
	}
	meta, _ := json.Marshal(struct {
		PasswordHash string `json:"password_hash"`
	}{hash})
	return agentstore.AuthUser{ConnectionID: id, NativeAuthID: id.String(), NativeMeta: meta}, nil
}

// Cleanup is durably scheduled by the shared credential lifecycle.
func (credentialRuntime) RemoveCredential(context.Context, agentstore.AuthUser) error { return nil }
