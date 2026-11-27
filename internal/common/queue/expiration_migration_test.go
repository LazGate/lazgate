package queue

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"laz/internal/common/persistence"
	migrations "laz/internal/common/persistence/migrations"
	"laz/internal/common/persistence/sqlutil"
)

func TestExpirationBaseMigration(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "old.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		testExpirationBaseMigration(t, db, persistence.DialectSQLite)
	})
	t.Run("postgres", func(t *testing.T) {
		url := os.Getenv("LAZ_TEST_POSTGRES_URL")
		if url == "" {
			t.Skip("LAZ_TEST_POSTGRES_URL required")
		}
		admin, err := sql.Open("pgx", url)
		if err != nil {
			t.Fatal(err)
		}
		defer admin.Close()
		schema := fmt.Sprintf("expiration_migration_%d", time.Now().UnixNano())
		if _, err := admin.Exec("create schema " + schema); err != nil {
			t.Fatal(err)
		}
		defer admin.Exec("drop schema " + schema + " cascade")
		db, err := sql.Open("pgx", postgresURLWithSearchPath(t, url, schema))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		testExpirationBaseMigration(t, db, persistence.DialectPostgres)
	})
}

func testExpirationBaseMigration(t *testing.T, db *sql.DB, dialect persistence.Dialect) {
	oldFS := fstest.MapFS{}
	entries, err := fs.ReadDir(migrationFS, "migrations/sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= "00006_" {
			continue
		}
		name := "migrations/sql/" + e.Name()
		data, err := migrationFS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		oldFS[name] = &fstest.MapFile{Data: data}
	}
	if err := migrations.ApplyWithTable(db, oldFS, "migrations/sql", dialect, migrationTable); err != nil {
		t.Fatal(err)
	}
	rebind, err := sqlutil.NewRebinder(dialect)
	if err != nil {
		t.Fatal(err)
	}
	s := &SQLStore{db: db, dialect: dialect, rebind: rebind}
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	cases := []struct {
		typ string
		ttl time.Duration
	}{
		{"traffic_batch", 72 * time.Hour}, {"vpn_state", 72 * time.Hour},
		{"awg.install.prepare", 95 * time.Minute}, {"awg.install.poll", 95 * time.Minute},
		{"hysteria.install.connect", 30 * time.Minute}, {"hysteria.uninstall.cleanup", 30 * time.Minute},
		{"settings.rollback", 48 * time.Hour}, {"agent.settings.apply", 48 * time.Hour},
		{"node.auth.refresh", 15 * time.Minute}, {"node.restart", time.Hour},
	}
	for _, c := range cases {
		// AWG's operation base predates creation of its later steps.
		base := now.Add(-time.Hour)
		created := base
		if strings.HasPrefix(c.typ, "awg.") {
			created = now
		}
		_, err := s.exec(ctx, `insert into transport_outbox_messages(actor_id,id,type,status,available_at_ms,expires_at_ms,created_at_ms) values(?,?,?,'pending',?,?,?)`, ServerActorID, testID(c.typ), c.typ, now.UnixMilli(), base.Add(c.ttl).UnixMilli(), created.UnixMilli())
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.prepared.close(); err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(db, dialect); err != nil {
		t.Fatal(err)
	}
	s = &SQLStore{db: db, dialect: dialect, rebind: rebind}
	defer s.prepared.close()
	for _, c := range cases {
		var base int64
		if err := s.queryRow(ctx, `select expiration_base_ms from transport_outbox_messages where id=?`, testID(c.typ)).Scan(&base); err != nil || base != now.Add(-time.Hour).UnixMilli() {
			t.Fatalf("%s base=%d err=%v", c.typ, base, err)
		}
	}
	rows, err := db.Query(`select * from transport_processed_messages where 1=0`)
	if err != nil {
		t.Fatal(err)
	}
	cols, err := rows.Columns()
	rows.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cols, []string{"actor_id", "id", "type", "status", "result", "error", "processed_at_ms"}) {
		t.Fatal("unexpected log columns", cols)
	}
	rows, err = db.Query(`select * from transport_inbox_messages where 1=0`)
	if err == nil {
		rows.Close()
		t.Fatal("obsolete inbox table remains")
	}

}
