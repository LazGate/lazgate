package server

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"laz/internal/server/common/model"
)

func TestAdminLogoutClosesOpenSSE(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, st)
	session, token := createRouteTestAdminSession(t, srv, st, "stream-owner", model.AdminRoleOwner)
	server := httptest.NewServer(srv.Routes())
	defer server.Close()
	client := server.Client()
	client.Timeout = 3 * time.Second
	cookie := &http.Cookie{Name: srv.adminAuth.CookieName(), Value: token}
	req, err := http.NewRequest(http.MethodGet, server.URL+"/admin/api/v1/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "admin.localhost"
	req.AddCookie(cookie)
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(response.Body)
		t.Fatal(response.StatusCode, string(raw))
	}
	reader := bufio.NewReader(response.Body)
	line, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(line, "connected") {
		t.Fatal(line, err)
	}
	logout, err := http.NewRequest(http.MethodPost, server.URL+"/admin/api/v1/auth/logout", nil)
	if err != nil {
		t.Fatal(err)
	}
	logout.Host = "admin.localhost"
	logout.AddCookie(cookie)
	logout.Header.Set("Origin", "http://admin.localhost")
	logout.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(session.ID))
	result, err := client.Do(logout)
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()
	if result.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(result.Body)
		t.Fatal(result.StatusCode, string(raw))
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(session.TokenHash); err == nil {
		t.Fatal("logout kept session active")
	}
	done := make(chan string, 1)
	go func() { raw, _ := io.ReadAll(reader); done <- string(raw) }()
	select {
	case raw := <-done:
		if strings.Contains(raw, "data:") {
			t.Fatal("event sent after logout", raw)
		}
	case <-time.After(time.Second):
		t.Fatal("logout left SSE open")
	}
}
