package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/bcrypt"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/util"
)

func TestAuthorizationContractAndRevocation(t *testing.T) {
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id := util.New()
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(map[string]string{"password_hash": string(hash)})
	if err = st.UpsertAuthUser(context.Background(), agentstore.AuthUser{ConnectionID: id, NativeAuthID: id.String(), NativeMeta: meta}); err != nil {
		t.Fatal(err)
	}
	h := Handler(st)
	call := func(value any) map[string]any {
		t.Helper()
		raw, _ := json.Marshal(value)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/authorize", bytes.NewReader(raw)))
		var v map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || w.Code != 200 {
			t.Fatal(w.Code, w.Body.String(), err)
		}
		return v
	}
	req := map[string]any{"type": "basic", "username": id.String(), "password": "test-password"}
	got := call(req)
	if got["ok"] != true || got["id"] != id.String() || len(got) != 2 {
		t.Fatal(got)
	}
	for _, invalid := range []map[string]any{
		{"type": "basic", "username": id.String(), "password": "wrong"},
		{"type": "basic", "username": util.New().String(), "password": "test-password"},
		{"type": "client_cert", "public_key": "unregistered"},
		{"type": "basic", "username": id.String(), "password": "test-password", "extra": true},
	} {
		if got = call(invalid); got["ok"] != false || len(got) != 1 {
			t.Fatal(got)
		}
	}
	if err = st.DeleteAuthUser(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if got = call(req); got["ok"] != false || len(got) != 1 {
		t.Fatal("deleted credential accepted", got)
	}
	for _, body := range []string{"{", string(bytes.Repeat([]byte("x"), 8193)), `{"type":"basic"} {}`} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "/authorize", bytes.NewBufferString(body)))
		if w.Body.String() != "{\"ok\":false}\n" {
			t.Fatal(w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/authorize", nil))
	if w.Code != 405 {
		t.Fatal(w.Code)
	}
}
