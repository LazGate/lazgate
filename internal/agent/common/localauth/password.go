package localauth

import (
	"context"
	"encoding/json"
	"errors"

	"golang.org/x/crypto/bcrypt"
	agentstore "laz/internal/agent/store"
)

type Store interface {
	GetAuthUserByNativeAuthID(context.Context, string) (agentstore.AuthUser, error)
}

// Verify uses the synchronized local credential snapshot, including during outages.
func Verify(ctx context.Context, st Store, id, password string) (agentstore.AuthUser, error) {
	denied := errors.New("not allowed")
	if id == "" || password == "" {
		return agentstore.AuthUser{}, denied
	}
	user, err := st.GetAuthUserByNativeAuthID(ctx, id)
	if err != nil {
		return agentstore.AuthUser{}, denied
	}
	var meta struct {
		PasswordHash string `json:"password_hash"`
	}
	if json.Unmarshal(user.NativeMeta, &meta) != nil || bcrypt.CompareHashAndPassword([]byte(meta.PasswordHash), []byte(password)) != nil {
		return agentstore.AuthUser{}, denied
	}
	return user, nil
}
