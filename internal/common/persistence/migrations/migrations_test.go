package migrations_test

import (
	"database/sql"
	"laz/internal/common/persistence"
	"laz/internal/common/persistence/migrations"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestAgentAndQueueShareSQLiteFile(t *testing.T) {
	for _, queueFirst := range []bool{false, true} {
		name := "agent-first"
		if queueFirst {
			name = "queue-first"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "shared.db")
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			db.SetMaxOpenConns(1)
			openAgent := func() {
				if err := migrations.ApplyWithTable(db, os.DirFS("../../../agent/store/migrations"), "sql", persistence.DialectSQLite, "agent_store_goose_db_version"); err != nil {
					t.Fatal(err)
				}
			}
			openQueue := func() {
				if err := migrations.ApplyWithTable(db, os.DirFS("../../queue/migrations"), "sql", persistence.DialectSQLite, "transport_goose_db_version"); err != nil {
					t.Fatal(err)
				}
			}
			if queueFirst {
				openQueue()
				openAgent()
			} else {
				openAgent()
				openQueue()
			}
			if _, err := db.Exec(`insert into auth_users(connection_id,native_auth_id,native_meta) values(?, 'native', '{}')`, make([]byte, 16)); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`insert into transport_outbox_messages(actor_id,id,type,status,available_at_ms,created_at_ms,expiration_base_ms) values(?,?,'test','pending',1,1,2)`, make([]byte, 16), make([]byte, 16)); err != nil {
				t.Fatal(err)
			}
			for _, table := range []string{"agent_store_goose_db_version", "transport_goose_db_version"} {
				var count int
				if err := db.QueryRow(`select count(*) from ` + table + ` where version_id = 1 and is_applied = true`).Scan(&count); err != nil || count != 1 {
					t.Fatalf("%s: count=%d error=%v", table, count, err)
				}
			}
		})
	}
}

func TestProvidersUseIndependentMigrationSetsOnSameDB(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for i := 0; i < 2; i++ {
		for _, table := range []string{"first", "second"} {
			files := fstest.MapFS{"sql/00001_initial.sql": {Data: []byte("-- +goose Up\ncreate table " + table + " (id integer);\n-- +goose Down\ndrop table " + table + ";\n")}}
			if err := migrations.ApplyWithTable(db, files, "sql", persistence.DialectSQLite, table+"_versions"); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, table := range []string{"first", "second"} {
		if _, err := db.Exec("insert into " + table + " values(1)"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIndependentProvidersCanRunConcurrently(t *testing.T) {
	for _, name := range []string{"one", "two"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			files := fstest.MapFS{"sql/00001_initial.sql": {Data: []byte("-- +goose Up\ncreate table " + name + " (id integer);\n-- +goose Down\ndrop table " + name + ";\n")}}
			if err := migrations.ApplyWithTable(db, files, "sql", persistence.DialectSQLite, name+"_versions"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("insert into " + name + " values(1)"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestUnsupportedDialectRejected(t *testing.T) {
	if err := migrations.Apply(nil, fstest.MapFS{}, ".", persistence.Dialect("invalid")); err == nil {
		t.Fatal("unsupported dialect accepted")
	}
}

func TestNextMigrationPreservesData(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	files := fstest.MapFS{"sql/00001_initial.sql": {Data: []byte("-- +goose Up\ncreate table items (id integer primary key);\n-- +goose Down\ndrop table items;\n")}}
	apply := func() {
		t.Helper()
		if err := migrations.Apply(db, files, "sql", persistence.DialectSQLite); err != nil {
			t.Fatal(err)
		}
	}
	apply()
	if _, err := db.Exec("insert into items(id) values(42)"); err != nil {
		t.Fatal(err)
	}
	files["sql/00002_name.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\nalter table items add column name text not null default 'saved';\n-- +goose Down\nalter table items drop column name;\n")}
	apply()
	apply()
	var name string
	if err := db.QueryRow("select name from items where id = 42").Scan(&name); err != nil || name != "saved" {
		t.Fatalf("data after migration: name=%q err=%v", name, err)
	}
}
