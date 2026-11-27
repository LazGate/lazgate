package web

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	httpx "laz/internal/server/common/web"
)

const (
	liteChallengeTTL      = 5 * time.Minute
	liteAccessTTL         = 15 * time.Minute
	liteChallengePoWBits  = 18
	liteChallengePurpose  = "lite-challenge-v2"
	liteCookiePurpose     = "lite-cookie-v1"
	liteCSRFPurpose       = "lite-csrf-v1"
	liteCookieName        = "laz_lite_session"
	liteChallengePosition = 4
)

var errLiteInvalid = errors.New("invalid lite auth")

type liteChallenge struct {
	TokenHash digest.SHA256 `json:"token_hash"`
	Start     int           `json:"start"`
	Length    int           `json:"length"`
	Nonce     string        `json:"nonce"`
	ExpiresAt int64         `json:"expires_at"`
	Signature string        `json:"signature"`
}

func (a *App) newLiteChallenge(rawToken accesstoken.Token, username string) (liteChallenge, error) {
	length := len([]rune(strings.TrimSpace(username)))
	if length < liteChallengePosition {
		return liteChallenge{}, errLiteInvalid
	}
	start, err := rand.Int(rand.Reader, big.NewInt(int64(length)))
	if err != nil {
		return liteChallenge{}, err
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return liteChallenge{}, err
	}
	challenge := liteChallenge{
		TokenHash: rawToken.Hash(),
		Start:     int(start.Int64()),
		Length:    length,
		Nonce:     base64.RawURLEncoding.EncodeToString(nonceBytes),
		ExpiresAt: time.Now().UTC().Add(liteChallengeTTL).Unix(),
	}
	challenge.Signature = a.sign(liteChallengePurpose, challengePayload(challenge))
	return challenge, nil
}

func (a *App) verifyLiteChallenge(rawToken accesstoken.Token, username, answer, powNonce string, challenge liteChallenge) bool {
	if time.Now().UTC().Unix() >= challenge.ExpiresAt || challenge.TokenHash != rawToken.Hash() {
		return false
	}
	if !hmac.Equal([]byte(challenge.Signature), []byte(a.sign(liteChallengePurpose, challengePayload(challenge)))) {
		return false
	}
	runes := []rune(strings.ToLower(strings.TrimSpace(username)))
	if challenge.Length != len(runes) || len(runes) < liteChallengePosition || challenge.Start < 0 || challenge.Start >= len(runes) {
		return false
	}
	want := make([]rune, liteChallengePosition)
	for i := range want {
		want[i] = runes[(challenge.Start+i)%len(runes)]
	}
	if !hmac.Equal([]byte(string(want)), []byte(strings.ToLower(strings.TrimSpace(answer)))) {
		return false
	}
	return validPoW(challenge.Signature, powNonce, liteChallengePoWBits)
}

func challengePayload(challenge liteChallenge) string {
	return strings.Join([]string{challenge.TokenHash.String(), strconv.Itoa(challenge.Start), strconv.Itoa(challenge.Length), challenge.Nonce, strconv.FormatInt(challenge.ExpiresAt, 10)}, "|")
}

func validPoW(signature string, nonce string, bits int) bool {
	sum := sha256.Sum256([]byte(signature + ":" + strings.TrimSpace(nonce)))
	fullBytes := bits / 8
	remaining := bits % 8
	for i := 0; i < fullBytes; i++ {
		if sum[i] != 0 {
			return false
		}
	}
	if remaining == 0 {
		return true
	}
	mask := byte(0xff << (8 - remaining))
	return sum[fullBytes]&mask == 0
}

func (a *App) issueLiteCookie(w http.ResponseWriter, r *http.Request, rawToken accesstoken.Token) string {
	expiresAt := time.Now().UTC().Add(liteAccessTTL).Unix()
	value := a.signedValue(liteCookiePurpose, rawToken.Hash(), expiresAt)
	cookie := &http.Cookie{
		Name:     liteCookieName,
		Value:    value,
		Path:     "/client/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   requestIsHTTPS(r),
		MaxAge:   int(liteAccessTTL.Seconds()),
	}
	http.SetCookie(w, cookie)
	return a.newLiteCSRF(value)
}

func (a *App) clearLiteCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: liteCookieName, Value: "", Path: "/client/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

func (a *App) authenticateLite(w http.ResponseWriter, r *http.Request) (digest.SHA256, bool) {
	return a.authenticateLiteCookie(w, r, true)
}

func (a *App) authenticateLiteCookie(w http.ResponseWriter, r *http.Request, requireCSRF bool) (digest.SHA256, bool) {
	cookie, err := r.Cookie(liteCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		httpx.Error(w, http.StatusUnauthorized, "lite cookie required")
		return digest.SHA256{}, false
	}
	parts := strings.Split(cookie.Value, ":")
	if len(parts) != 3 {
		httpx.Error(w, http.StatusUnauthorized, "invalid lite cookie")
		return digest.SHA256{}, false
	}
	hash, err := digest.ParseSHA256(parts[0])
	if err != nil || hash.IsZero() {
		httpx.Error(w, http.StatusUnauthorized, "invalid lite cookie")
		return digest.SHA256{}, false
	}
	expiresAt, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().UTC().Unix() > expiresAt || !hmac.Equal([]byte(parts[2]), []byte(a.sign(liteCookiePurpose, parts[0]+":"+parts[1]))) {
		httpx.Error(w, http.StatusUnauthorized, "invalid lite cookie")
		return digest.SHA256{}, false
	}
	if requireCSRF && !a.validateLiteCSRF(cookie.Value, r.Header.Get("X-CSRF-Token")) {
		httpx.Error(w, http.StatusForbidden, "csrf token required")
		return digest.SHA256{}, false
	}
	return hash, true
}

func (a *App) newLiteCSRF(cookieValue string) string {
	expiresAt := time.Now().UTC().Add(liteAccessTTL).Unix()
	return a.signedValue(liteCSRFPurpose, digest.Sum256([]byte(cookieValue)), expiresAt)
}

func (a *App) validateLiteCSRF(cookieValue, csrf string) bool {
	parts := strings.Split(strings.TrimSpace(csrf), ":")
	if len(parts) != 3 || parts[0] != digest.Sum256([]byte(cookieValue)).String() {
		return false
	}
	expiresAt, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().UTC().Unix() > expiresAt {
		return false
	}
	return hmac.Equal([]byte(parts[2]), []byte(a.sign(liteCSRFPurpose, parts[0]+":"+parts[1])))
}

func (a *App) signedValue(purpose string, subject digest.SHA256, expiresAt int64) string {
	payload := subject.String() + ":" + strconv.FormatInt(expiresAt, 10)
	return payload + ":" + a.sign(purpose, payload)
}

func (a *App) sign(purpose, payload string) string {
	mac := hmac.New(sha256.New, a.signingKey(purpose))
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func (a *App) signingKey(purpose string) []byte {
	secret := strings.TrimSpace(a.secret)
	if secret == "" {
		secret = "laz-lite-development-secret"
	}
	sum := sha256.Sum256([]byte("laz:" + purpose + ":" + secret))
	return sum[:]
}

func requestIsHTTPS(r *http.Request) bool {
	return httpx.RequestIsHTTPS(r)
}
