package web

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	accesstoken "laz/internal/common/security/token"
)

func TestLiteChallengeSigningExpiryAndPoW(t *testing.T) {
	app := New(Config{Secret: "test-secret"})
	challenge, err := app.newLiteChallenge(liteTestToken(), "qwerty")
	if err != nil {
		t.Fatal(err)
	}
	if challenge.Length != 6 || challenge.Start < 0 || challenge.Start >= 6 || challenge.Signature == "" || challenge.TokenHash.IsZero() {
		t.Fatalf("unexpected challenge: %+v", challenge)
	}
	answer := answerForRange("qwerty", challenge.Start)
	pow := solvePoWForTest(challenge.Signature, liteChallengePoWBits)
	if !app.verifyLiteChallenge(liteTestToken(), "qwerty", answer, pow, challenge) {
		t.Fatal("expected signed challenge and pow to verify")
	}
	challenge.ExpiresAt = time.Now().UTC().Add(-time.Second).Unix()
	challenge.Signature = app.sign(liteChallengePurpose, challengePayload(challenge))
	pow = solvePoWForTest(challenge.Signature, liteChallengePoWBits)
	if app.verifyLiteChallenge(liteTestToken(), "qwerty", answer, pow, challenge) {
		t.Fatal("expected expired challenge to fail")
	}
}

func TestLiteChallengeRejectsInvalidSignedRange(t *testing.T) {
	app := New(Config{Secret: "test-secret"})
	for _, start := range []int{-1, 6} {
		c, err := app.newLiteChallenge(liteTestToken(), "qwerty")
		if err != nil {
			t.Fatal(err)
		}
		c.Start = start
		c.Signature = app.sign(liteChallengePurpose, challengePayload(c))
		if app.verifyLiteChallenge(liteTestToken(), "qwerty", "qwer", "0", c) {
			t.Fatal("invalid range accepted")
		}
	}
}

func TestLiteChallengeRejectsShortUsername(t *testing.T) {
	app := New(Config{Secret: "test-secret"})
	if _, err := app.newLiteChallenge(liteTestToken(), "abc"); err == nil {
		t.Fatal("expected short username to be rejected")
	}
}

func TestLiteChallengeCircularRangesAndTampering(t *testing.T) {
	app := New(Config{Secret: "test-secret"})
	for _, username := range []string{"abcd", "alexander"} {
		for start := range len(username) {
			c, err := app.newLiteChallenge(liteTestToken(), username)
			if err != nil {
				t.Fatal(err)
			}
			c.Start = start
			c.Signature = app.sign(liteChallengePurpose, challengePayload(c))
			pow := solvePoWForTest(c.Signature, liteChallengePoWBits)
			if !app.verifyLiteChallenge(liteTestToken(), username, answerForRange(username, start), pow, c) {
				t.Fatal("range rejected", username, start)
			}
			for _, change := range []func(*liteChallenge){
				func(v *liteChallenge) { v.Start = (v.Start + 1) % v.Length },
				func(v *liteChallenge) { v.Length++ },
				func(v *liteChallenge) { v.ExpiresAt++ },
				func(v *liteChallenge) { v.Nonce += "x" },
			} {
				bad := c
				change(&bad)
				if app.verifyLiteChallenge(liteTestToken(), username, answerForRange(username, start), pow, bad) {
					t.Fatal("tampering accepted")
				}
			}
			if app.verifyLiteChallenge(accesstoken.Token{9}, username, answerForRange(username, start), pow, c) {
				t.Fatal("foreign token accepted")
			}
		}
	}
	if got := answerForRange("alexander", 7); got != "eral" {
		t.Fatal(got)
	}
}

func TestLiteChallengeFreshRandomStarts(t *testing.T) {
	app := New(Config{Secret: "test-secret"})
	starts := map[int]bool{}
	nonces := map[string]bool{}
	for i := 0; i < 64; i++ {
		c, err := app.newLiteChallenge(liteTestToken(), "alexander")
		if err != nil {
			t.Fatal(err)
		}
		if c.Start < 0 || c.Start >= 9 || c.Length != 9 || nonces[c.Nonce] {
			t.Fatal("invalid challenge", c)
		}
		starts[c.Start] = true
		nonces[c.Nonce] = true
	}
	if len(starts) < 2 {
		t.Fatal("start did not vary")
	}
}

func TestLiteCookieAndCSRF(t *testing.T) {
	app := New(Config{Secret: "test-secret"})
	req := httptest.NewRequest(http.MethodPost, "/client/v1/qr", nil)
	rr := httptest.NewRecorder()
	csrf := app.issueLiteCookie(rr, req, liteTestToken())
	if csrf == "" {
		t.Fatal("expected csrf token")
	}
	cookies := rr.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected one cookie, got %d", len(cookies))
	}
	if cookies[0].Name != liteCookieName || cookies[0].Path != "/client/" || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected lite cookie: %+v", cookies[0])
	}

	missingCSRFReq := httptest.NewRequest(http.MethodPost, "/client/v1/qr", nil)
	missingCSRFReq.AddCookie(cookies[0])
	missingCSRFRR := httptest.NewRecorder()
	if _, ok := app.authenticateLite(missingCSRFRR, missingCSRFReq); ok || missingCSRFRR.Code != http.StatusForbidden {
		t.Fatalf("expected csrf rejection, ok=%v code=%d", ok, missingCSRFRR.Code)
	}

	validReq := httptest.NewRequest(http.MethodPost, "/client/v1/qr", nil)
	validReq.AddCookie(cookies[0])
	validReq.Header.Set("X-CSRF-Token", csrf)
	validRR := httptest.NewRecorder()
	if tokenHash, ok := app.authenticateLite(validRR, validReq); !ok || tokenHash.IsZero() {
		t.Fatalf("expected valid lite auth, tokenHash=%q ok=%v code=%d", tokenHash, ok, validRR.Code)
	}
}

func liteTestToken() accesstoken.Token {
	return accesstoken.Token{1, 2, 3, 4}
}

func answerForRange(username string, start int) string {
	runes := []rune(username)
	out := make([]rune, 4)
	for i := range out {
		out[i] = runes[(start+i)%len(runes)]
	}
	return string(out)
}

func solvePoWForTest(signature string, bits int) string {
	for nonce := 0; ; nonce++ {
		candidate := strconv.Itoa(nonce)
		if validPoW(signature, candidate, bits) {
			return candidate
		}
	}
}
