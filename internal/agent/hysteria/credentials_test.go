package hysteria

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	commonproto "laz/generated/nodeproto/agentcommon"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	agentcommon "laz/internal/agent/common"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type memoryStore struct {
	state     map[string]string
	users     map[util.UUID]agentstore.AuthUser
	failApply bool
}

func (m *memoryStore) GetState(_ context.Context, key string) (string, error) {
	v, ok := m.state[key]
	if !ok {
		return "", agentstore.ErrNotFound
	}
	return v, nil
}
func (m *memoryStore) SetState(_ context.Context, key, value string) error {
	m.state[key] = value
	return nil
}
func (m *memoryStore) UpsertAuthUser(_ context.Context, u agentstore.AuthUser) error {
	if m.failApply {
		return errors.New("apply failed")
	}
	m.users[u.ConnectionID] = u
	return nil
}
func (m *memoryStore) DeleteAuthUser(_ context.Context, connectionID util.UUID) error {
	if m.failApply {
		return errors.New("apply failed")
	}
	delete(m.users, connectionID)
	return nil
}
func (m *memoryStore) ListAuthUserIDs(context.Context) ([]util.UUID, error) {
	out := make([]util.UUID, 0, len(m.users))
	for id := range m.users {
		out = append(out, id)
	}
	return out, nil
}
func (m *memoryStore) GetAuthUserByConnectionID(_ context.Context, id util.UUID) (agentstore.AuthUser, error) {
	u, ok := m.users[id]
	if !ok {
		return u, agentstore.ErrNotFound
	}
	return u, nil
}
func (m *memoryStore) GetAuthIdentities(_ context.Context, ids []util.UUID) ([]agentstore.AuthIdentity, error) {
	var out []agentstore.AuthIdentity
	for _, id := range ids {
		if u, ok := m.users[id]; ok {
			out = append(out, agentstore.AuthIdentity{ConnectionID: id, NativeAuthID: u.NativeAuthID})
		}
	}
	return out, nil
}
func (m *memoryStore) DeleteAuthUsers(ctx context.Context, ids []util.UUID) error {
	for _, id := range ids {
		if err := m.DeleteAuthUser(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

type fakeClient struct {
	manifest *hysteriaproto.AuthManifestResponse
}

type fakeKicker struct {
	credentials []string
}

type kickFunc func(context.Context, string) error

func (f kickFunc) Kick(ctx context.Context, id string) error { return f(ctx, id) }

func TestRevocationSurvivesRestart(t *testing.T) {
	for _, full := range []bool{false, true} {
		t.Run(map[bool]string{false: "incremental", true: "full"}[full], func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "state.db")
			st, err := agentstore.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { st.Close() }()
			id := util.New()
			if err := st.UpsertAuthUser(ctx, agentstore.AuthUser{ConnectionID: id, NativeAuthID: "native-id", NativeMeta: []byte(`{}`)}); err != nil {
				t.Fatal(err)
			}
			if err := st.SetState(ctx, agentcommon.AuthSyncCursorKey, "100"); err != nil {
				t.Fatal(err)
			}
			manifest := &hysteriaproto.AuthManifestResponse{NodeId: protocol.ToProtoUUID(util.New()), ManifestStartedAt: 200, Full: full}
			if !full {
				manifest.Changes = []*hysteriaproto.CredentialChange{{ConnectionId: protocol.ToProtoUUID(id), Op: commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE}}
			}
			fail := true
			calls := 0
			kicker := kickFunc(func(ctx context.Context, native string) error {
				calls++
				if native != "native-id" {
					t.Fatalf("wrong native ID: %s", native)
				}
				if _, err := st.GetAuthUserByConnectionID(ctx, id); !errors.Is(err, agentstore.ErrNotFound) {
					t.Fatalf("credential still authorized: %v", err)
				}
				if fail {
					return errors.New("kick unavailable")
				}
				return nil
			})
			if err := newCredentialSync(st, fakeClient{manifest}, kicker).RunOnce(ctx, full); err == nil {
				t.Fatal("expected kick failure")
			}
			if cursor, _ := st.GetState(ctx, agentcommon.AuthSyncCursorKey); cursor != "100" {
				t.Fatal("cursor advanced after kick failure")
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			st, err = agentstore.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			fail = false
			manifest.Changes = nil
			if err := newCredentialSync(st, fakeClient{manifest}, kicker).RunOnce(ctx, full); err != nil {
				t.Fatal(err)
			}
			if calls != 2 {
				t.Fatalf("kick attempts: %d", calls)
			}
		})
	}
}

func (f *fakeKicker) Kick(_ context.Context, connectionID string) error {
	f.credentials = append(f.credentials, connectionID)
	return nil
}

func (f fakeClient) AuthManifest(context.Context, protocol.Request) (*hysteriaproto.AuthManifestResponse, error) {
	return f.manifest, nil
}

func TestManifestDeleteKicksRemovedCredential(t *testing.T) {
	connectionID := "22222222-2222-4222-8222-222222222222"
	st := &memoryStore{
		state: map[string]string{},
		users: map[util.UUID]agentstore.AuthUser{util.MustParse(connectionID): {ConnectionID: util.MustParse(connectionID), NativeAuthID: connectionID}},
	}
	client := fakeClient{
		manifest: &hysteriaproto.AuthManifestResponse{NodeId: protocol.ToProtoUUID(util.New()), ManifestStartedAt: 200, Changes: []*hysteriaproto.CredentialChange{
			{ConnectionId: protocol.ToProtoUUID(util.MustParse(connectionID)), Op: commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE},
		}},
	}
	kicker := &fakeKicker{}
	err := newCredentialSync(st, client, kicker).RunOnce(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(kicker.credentials) != 1 || kicker.credentials[0] != connectionID {
		t.Fatalf("expected %s kick, got %#v", connectionID, kicker.credentials)
	}
}

func TestSyncUpsertDeleteAndCursor(t *testing.T) {
	connectionID := "22222222-2222-4222-8222-222222222222"
	deletedConnectionID := "33333333-3333-4333-8333-333333333333"
	st := &memoryStore{state: map[string]string{agentcommon.AuthSyncCursorKey: "100"}, users: map[util.UUID]agentstore.AuthUser{util.MustParse(deletedConnectionID): {ConnectionID: util.MustParse(deletedConnectionID), NativeAuthID: deletedConnectionID}}}
	client := fakeClient{
		manifest: &hysteriaproto.AuthManifestResponse{NodeId: protocol.ToProtoUUID(util.MustParse("44444444-4444-4444-8444-444444444444")), ManifestStartedAt: 200, Changes: []*hysteriaproto.CredentialChange{
			{ConnectionId: protocol.ToProtoUUID(util.MustParse(connectionID)), Op: commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT, Payload: &hysteriaproto.Credential{PasswordHash: "hash", NativeAuthId: connectionID}},
			{ConnectionId: protocol.ToProtoUUID(util.MustParse(deletedConnectionID)), Op: commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE},
		}},
	}
	if err := newCredentialSync(st, client).RunOnce(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.users[util.MustParse(connectionID)]; !ok {
		t.Fatalf("expected %s upsert", connectionID)
	}
	if _, ok := st.users[util.MustParse(deletedConnectionID)]; ok {
		t.Fatalf("expected %s delete", deletedConnectionID)
	}
	if st.state[agentcommon.AuthSyncCursorKey] != "200" {
		t.Fatalf("cursor did not advance: %v", st.state)
	}
}

func TestSyncCursorDoesNotAdvanceAfterApplyFailure(t *testing.T) {
	connectionID := "11111111-1111-4111-8111-111111111111"
	st := &memoryStore{state: map[string]string{agentcommon.AuthSyncCursorKey: "100"}, users: map[util.UUID]agentstore.AuthUser{}, failApply: true}
	client := fakeClient{
		manifest: &hysteriaproto.AuthManifestResponse{NodeId: protocol.ToProtoUUID(util.New()), ManifestStartedAt: 200, Changes: []*hysteriaproto.CredentialChange{{ConnectionId: protocol.ToProtoUUID(util.MustParse(connectionID)), Op: commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT, Payload: &hysteriaproto.Credential{PasswordHash: "hash", NativeAuthId: connectionID}}}},
	}
	if err := newCredentialSync(st, client).RunOnce(context.Background(), false); err == nil {
		t.Fatal("expected apply failure")
	}
	if st.state[agentcommon.AuthSyncCursorKey] != "100" {
		t.Fatalf("cursor advanced after failure: %v", st.state)
	}
}

func TestFullResyncReplacesLocalAllowList(t *testing.T) {
	oldConnectionID := "55555555-5555-4555-8555-555555555555"
	newConnectionID := "77777777-7777-4777-8777-777777777777"
	st := &memoryStore{
		state: map[string]string{agentcommon.AuthSyncCursorKey: "100"},
		users: map[util.UUID]agentstore.AuthUser{util.MustParse(oldConnectionID): {ConnectionID: util.MustParse(oldConnectionID), NativeAuthID: oldConnectionID}},
	}
	client := fakeClient{
		manifest: &hysteriaproto.AuthManifestResponse{NodeId: protocol.ToProtoUUID(util.New()), ManifestStartedAt: 300, Full: true, Changes: []*hysteriaproto.CredentialChange{
			{ConnectionId: protocol.ToProtoUUID(util.MustParse(newConnectionID)), Op: commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT, Payload: &hysteriaproto.Credential{PasswordHash: "hash", NativeAuthId: newConnectionID}},
		}},
	}
	if err := newCredentialSync(st, client).RunOnce(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.users[util.MustParse(oldConnectionID)]; ok {
		t.Fatal("expected old local auth credential to be removed")
	}
	if _, ok := st.users[util.MustParse(newConnectionID)]; !ok {
		t.Fatal("expected new local auth credential to be present")
	}
	if st.state[agentcommon.AuthSyncCursorKey] != "300" {
		t.Fatalf("memory store apply full should use test cursor 300, got %v", st.state[agentcommon.AuthSyncCursorKey])
	}
}
