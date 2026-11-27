package admin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSystemSummary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secret.db")
	if err := os.WriteFile(path, make([]byte, 4096), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+"-wal", make([]byte, 1024), 0600); err != nil {
		t.Fatal(err)
	}
	s := SystemInfo{Backend: "sqlite", Version: "test", StartedAt: time.Now().Add(-time.Hour), Databases: []DatabaseTarget{{Role: "main", Address: path}, {Role: "auth", Address: path + "missing"}}}
	v := s.Snapshot(context.Background(), "Service", "Europe/Moscow", "https://secret:password@example.test/?token=private#secret")
	if v.UptimeSeconds < 3600 || v.Name != "Service" || v.Timezone != "Europe/Moscow" || v.PublicURL != "https://example.test/" {
		t.Fatalf("unexpected summary: %+v", v)
	}
	db := v.Databases[0]
	if db.SizeBytes == nil || *db.SizeBytes != 4096 || db.WALBytes == nil || *db.WALBytes != 1024 || db.FreeBytes == nil {
		t.Fatalf("unexpected database: %+v", db)
	}
	if v.Databases[1].SizeBytes != nil {
		t.Fatal("missing database must not look empty")
	}
	b, _ := json.Marshal(v)
	for _, forbidden := range []string{path, "secret", "password", "private"} {
		if strings.Contains(string(b), forbidden) {
			t.Fatalf("response exposes %s", forbidden)
		}
	}
	if err := os.Remove(path + "-wal"); err != nil {
		t.Fatal(err)
	}
	if db := sqliteSummary(s.Databases[0]); db.WALBytes == nil || *db.WALBytes != 0 {
		t.Fatal("absent WAL must be zero")
	}
}

func TestSystemSummaryMemoryAndPostgresUnavailable(t *testing.T) {
	for _, path := range []string{":memory:", "file:test?mode=memory"} {
		if v := sqliteSummary(DatabaseTarget{Address: path}); v.SizeBytes != nil || v.FreeBytes != nil {
			t.Fatal("memory database reports disk usage")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	v := (SystemInfo{Backend: "postgres", Databases: []DatabaseTarget{{Role: "main", Address: "postgres://secret:password@127.0.0.1:1/test"}}}).Snapshot(ctx, "", "UTC", "javascript:alert(1)")
	if v.PublicURL != "" || v.Databases[0].SizeBytes != nil || v.Databases[0].FreeBytes != nil {
		t.Fatalf("unavailable remote database: %+v", v)
	}
}
