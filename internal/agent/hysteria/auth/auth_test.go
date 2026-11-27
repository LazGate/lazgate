package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"golang.org/x/crypto/bcrypt"

	agentstore "laz/internal/agent/store"
	"laz/internal/common/util"
)

type fakeStore struct {
	users map[string]agentstore.AuthUser
}

func (f fakeStore) GetAuthUserByNativeAuthID(_ context.Context, connectionID string) (agentstore.AuthUser, error) {
	user, ok := f.users[connectionID]
	if !ok {
		return agentstore.AuthUser{}, agentstore.ErrNotFound
	}
	return user, nil
}

func TestAuthEndpointAllowedCredentialSucceedsWithConnectionID(t *testing.T) {
	hashBytes, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	hash := string(hashBytes)
	if err != nil {
		t.Fatal(err)
	}
	connectionID := "22222222-2222-4222-8222-222222222222"
	nativeID := "native-user"
	handler := New(fakeStore{users: map[string]agentstore.AuthUser{
		nativeID: {ConnectionID: util.MustParse(connectionID), NativeAuthID: nativeID, NativeMeta: []byte(`{"password_hash":"` + hash + `"}`)},
	}}).Handler()
	res := postAuth(t, handler, Request{Auth: nativeID + ":secret"})
	if !res.OK || res.ID != nativeID {
		t.Fatalf("unexpected response: %+v", res)
	}
}

func TestAuthEndpointRejectsUnknownAndInvalidCredentials(t *testing.T) {
	hashBytes, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	hash := string(hashBytes)
	cases := []struct {
		name    string
		store   fakeStore
		payload Request
	}{
		{name: "unknown", store: fakeStore{users: map[string]agentstore.AuthUser{}}, payload: Request{Auth: "cred:secret"}},
		{name: "invalid password", store: fakeStore{users: map[string]agentstore.AuthUser{"cred": {ConnectionID: util.MustParse("63726564-0000-0000-0000-000000000000"), NativeAuthID: "cred", NativeMeta: []byte(`{"password_hash":"` + hash + `"}`)}}}, payload: Request{Auth: "cred:bad"}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			res := postAuth(t, New(tt.store).Handler(), tt.payload)
			if res.OK {
				t.Fatalf("expected reject, got %+v", res)
			}
		})
	}
}

func postAuth(t *testing.T, handler http.Handler, payload Request) Response {
	t.Helper()
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/auth", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	var res Response
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	return res
}
