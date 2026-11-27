package server

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	accesstoken "laz/internal/common/security/token"
)

func TestDocumentCSP(t *testing.T) {
	handler := newTestServer(t, Config{WebPrefix: "/custom"}, nil).Routes()
	noncePattern := regexp.MustCompile(`script-src 'nonce-([A-Za-z0-9+/=_-]+)' 'strict-dynamic'`)
	scriptPattern := regexp.MustCompile(`<script nonce="([A-Za-z0-9+/=_-]+)" type="module"`)
	seen := map[string]bool{}
	for _, path := range []string{"/custom/login", "/custom/", "/custom/nodes", "/custom/administration/settings", "/client/" + (accesstoken.Token{1}).String()} {
		t.Run(path, func(t *testing.T) {
			for range 2 {
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, apiTestRequest(http.MethodGet, path, nil))
				if response.Code != http.StatusOK {
					t.Fatalf("status = %d", response.Code)
				}
				policy := response.Header().Get("Content-Security-Policy")
				match := noncePattern.FindStringSubmatch(policy)
				if len(match) != 2 || len(match[1]) < 26 {
					t.Fatalf("missing secure nonce: %s", policy)
				}
				nonce := match[1]
				if seen[nonce] {
					t.Fatal("nonce reused across responses")
				}
				seen[nonce] = true
				scripts := scriptPattern.FindAllStringSubmatch(response.Body.String(), -1)
				if len(scripts) != 1 || scripts[0][1] != nonce {
					t.Fatal("module nonce does not match policy")
				}
				if strings.Contains(response.Body.String(), "__CSP_NONCE__") {
					t.Fatal("unreplaced nonce placeholder")
				}
				if response.Header().Get("Cache-Control") != "no-store" {
					t.Fatal("nonce-bearing HTML must not be cached")
				}
				for _, directive := range []string{"script-src-attr 'none'", "connect-src 'self' https://ipwho.is", "worker-src 'self'", "img-src 'self' data: blob: https:", "frame-src 'self'", "object-src 'none'", "base-uri 'none'"} {
					if !strings.Contains(policy, directive) {
						t.Errorf("missing directive: %s", directive)
					}
				}
				for _, directive := range strings.Split(policy, ";") {
					if strings.Contains(directive, "script-src") && (strings.Contains(directive, "unsafe-") || strings.Contains(directive, "'self'")) {
						t.Errorf("unexpected script allowance: %s", directive)
					}
				}
			}
		})
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, apiTestRequest(http.MethodGet, "/", nil))
	if !strings.Contains(response.Header().Get("Content-Security-Policy"), "sandbox;") {
		t.Fatal("public page lost sandbox policy")
	}
	if strings.Contains(response.Body.String(), "nonce=") {
		t.Fatal("public HTML must never receive a script nonce")
	}
}
