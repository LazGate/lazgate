package util

import (
	"database/sql"
	"encoding/json"
	"testing"

	_ "modernc.org/sqlite"
)

func TestUUIDRepresentations(t *testing.T) {
	id := New()
	if id.Derive("apply") != id.Derive("apply") || id.Derive("apply") == id.Derive("rollback") || id.Derive("apply") == New().Derive("apply") {
		t.Fatal("derived request identifiers must be stable and scoped")
	}
	parsed, err := Parse(id.String())
	if err != nil || parsed != id {
		t.Fatalf("parse: %v, %v", parsed, err)
	}
	raw, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}
	var decoded UUID
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded != id {
		t.Fatalf("JSON: %v", err)
	}
	for _, value := range []string{"", "not-an-id", "00000000-0000-0000-0000-000000000000", "urn:uuid:" + id.String(), id.String()[:32]} {
		if _, err := Parse(value); err == nil {
			t.Fatalf("accepted %q", value)
		}
	}
	for _, value := range [][]byte{nil, make([]byte, 15), make([]byte, 16), make([]byte, 17)} {
		if _, err := FromBytes(value); err == nil {
			t.Fatalf("accepted malformed UUID %x", value)
		}
	}
	if err := decoded.Scan("invalid"); err == nil || decoded != id {
		t.Fatal("failed scan mutated UUID")
	}
}

func TestSQLiteBinaryUUID(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE ids (id BLOB PRIMARY KEY NOT NULL CHECK(typeof(id)='blob' AND length(id)=16))`); err != nil {
		t.Fatal(err)
	}
	id := New()
	if _, err := db.Exec(`INSERT INTO ids VALUES (?)`, id); err != nil {
		t.Fatal(err)
	}
	var stored UUID
	var size int
	var kind string
	if err := db.QueryRow(`SELECT id, length(id), typeof(id) FROM ids WHERE id=?`, id).Scan(&stored, &size, &kind); err != nil {
		t.Fatal(err)
	}
	if stored != id || size != 16 || kind != "blob" {
		t.Fatalf("stored %v %d %s", stored, size, kind)
	}
	if _, err := db.Exec(`INSERT INTO ids VALUES (?)`, New().String()); err == nil {
		t.Fatal("accepted textual UUID")
	}
}
