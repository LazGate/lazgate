package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"laz/internal/common/security/token"
	"laz/internal/common/util"
)

func TestWebDomains(t *testing.T) {
	const base = "example.test"
	const admin = "admin." + base
	const client = "client." + base
	const prefix = "/hidden"
	srv := newTestServer(t, Config{PublicBaseURL: "https://" + base, WebPrefix: prefix}, nil)
	handler := srv.Routes()
	for _, tc := range []struct {
		host, path string
		want       int
	}{
		{base, "/", 200}, {base, "/healthz", 200}, {base, prefix + "/login", 404}, {base, "/client/", 404}, {base, "/s/invalid/all", 404},
		{admin, "/?token=do-not-copy", 302}, {admin, "/wrong/path?key=do-not-copy", 302}, {admin, prefix + "/login", 200}, {admin, prefix + "/nonexistent?secret=do-not-copy", 302},
		{admin, prefix + "/assets/vue/client.js", 404}, {admin, prefix + "/assets/vue/admin.js", 200}, {admin, "/s/invalid/all", 302},
		{client, "/", 200}, {client, "/" + token.Token{1}.String(), 200}, {client, "/assets/vue/client.js", 200}, {client, "/assets/vue/admin.js", 404},
		{client, "/assets/vue/manifest.json", 404}, {client, prefix + "/login", 404}, {client, "/healthz", 404}, {client, "/api/v1/configs", 405},
		{client, "/client/v1/configs", 404}, {client, "/export/test", 404}, {client, "/export-group/test", 404}, {client, "/s/invalid/all", 400},
		{"admin.example.test.other", prefix + "/login", 404}, {"unknown.test", "/", 404},
	} {
		r := httptest.NewRequest("GET", "https://"+tc.host+tc.path, nil)
		r.Header.Set("X-Forwarded-Host", admin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s%s got %d want %d", tc.host, tc.path, w.Code, tc.want)
		}
		if tc.want == 302 && (w.Header().Get("Location") != "https://example.test/" || w.Header().Get("Referrer-Policy") != "no-referrer" || strings.Contains(w.Body.String(), "do-not-copy")) {
			t.Error("unsafe redirect")
		}
	}
	for _, host := range []string{admin, client, base} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "https://"+host+cleanupReceiptPath, nil)
		r.Header.Set("X-LazGate-Request", "1")
		handler.ServeHTTP(w, r)
		if (host == admin && w.Code != 403) || (host != admin && w.Code != 404) {
			t.Errorf("receipt on %s: %d", host, w.Code)
		}
	}
	receipt := receiptDelivery("https://example.test:8443", strings.Repeat("ab", 32))(util.New(), util.New(), "")
	if receipt.URL != "https://admin.example.test:8443"+cleanupReceiptPath {
		t.Fatal("incorrect receipt destination")
	}
}
