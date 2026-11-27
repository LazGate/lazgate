package admin

import (
	"strings"
	"testing"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// An unexpected storage call panics through the embedded nil interface.
type boundaryStore struct{ AuthStore }

func TestMalformedTokensRejectedBeforeStorage(t *testing.T) {
	auth := NewAuthenticator(AuthConfig{Store: boundaryStore{}})
	valid := (accesstoken.Token{1}).String()
	for _, raw := range []string{"", "raw-token", valid + "=", " " + valid, valid + " ", strings.Repeat("A", 43)} {
		t.Run(raw, func(t *testing.T) {
			if _, err := auth.Refresh(raw, "csrf"); err != ErrInvalidCredentials {
				t.Fatalf("refresh: %v", err)
			}
			if _, err := auth.ChangePassword(raw, "Valid1!"); err != ErrInvalidCredentials {
				t.Fatalf("password change: %v", err)
			}
			if _, _, ok := auth.AuthenticateSessionToken(raw); ok {
				t.Fatal("invalid cookie authenticated")
			}
		})
	}
}

func TestCSRFBindsUUIDSession(t *testing.T) {
	auth := NewAuthenticator(AuthConfig{CSRFSecret: "test"})
	id := util.MustParse("b7494d67-ec04-44b8-8a76-067928e4055f")
	csrf := auth.NewCSRFToken(id)
	if !auth.ValidateCSRF(model.AuthSession{ID: id}, csrf) {
		t.Fatal("valid CSRF rejected")
	}
	if auth.ValidateCSRF(model.AuthSession{ID: util.New()}, csrf) {
		t.Fatal("wrong session accepted")
	}
	parts := strings.Split(csrf, ":")
	payload := "not-a-uuid:" + parts[1]
	if auth.ValidateCSRF(model.AuthSession{}, payload+":"+auth.csrfSignature(payload)) {
		t.Fatal("non UUID accepted")
	}
}
