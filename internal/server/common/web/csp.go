package web

import (
	"crypto/rand"
	"net/http"
	"strings"
)

// PrepareDocument permits only the trusted module entry point and its imports.
// Call before substituting application data into the trusted HTML template.
func PrepareDocument(w http.ResponseWriter, template string) string {
	nonce := rand.Text()
	policy := "default-src 'self'; script-src 'nonce-" + nonce + "' 'strict-dynamic'; script-src-attr 'none'; " +
		"style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; font-src 'self'; " +
		"connect-src 'self' https://ipwho.is https://random-word-api.herokuapp.com; worker-src 'self'; frame-src 'self'; " +
		"object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
	// Inline styles remain available to Element Plus and the sandboxed srcdoc
	// preview. HTTPS images are also needed by that preview's inherited policy.
	w.Header().Set("Content-Security-Policy", policy)
	w.Header().Set("Cache-Control", "no-store")
	return strings.ReplaceAll(template, "__CSP_NONCE__", nonce)
}
