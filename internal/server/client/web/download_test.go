package web

import (
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

type downloadStore struct {
	Store
	portal     model.UserPortalToken
	user       model.User
	config     model.IssuedConfig
	connection model.Connection
}

func (s *downloadStore) GetUserPortalTokenByHash(hash digest.SHA256) (model.UserPortalToken, error) {
	if hash != s.portal.TokenHash {
		return model.UserPortalToken{}, storageerrors.ErrNotFound
	}
	return s.portal, nil
}
func (s *downloadStore) GetUser(id util.UUID) (model.User, error) {
	if id != s.user.ID {
		return model.User{}, storageerrors.ErrNotFound
	}
	return s.user, nil
}
func (s *downloadStore) TouchUserPortalToken(util.UUID) error { return nil }
func (s *downloadStore) Summary(id util.UUID) (model.UserSummary, error) {
	if id != s.user.ID {
		return model.UserSummary{}, storageerrors.ErrNotFound
	}
	return model.UserSummary{User: s.user, Configs: []model.IssuedConfig{s.config}, Connections: []model.ConnectionSummary{{Connection: s.connection}}}, nil
}

func TestProfileDownloadRequiresCurrentAccess(t *testing.T) {
	secret := liteTestToken()
	user := model.User{ID: util.New(), Status: model.UserStatusActive}
	connection := model.Connection{ID: util.New(), UserID: user.ID, DesiredStatus: model.ConnectionStatusActive}
	st := &downloadStore{user: user, connection: connection,
		portal: model.UserPortalToken{ID: util.New(), UserID: user.ID, TokenHash: secret.Hash(), Status: model.StatusActive},
		config: model.IssuedConfig{ID: util.New(), ConnectionID: connection.ID, Kind: model.ConfigAppleRelay, Status: model.StatusActive, Config: "<plist>private identity</plist>"},
	}
	a := New(Config{Store: st, Secret: "test-secret"})
	cookieResponse := httptest.NewRecorder()
	a.issueLiteCookie(cookieResponse, httptest.NewRequest("GET", "/", nil), secret)
	cookie := cookieResponse.Result().Cookies()[0]
	router := chi.NewRouter()
	router.Get("/client/v1/configs/{id}/download", a.downloadConfig)
	request := func(id util.UUID, withCookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/client/v1/configs/"+id.String()+"/download", nil)
		if withCookie {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	w := request(st.config.ID, true)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/x-apple-aspen-config" || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Content-Disposition"), ".mobileconfig") || w.Body.String() != st.config.Config {
		t.Fatalf("download: %d %s", w.Code, w.Body.String())
	}
	if w = request(st.config.ID, false); w.Code != 401 {
		t.Fatal("anonymous download", w.Code)
	}
	if w = request(util.New(), true); w.Code != 404 {
		t.Fatal("unknown config", w.Code)
	}
	st.portal.ExpiresAt = time.Now().Add(-time.Minute)
	if w = request(st.config.ID, true); w.Code != 403 {
		t.Fatal("expired portal", w.Code)
	}
	st.portal.ExpiresAt = time.Time{}
	st.user.Status = model.UserStatusHeld
	if w = request(st.config.ID, true); w.Code != 403 {
		t.Fatal("blocked user", w.Code)
	}
	st.user.Status = model.UserStatusActive
	st.connection.DesiredStatus = model.ConnectionStatusDeleted
	if w = request(st.config.ID, true); w.Code != 404 {
		t.Fatal("deleted connection", w.Code)
	}
}
