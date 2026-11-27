package masque

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
	cp "laz/generated/nodeproto/agentcommon"
	pb "laz/generated/nodeproto/masque"
	"laz/internal/agent/masque/native"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

func TestRevocationRetryAfterAgentRestart(t *testing.T) {
	for _, cert := range []bool{false, true} {
		for _, full := range []bool{false, true} {
			t.Run(fmt.Sprintf("certificate=%v/full=%v", cert, full), func(t *testing.T) {
				ctx := context.Background()
				path := filepath.Join(t.TempDir(), "state.db")
				st, err := agentstore.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { st.Close() }()
				id := util.New()
				hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
				payload := &pb.Credential{PasswordHash: string(hash)}
				if cert {
					payload = &pb.Credential{PublicKeySpki: certificateKey(t)}
				}
				change := &pb.CredentialChange{ConnectionId: protocol.ToProtoUUID(id), Op: cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT, Payload: payload}
				manifest := &manifestClient{response: &pb.AuthManifestResponse{NodeId: protocol.ToProtoUUID(util.New()), ManifestStartedAt: 100, Full: true, Changes: []*pb.CredentialChange{change}}}
				calls := 0
				fail := true
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls++
					var body struct {
						ID util.UUID `json:"id"`
					}
					json.NewDecoder(r.Body).Decode(&body)
					if body.ID != id {
						t.Error("wrong accounting identity", body.ID)
					}
					if _, err := st.GetAuthUserByConnectionID(ctx, id); err != agentstore.ErrNotFound {
						t.Error("kick before credential removal", err)
					}
					if fail {
						w.WriteHeader(500)
						fmt.Fprint(w, `{"ok":false}`)
						return
					}
					fmt.Fprint(w, `{"ok":true}`)
				}))
				defer server.Close()
				kicker := native.New(native.Options{StatsURL: server.URL})
				defer kicker.Close()
				sync := newCredentialSync(st, manifest, kicker)
				if _, err := sync.Sync(ctx, true); err != nil {
					t.Fatal(err)
				}
				if calls != 0 {
					t.Fatal("new credential kicked")
				}
				manifest.response.Full = full
				manifest.response.ManifestStartedAt++
				if full {
					manifest.response.Changes = nil
				} else {
					change.Op = cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE
				}
				if _, err := sync.Sync(ctx, full); err == nil {
					t.Fatal("failed kick reported applied")
				}
				if calls != 1 {
					t.Fatal(calls)
				}
				st.Close()
				st, err = agentstore.Open(path)
				if err != nil {
					t.Fatal(err)
				}
				fail = false
				manifest.response.Changes = nil
				manifest.response.ManifestStartedAt++
				sync = newCredentialSync(st, manifest, kicker)
				if _, err := sync.Sync(ctx, full); err != nil {
					t.Fatal(err)
				}
				if calls != 2 {
					t.Fatal("pending kick lost on restart", calls)
				}
				change.Op = cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE
				manifest.response.Changes = []*pb.CredentialChange{change}
				manifest.response.ManifestStartedAt++
				if _, err := sync.Sync(ctx, full); err != nil {
					t.Fatal(err)
				}
				if calls != 2 {
					t.Fatal("completed kick repeated", calls)
				}
			})
		}
	}
}

type kickFunc func(context.Context, util.UUID) error

func (f kickFunc) Kick(ctx context.Context, id util.UUID) error { return f(ctx, id) }

func TestCredentialReplacementKicksAfterSaving(t *testing.T) {
	for _, cert := range []bool{false, true} {
		t.Run(fmt.Sprint(cert), func(t *testing.T) {
			ctx := context.Background()
			st, err := agentstore.Open(filepath.Join(t.TempDir(), "state.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			id := util.New()
			hash, _ := bcrypt.GenerateFromPassword([]byte("old"), bcrypt.MinCost)
			c := &pb.CredentialChange{ConnectionId: protocol.ToProtoUUID(id), Op: cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT, Payload: &pb.Credential{PasswordHash: string(hash)}}
			if cert {
				c.Payload = &pb.Credential{PublicKeySpki: certificateKey(t)}
			}
			client := &manifestClient{response: &pb.AuthManifestResponse{NodeId: protocol.ToProtoUUID(util.New()), ManifestStartedAt: 100, Full: true, Changes: []*pb.CredentialChange{c}}}
			calls := 0
			sync := newCredentialSync(st, client, kickFunc(func(_ context.Context, got util.UUID) error {
				calls++
				want, _ := (credentialRuntime{}).ApplyCredential(ctx, c)
				actual, err := st.GetAuthUserByConnectionID(ctx, id)
				if got != id || err != nil || actual.NativeAuthID != want.NativeAuthID || string(actual.NativeMeta) != string(want.NativeMeta) {
					t.Error("new verifier not saved before kick")
				}
				return nil
			}))
			if _, err := sync.Sync(ctx, true); err != nil {
				t.Fatal(err)
			}
			client.response.ManifestStartedAt++
			if _, err := sync.Sync(ctx, true); err != nil {
				t.Fatal(err)
			}
			if calls != 0 {
				t.Fatal("unchanged credentials kicked")
			}
			if cert {
				c.Payload.PublicKeySpki = certificateKey(t)
			} else {
				hash, _ = bcrypt.GenerateFromPassword([]byte("new"), bcrypt.MinCost)
				c.Payload.PasswordHash = string(hash)
			}
			client.response.ManifestStartedAt++
			if _, err := sync.Sync(ctx, true); err != nil {
				t.Fatal(err)
			}
			if calls != 1 {
				t.Fatal("replacement not kicked", calls)
			}
		})
	}
}
