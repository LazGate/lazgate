package web

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	accesstoken "laz/internal/common/security/token"
	clientsvc "laz/internal/server/client"
)

func TestMalformedPortalTokensRejectedBeforeStorage(t *testing.T) {
	app := New(Config{})
	valid := (accesstoken.Token{1}).String()
	for _, raw := range []string{"", "raw-token", valid + "=", " " + valid, valid + " ", strings.Repeat("A", 43)} {
		w := httptest.NewRecorder()
		if _, ok := app.authenticatePortalToken(w, raw); ok || w.Code != http.StatusUnauthorized {
			t.Fatalf("portal accepted %q", raw)
		}

	}
}

func TestSignedCookiesRejectMalformedHashSubjects(t *testing.T) {
	app := New(Config{Secret: "test"})
	for _, subject := range []string{"fake-hash", strings.Repeat("0", 64), strings.Repeat("g", 64)} {
		payload := subject + ":" + strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
		lite := payload + ":" + app.sign(liteCookiePurpose, payload)
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.AddCookie(&http.Cookie{Name: liteCookieName, Value: lite})
		r.Header.Set("X-CSRF-Token", app.newLiteCSRF(lite))
		if _, ok := app.authenticateLite(httptest.NewRecorder(), r); ok {
			t.Fatal("invalid lite hash accepted")
		}
		strong := payload + ":" + app.sign(strongCookiePurpose, payload)
		r = httptest.NewRequest(http.MethodGet, "/", nil)
		r.AddCookie(&http.Cookie{Name: strongCookieName, Value: strong})
		if _, ok := app.authenticateStrong(httptest.NewRecorder(), r, false); ok {
			t.Fatal("invalid strong hash accepted")
		}
		refresh := payload + ":" + app.sign(strongRefreshPurpose, payload)
		if !app.validateStrongRefreshCookie(refresh).IsZero() {
			t.Fatal("invalid refresh hash accepted")
		}
	}
}

func TestStrongCookieRoundTrip(t *testing.T) {
	app := New(Config{Secret: "test"})
	tokens := clientsvc.StrongTokens{Access: accesstoken.Token{1}, Refresh: accesstoken.Token{2}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	csrf := app.issueStrongCookie(w, r, tokens)
	cookies := w.Result().Cookies()
	if len(cookies) != 2 {
		t.Fatal("expected access and refresh cookies")
	}
	if !app.validateStrongCSRF(cookies[0].Value, csrf) {
		t.Fatal("CSRF round trip failed")
	}
	if got := app.validateStrongRefreshCookie(cookies[1].Value); got != tokens.Refresh.Hash() {
		t.Fatal("refresh hash round trip failed")
	}
	code, hash, err := clientsvc.NewStrongRecoveryCode()
	if err != nil || hash.IsZero() || hash != clientsvc.RecoveryCodeHash(code) {
		t.Fatalf("recovery code hash: %v", err)
	}
}
