package main

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"laz/internal/server/admin"
	"laz/internal/server/common/config"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestLocalAdminResetGeneratedPasswordAndLiveStream(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "laz-reset-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	st, err := store.OpenSQLiteWithAuth(filepath.Join(dir, "main.db"), filepath.Join(dir, "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	identity, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "test-owner"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.CreateAdminProfile(model.AdminProfile{IdentityID: identity.ID, Role: model.AdminRoleOwner, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("Old-test-password1!"), bcrypt.MinCost)
	if _, err = st.CreateAuthCredential(model.AuthCredential{IdentityID: identity.ID, Type: model.AuthCredentialTypePassword, Status: model.StatusActive, SecretHash: string(hash)}); err != nil {
		t.Fatal(err)
	}
	auth := admin.NewAuthenticator(admin.AuthConfig{Store: st})
	login, err := auth.LoginWithPassword(identity.Login, "Old-test-password1!")
	if err != nil {
		t.Fatal(err)
	}
	sse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stream, err := st.SessionStreams().Register(r.Context(), st.SessionStreams().Lookup(login.Session.ID, login.Session.TokenHash), login.Session.TokenHash, nil)
		if err != nil {
			http.Error(w, "no session", 403)
			return
		}
		defer stream.Close()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, ": connected\n\n")
		w.(http.Flusher).Flush()
		<-stream.Context().Done()
	}))
	defer sse.Close()
	response, err := sse.Client().Get(sse.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	ended := make(chan error, 1)
	go func() { _, err := io.Copy(io.Discard, response.Body); ended <- err }()
	cfg := config.Config{AdminSocket: filepath.Join(dir, "control", "admin.sock")}
	srv, listener, err := newAdminControl(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	go srv.Serve(listener)
	info, err := os.Stat(cfg.AdminSocket)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("socket permissions", err)
	}
	request := func() string {
		conn, err := net.Dial("unix", cfg.AdminSocket)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		password, err := resetThroughConnection(conn, identity.Login)
		if err != nil {
			t.Fatal(err)
		}
		if err := admin.ValidateAdminPassword(identity.Login, password); err != nil {
			t.Fatal("generated password violates policy", err)
		}
		return password
	}
	password := request()
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SSE survived reset")
	}
	if _, _, ok := auth.AuthenticateSessionToken(login.SessionToken.String()); ok {
		t.Fatal("old access accepted")
	}
	if _, err := auth.LoginWithPassword(identity.Login, "Old-test-password1!"); !errors.Is(err, admin.ErrInvalidCredentials) {
		t.Fatal("old password accepted")
	}
	limited, err := auth.LoginWithPassword(identity.Login, password)
	if !errors.Is(err, admin.ErrPasswordChangeRequired) || !limited.MustChangePassword {
		t.Fatal("temporary password did not require change", err)
	}
	next := request()
	if password == next {
		t.Fatal("password reused")
	}
	if _, err := auth.ChangePassword(limited.PasswordChangeToken.String(), "Final-test-password2!"); err == nil {
		t.Fatal("old change permission survived")
	}
	limited, err = auth.LoginWithPassword(identity.Login, next)
	if !errors.Is(err, admin.ErrPasswordChangeRequired) {
		t.Fatal(err)
	}
	final, err := auth.ChangePassword(limited.PasswordChangeToken.String(), "Final-test-password2!")
	if err != nil || final.SessionToken.IsZero() {
		t.Fatal("mandatory change failed", err)
	}
	logs, err := st.QueryAuditLogs(model.AuditQuery{Action: "admin.password_reset", Limit: 10})
	if err != nil || len(logs) != 2 {
		t.Fatal("audit missing", err)
	}
	for _, entry := range logs {
		if strings.Contains(entry.Details, password) || strings.Contains(entry.Details, next) {
			t.Fatal("secret in audit")
		}
	}
	if _, _, err := newAdminControl(cfg, st); err == nil {
		t.Fatal("active socket replaced")
	}
}

func TestAdminCLIRejectsPasswordArguments(t *testing.T) {
	if err := runAdminCLI([]string{"reset-password", "owner", "secret"}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("unexpected argument handling")
	}
}

func TestAdminSocketRefusesPublicDirectory(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "laz-perm-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := newAdminControl(config.Config{AdminSocket: filepath.Join(dir, "admin.sock")}, nil); err == nil {
		t.Fatal("public directory accepted")
	}
}
