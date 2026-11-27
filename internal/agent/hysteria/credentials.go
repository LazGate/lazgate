package hysteria

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	hysteriaproto "laz/generated/nodeproto/hysteria"
	agentcommon "laz/internal/agent/common"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
)

type ManifestClient interface {
	AuthManifest(context.Context, protocol.Request) (*hysteriaproto.AuthManifestResponse, error)
}

type Kicker interface {
	Kick(context.Context, string) error
}

func newCredentialSync(st agentcommon.AuthStore, client ManifestClient, kickers ...Kicker) agentcommon.CredentialSync[*hysteriaproto.CredentialChange] {
	var kicker Kicker
	if len(kickers) > 0 {
		kicker = kickers[0]
	}
	runtime := hysteriaCredentialRuntime{NativeCredentialRevocations: &agentcommon.NativeCredentialRevocations{Store: st, Kick: func(ctx context.Context, id string) error { return kickCredential(ctx, kicker, id) }}}
	return agentcommon.CredentialSync[*hysteriaproto.CredentialChange]{Store: st, Source: agentcommon.ManifestSource[*hysteriaproto.CredentialChange, *hysteriaproto.AuthManifestResponse]{Fetch: client.AuthManifest}, Runtime: runtime}
}

type hysteriaCredentialRuntime struct {
	*agentcommon.NativeCredentialRevocations
}

func (r hysteriaCredentialRuntime) ApplyCredential(_ context.Context, change *hysteriaproto.CredentialChange) (agentstore.AuthUser, error) {
	if _, err := protocol.FromProtoUUID(change.GetConnectionId()); err != nil {
		return agentstore.AuthUser{}, err
	}
	if change.GetPayload().GetNativeAuthId() == "" {
		return agentstore.AuthUser{}, errors.New("Hysteria native auth ID is required")
	}
	return toAuthUser(change), nil
}

func (r hysteriaCredentialRuntime) RemoveCredential(context.Context, agentstore.AuthUser) error {
	return nil
}

func kickCredential(ctx context.Context, kicker Kicker, nativeAuthID string) error {
	if kicker == nil || nativeAuthID == "" {
		return nil
	}
	kickCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err := kicker.Kick(kickCtx, nativeAuthID)
	cancel()
	return err
}

func toAuthUser(snap *hysteriaproto.CredentialChange) agentstore.AuthUser {
	credential := snap.GetPayload()
	meta, _ := json.Marshal(struct {
		PasswordHash string `json:"password_hash"`
	}{credential.GetPasswordHash()})
	return agentstore.AuthUser{
		ConnectionID: protocol.UUIDValue(snap.GetConnectionId()),
		NativeAuthID: credential.GetNativeAuthId(),
		NativeMeta:   meta,
	}
}
