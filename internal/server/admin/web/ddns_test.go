package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	store "laz/internal/server/storage"
)

func TestDDNSInspectionRequiresTrustedSSHKeyForAutomaticAddresses(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	app := &App{store: st}
	request := httptest.NewRequest(http.MethodPost, "/nodes/install-dns-records", strings.NewReader(`{
		"entry_id":"10000000-0000-4000-8000-000000000001", "subdomain":"vpn",
		"ip_mode":"dual", "ipv4":"auto", "ipv6":"auto",
		"ssh":{"host":"192.0.2.10","port":22,"user":"root"}
	}`))
	response := httptest.NewRecorder()
	app.ddnsInspectInstallation(response, request)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "SSH host key is untrusted") {
		t.Fatalf("expected an SSH trust conflict, got %d: %s", response.Code, response.Body.String())
	}
}
