package migrations

import (
	"bytes"
	"database/sql"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"laz/internal/common/persistence"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

func TestTemplateTypes(t *testing.T) {
	for _, dialect := range []persistence.Dialect{persistence.DialectSQLite, persistence.DialectPostgres} {
		t.Run(string(dialect), func(t *testing.T) {
			s := templateFS{FS: fstest.MapFS{"a.sql": {Data: []byte(`{{uuid "id"}}; {{binary32 "hash"}}; {{uuidLiteral "b8153482-bb50-4b70-81fa-000000000001"}}`)}}, dialect: dialect}
			raw, err := fs.ReadFile(s, "a.sql")
			if err != nil {
				t.Fatal(err)
			}
			want := `BLOB CHECK ("id" IS NULL OR (typeof("id") = 'blob' AND length("id") = 16)); BLOB CHECK ("hash" IS NULL OR (typeof("hash") = 'blob' AND length("hash") = 32)); X'b8153482bb504b7081fa000000000001'`
			if dialect == persistence.DialectPostgres {
				want = `uuid; bytea CHECK ("hash" IS NULL OR octet_length("hash") = 32); 'b8153482-bb50-4b70-81fa-000000000001'::uuid`
			}
			if string(raw) != want {
				t.Fatalf("got %s, want %s", raw, want)
			}
			f, err := s.Open("a.sql")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			info, err := f.Stat()
			if err != nil || info.Size() != int64(len(raw)) {
				t.Fatalf("rendered size: %v, %v", info, err)
			}
		})
	}
}

func TestTemplateErrors(t *testing.T) {
	for _, source := range []string{`{{uuid "id); DROP TABLE users;--"}}`, `{{binary32 "x y"}}`, `{{uuidLiteral "not-a-uuid"}}`, `{{unknown}}`, `{{.Missing}}`} {
		s := templateFS{FS: fstest.MapFS{"bad.sql": {Data: []byte(source)}}, dialect: persistence.DialectSQLite}
		if _, err := fs.ReadFile(s, "bad.sql"); err == nil || !strings.Contains(err.Error(), "bad.sql") {
			t.Fatalf("source %s: %v", source, err)
		}
	}
}

func TestVariableBinaryTemplate(t *testing.T) {
	for _, dialect := range []persistence.Dialect{persistence.DialectSQLite, persistence.DialectPostgres} {
		s := templateFS{FS: fstest.MapFS{"a.sql": {Data: []byte(`payload {{binary}}, result {{binary}}`)}}, dialect: dialect}
		raw, err := fs.ReadFile(s, "a.sql")
		want := "payload BLOB, result BLOB"
		if dialect == persistence.DialectPostgres {
			want = "payload bytea, result bytea"
		}
		if err != nil || string(raw) != want {
			t.Fatalf("%s: %s %v", dialect, raw, err)
		}
	}
}

func TestSQLiteBinaryConstraints(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	testBinaryConstraints(t, db, persistence.DialectSQLite)
}

func testBinaryConstraints(t *testing.T, db *sql.DB, dialect persistence.Dialect) {
	t.Helper()
	files := fstest.MapFS{"sql/00001_types.sql": {Data: []byte("-- +goose Up\n" + `create table constrained_values(id {{uuid "id"}} not null primary key, digest {{binary32 "digest"}} not null, optional_id {{uuid "optional_id"}}, optional_hash {{binary32 "optional_hash"}});`)}}
	if err := ApplyWithTable(db, files, "sql", dialect, "constraint_versions"); err != nil {
		t.Fatal(err)
	}
	query := "insert into constrained_values(id,digest) values(?,?)"
	var id any = bytes.Repeat([]byte{1}, 16)
	if dialect == persistence.DialectPostgres {
		query = "insert into constrained_values(id,digest) values($1,$2)"
		id = "01010101-0101-0101-0101-010101010101"
	}
	for _, bad := range []any{nil, []byte{}, make([]byte, 31), make([]byte, 33)} {
		if _, err := db.Exec(query, id, bad); err == nil {
			t.Fatalf("accepted invalid digest %v", bad)
		}
	}
	badIDs := []any{nil, "not-a-uuid", []byte{}, make([]byte, 15), make([]byte, 17)}
	if dialect == persistence.DialectPostgres {
		// pgx's UUID codec adapts byte slices before PostgreSQL sees them.
		// Exercise native UUID validation using malformed textual UUID input.
		badIDs = []any{nil, "", "not-a-uuid", strings.Repeat("a", 31), strings.Repeat("a", 33)}
	}
	for _, bad := range badIDs {
		if _, err := db.Exec(query, bad, make([]byte, 32)); err == nil {
			t.Fatalf("accepted invalid UUID %v", bad)
		}
	}
	if dialect == persistence.DialectSQLite {
		if _, err := db.Exec(query, strings.Repeat("x", 16), make([]byte, 32)); err == nil {
			t.Fatal("accepted text UUID")
		}
		if _, err := db.Exec(query, id, strings.Repeat("x", 32)); err == nil {
			t.Fatal("accepted text hash")
		}
	}
	if _, err := db.Exec(query, id, bytes.Repeat([]byte{2}, 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("update constrained_values set optional_id=NULL, optional_hash=NULL"); err != nil {
		t.Fatal(err)
	}
	var digest []byte
	if err := db.QueryRow("select digest from constrained_values").Scan(&digest); err != nil || !bytes.Equal(digest, bytes.Repeat([]byte{2}, 32)) {
		t.Fatalf("roundtrip: %x %v", digest, err)
	}
}

func TestFreshSQLiteStores(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("pragma foreign_keys=on"); err != nil {
		t.Fatal(err)
	}
	testFreshStores(t, db, persistence.DialectSQLite)
}

// Use only an isolated disposable PostgreSQL test database.
func TestFreshPostgresStores(t *testing.T) {
	url := os.Getenv("LAZ_TEST_MIGRATIONS_POSTGRES_URL")
	if url == "" {
		t.Skip("set LAZ_TEST_MIGRATIONS_POSTGRES_URL to a disposable test database")
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	schema := "migration_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := db.Exec("create schema " + schema); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("drop schema " + schema + " cascade")
	if _, err := db.Exec("set search_path to " + schema); err != nil {
		t.Fatal(err)
	}
	testFreshStores(t, db, persistence.DialectPostgres)
	testBinaryConstraints(t, db, persistence.DialectPostgres)
}

func testFreshStores(t *testing.T, db *sql.DB, dialect persistence.Dialect) {
	t.Helper()
	for _, set := range []struct{ path, table string }{
		{"../../../server/storage/migrations", "main_versions"},
		{"../../../server/storage/authmigrations", "auth_versions"},
		{"../../queue/migrations", "queue_versions"},
		{"../../../server/storage/transport/migrations", "transport_versions"},
		{"../../../agent/store/migrations", "agent_versions"},
	} {
		for i := 0; i < 2; i++ {
			if err := ApplyWithTable(db, os.DirFS(set.path), "sql", dialect, set.table); err != nil {
				t.Fatalf("%s: %v", set.path, err)
			}
		}
	}
	for _, column := range []struct{ table, name, kind string }{
		{"users", "id", "uuid"}, {"user_activity", "user_id", "uuid"}, {"usage_records", "request_id", "uuid"}, {"vpn_state_intervals", "id", "uuid"},
		{"auth_sessions", "user_id", "uuid"}, {"auth_sessions", "token_hash", "binary32"}, {"auth_sessions", "refresh_token_hash", "binary32"},
		{"auth_recovery_codes", "code_hash", "binary32"}, {"agent_installations", "certificate_fingerprint_sha256", "binary32"},
		{"connection_group_tokens", "token_hash", "binary32"}, {"user_portal_tokens", "token_encrypted", "text"},
		{"hysteria_masquerade_filesets", "id", "binary32"},
		{"hysteria2_node_configs", "masquerade_fileset_id", "binary32"},
		{"hysteria2_node_configs", "applied_masquerade_fileset_id", "binary32"},
		{"admin_invites", "code_hash", "text"}, {"auth_credentials", "secret_hash", "text"}, {"hysteria2_connection_materials", "password_hash", "text"},
		{"server_events", "id", "uuid"}, {"server_events", "entity_id", "uuid"}, {"audit_logs", "entity_id", "uuid"}, {"server_operations", "current_message_id", "uuid"}, {"server_operations", "lock_key", "text"},
		{"transport_outbox_messages", "actor_id", "uuid"}, {"transport_processed_messages", "id", "uuid"},
		{"transport_outbox_messages", "payload", "binary"}, {"transport_outbox_messages", "result", "binary"},
		{"transport_processed_messages", "result", "binary"},
		{"auth_users", "connection_id", "uuid"}, {"auth_users", "native_auth_id", "text"},
		{"connection_traffic_state", "invocation_id", "uuid"}, {"telemetry_reports", "id", "uuid"}, {"vpn_observation", "run_id", "uuid"},
	} {
		var typ string
		want := column.kind
		if dialect == persistence.DialectSQLite {
			if want != "text" {
				want = "blob"
			}
			if err := db.QueryRow("select type from pragma_table_info(?) where name=?", column.table, column.name).Scan(&typ); err != nil {
				t.Fatal(err)
			}
		} else {
			if want == "binary32" || want == "binary" {
				want = "bytea"
			}
			if err := db.QueryRow("select data_type from information_schema.columns where table_schema=current_schema() and table_name=$1 and column_name=$2", column.table, column.name).Scan(&typ); err != nil {
				t.Fatal(err)
			}
		}
		if strings.ToLower(typ) != want {
			t.Errorf("%s.%s type=%s want=%s", column.table, column.name, typ, want)
		}
	}
	var count int
	if err := db.QueryRow("select count(*) from client_profiles").Scan(&count); err != nil || count != 18 {
		t.Fatalf("seed profiles: %d %v", count, err)
	}
}
