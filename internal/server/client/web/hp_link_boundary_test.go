package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	clientsvc "laz/internal/server/client"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

type hpBoundaryStore struct {
	Store
	userID     util.UUID
	identityID util.UUID
}

func (s hpBoundaryStore) GetActiveAuthSessionByTokenHash(digest.SHA256) (model.AuthSession, error) {
	return model.AuthSession{IdentityID: s.identityID, Status: model.StatusActive}, nil
}
func (s hpBoundaryStore) GetAuthIdentity(util.UUID) (model.AuthIdentity, error) {
	return model.AuthIdentity{ID: s.identityID, UserID: s.userID, Kind: model.AuthIdentityKindUser, Status: model.StatusActive}, nil
}
func (s hpBoundaryStore) GetUser(util.UUID) (model.User, error) {
	return model.User{ID: s.userID, Status: model.UserStatusActive}, nil
}

func TestHPLinkRejectsInvalidConnectionUUID(t *testing.T) {
	app := New(Config{Secret: "test", Store: hpBoundaryStore{userID: util.New(), identityID: util.New()}})
	w := httptest.NewRecorder()
	csrf := app.issueStrongCookie(w, httptest.NewRequest(http.MethodPost, "/", nil), clientsvc.StrongTokens{Access: accesstoken.Token{1}})
	cookie := w.Result().Cookies()[0]
	for _, body := range []string{
		`{}`, `{"connection_id":null}`, `{"connection_id":""}`,
		`{"connection_id":"invalid"}`, `{"connection_id":123}`,
		`{"connection_id":"00000000-0000-0000-0000-000000000000"}`,
		`{"connection_id":" ` + util.New().String() + `"}`,
	} {
		for _, handler := range []http.HandlerFunc{app.hpLink, app.sessionHPLink} {
			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
			r.AddCookie(cookie)
			r.Header.Set("X-CSRF-Token", csrf)
			w := httptest.NewRecorder()
			handler(w, r)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("%s: got %d: %s", body, w.Code, w.Body.String())
			}
		}
	}
}

func (s hpBoundaryStore) SessionStreams() *sessionstreams.Registry { return &sessionstreams.Registry{} }
