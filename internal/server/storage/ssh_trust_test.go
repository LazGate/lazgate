package store

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/actor"
)

func TestPostgresSSHTrust(t *testing.T) {
	url := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if url == "" {
		t.Skip("set LAZ_TEST_POSTGRES_URL")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := NewID("ssh").String()
	if _, err = db.Exec("create schema " + quotePostgresIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("drop schema " + quotePostgresIdentifier(schema) + " cascade")
	st, err := OpenPostgres(postgresURLWithSchema(t, url, schema))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	key, err := provisioning.ParseSSHHostKey(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	if err != nil {
		t.Fatal(err)
	}
	ctx := actor.WithContext(context.Background(), actor.Actor{Name: "owner", IdentityID: testUUID("owner")})
	if err = st.ConfirmSSHHostKey(ctx, "127.0.0.1", 22, "", key); err != nil {
		t.Fatal(err)
	}
	if err = st.ConfirmSSHHostKey(ctx, "127.0.0.1", 22, "", key); !errors.Is(err, provisioning.ErrSSHTrust) {
		t.Fatal(err)
	}
	if got, err := st.GetSSHHostKey("127.0.0.1", 22); err != nil || got != key {
		t.Fatal(err)
	}
	if len(st.ListAuditLogs()) != 1 {
		t.Fatal("missing audit")
	}
}

func TestSSHTrustPersistenceAndAudit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "trust.db")
	st, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { st.Close() }()
	newKey := func() provisioning.SSHHostKey {
		_, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewSignerFromKey(private)
		if err != nil {
			t.Fatal(err)
		}
		key, err := provisioning.ParseSSHHostKey(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	first, second := newKey(), newKey()
	ctx := actor.WithContext(context.Background(), actor.Actor{Name: "owner", IdentityID: testUUID("owner")})
	if err = st.ConfirmSSHHostKey(ctx, "127.0.0.1", 22, "", first); err != nil {
		t.Fatal(err)
	}
	if err = st.ConfirmSSHHostKey(ctx, "127.0.0.1", 22, "", second); !errors.Is(err, provisioning.ErrSSHTrust) {
		t.Fatal("stale confirmation accepted", err)
	}
	if err = st.ConfirmSSHHostKey(ctx, "127.0.0.1", 22, first, second); err != nil {
		t.Fatal(err)
	}
	logs := st.ListAuditLogs()
	if len(logs) != 2 || logs[0].Actor != "owner" {
		t.Fatalf("missing audit: %+v", logs)
	}
	st.Close()
	st, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := st.GetSSHHostKey("::ffff:127.0.0.1", 22); err != nil || key != second {
		t.Fatal("trust not persisted", err)
	}
	if key, err := st.GetSSHHostKey("127.0.0.1", 2222); err != nil || key != "" {
		t.Fatal("ports share trust", err)
	}
	if _, err = st.exec("DROP TABLE audit_logs"); err != nil {
		t.Fatal(err)
	}
	if err = st.ConfirmSSHHostKey(ctx, "127.0.0.1", 22, second, first); err == nil {
		t.Fatal("missing audit accepted")
	}
	if key, _ := st.GetSSHHostKey("127.0.0.1", 22); key != second {
		t.Fatal("trust changed despite failed audit")
	}
}
