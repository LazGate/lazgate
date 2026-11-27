package store

import (
	"strings"
	"testing"

	"laz/internal/server/common/model"
)

func TestSecretWrapperWithAndWithoutEncryption(t *testing.T) {
	for _, key := range []string{"", "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"} {
		name := "plaintext"
		if key != "" {
			name = "encrypted"
		}
		t.Run(name, func(t *testing.T) {
			raw := openTargetSQLite(t)
			st, err := WrapSecrets(raw, key)
			if err != nil {
				t.Fatal(err)
			}
			node := mustCreateNode(t, st, model.NodeTypeNativeHy2, "secret-wrapper")
			const secret = "test-obfuscation-password"
			if _, err = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, ObfsPassword: secret}); err != nil {
				t.Fatal(err)
			}
			loaded, err := st.GetHysteria2NodeConfig(node.ID)
			if err != nil || loaded.ObfsPassword != secret {
				t.Fatal(loaded, err)
			}
			stored, err := raw.GetHysteria2NodeConfig(node.ID)
			if err != nil {
				t.Fatal(err)
			}
			if key == "" && stored.ObfsPassword != secret {
				t.Fatal("plaintext storage changed")
			}
			if key != "" && !strings.HasPrefix(stored.ObfsPassword, "enc:v1:") {
				t.Fatal("secret not encrypted")
			}
		})
	}
	if _, err := WrapSecrets(nil, ""); err == nil {
		t.Fatal("nil storage accepted")
	}
}

func TestSecretReadsFailRatherThanReturnEmptyValues(t *testing.T) {
	raw, err := OpenSQLite(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(model.User{Username: "test"})
	if err != nil {
		t.Fatal(err)
	}
	token, err := st.CreateUserPortalToken(model.UserPortalToken{UserID: user.ID, Token: testToken("secret"), TokenHash: testHash("hash")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.exec(`update user_portal_tokens set token_encrypted=? where id=?`, "enc:v1:broken", token.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetUserPortalTokenByHash(testHash("hash")); err == nil {
		t.Fatal("corrupt token accepted")
	}
	if _, err := st.ListUserPortalTokens(); err == nil {
		t.Fatal("corrupt token silently listed")
	}
}
