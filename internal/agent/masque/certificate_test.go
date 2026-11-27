package masque

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
	cp "laz/generated/nodeproto/agentcommon"
	pb "laz/generated/nodeproto/masque"
	"laz/internal/agent/masque/auth"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

func certificateKey(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func TestBothAuthorizationModesSyncRotationAndRevocation(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	st, err := agentstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { st.Close() }()
	basicID, certID := util.New(), util.New()
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	key := certificateKey(t)
	basic := &pb.CredentialChange{ConnectionId: protocol.ToProtoUUID(basicID), Op: cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT, Payload: &pb.Credential{PasswordHash: string(hash)}}
	cert := &pb.CredentialChange{ConnectionId: protocol.ToProtoUUID(certID), Op: cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT, Payload: &pb.Credential{PublicKeySpki: key}}
	client := &manifestClient{response: &pb.AuthManifestResponse{NodeId: protocol.ToProtoUUID(util.New()), Full: true, ManifestStartedAt: 100, Changes: []*pb.CredentialChange{basic, cert}}}
	sync := newCredentialSync(st, client)
	if _, err := sync.Sync(ctx, true); err != nil {
		t.Fatal(err)
	}
	// No live server connection is required, including after restarting the agent.
	st.Close()
	st, err = agentstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	sync = newCredentialSync(st, client)
	call := func(req map[string]string, want util.UUID) {
		t.Helper()
		raw, _ := json.Marshal(req)
		w := httptest.NewRecorder()
		auth.Handler(st).ServeHTTP(w, httptest.NewRequest("POST", "/authorize", bytes.NewReader(raw)))
		var result struct {
			OK bool   `json:"ok"`
			ID string `json:"id"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if result.OK != !want.IsZero() || (!want.IsZero() && result.ID != want.String()) {
			t.Fatal(w.Body.String())
		}
	}
	basicReq := map[string]string{"type": "basic", "username": basicID.String(), "password": "secret"}
	certReq := map[string]string{"type": "client_cert", "public_key": base64.StdEncoding.EncodeToString(key)}
	call(basicReq, basicID)
	call(certReq, certID)
	call(map[string]string{"type": "basic", "username": certID.String(), "password": "secret"}, util.UUID{})
	call(map[string]string{"type": "client_cert", "public_key": certReq["public_key"], "password": "secret"}, util.UUID{})
	call(map[string]string{"type": "client_cert", "public_key": base64.StdEncoding.EncodeToString(certificateKey(t))}, util.UUID{})
	cert.Payload.PublicKeySpki = certificateKey(t)
	client.response.ManifestStartedAt++
	client.response.Full = false
	client.response.Changes = []*pb.CredentialChange{cert}
	if _, err := sync.Sync(ctx, false); err != nil {
		t.Fatal(err)
	}
	call(certReq, util.UUID{})
	certReq["public_key"] = base64.StdEncoding.EncodeToString(cert.Payload.PublicKeySpki)
	call(certReq, certID)
	call(basicReq, basicID)
	cert.Op = cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE
	client.response.ManifestStartedAt++
	if _, err := sync.Sync(ctx, false); err != nil {
		t.Fatal(err)
	}
	call(certReq, util.UUID{})
	call(basicReq, basicID)
	cert.Op = cp.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT
	client.response.ManifestStartedAt++
	if _, err := sync.Sync(ctx, false); err != nil {
		t.Fatal(err)
	}
	call(certReq, certID)
	cert.Payload.PasswordHash = string(hash)
	client.response.ManifestStartedAt++
	if _, err := sync.Sync(ctx, false); err == nil {
		t.Fatal("mixed verifier accepted")
	}
	call(certReq, certID)
}
