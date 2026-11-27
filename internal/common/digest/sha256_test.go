package digest

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"testing"
)

func TestSHA256Representations(t *testing.T) {
	input := []byte("archive or certificate bytes")
	value := Sum256(input)
	if value != SHA256(sha256.Sum256(input)) {
		t.Fatal("digest changed")
	}
	parsed, err := ParseSHA256(value.String())
	if err != nil || parsed != value || len(value.String()) != 64 {
		t.Fatal("hex representation changed", err)
	}
	decoded, err := FromBytes(value.Bytes())
	if err != nil || decoded != value {
		t.Fatal("binary representation changed", err)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var result SHA256
	if err = json.Unmarshal(raw, &result); err != nil || result != value {
		t.Fatal("JSON roundtrip failed", err)
	}
	sql, err := value.Value()
	if err != nil || !bytes.Equal(sql.([]byte), value[:]) {
		t.Fatal("SQL representation changed", err)
	}
	if err = result.Scan(sql); err != nil || result != value {
		t.Fatal("SQL roundtrip failed", err)
	}
	for _, bad := range []any{value.String(), []byte{1}} {
		if err = result.Scan(bad); err == nil || result != value {
			t.Fatal("invalid SQL changed hash")
		}
	}
	if err = result.Scan(nil); err != nil || !result.IsZero() {
		t.Fatal("SQL NULL changed", err)
	}
	raw, err = json.Marshal(SHA256{})
	if err != nil || string(raw) != "null" {
		t.Fatal("zero JSON changed", err)
	}
	if _, err = FromBytes(make([]byte, 31)); err == nil {
		t.Fatal("accepted short digest")
	}
	if _, err = ParseSHA256("invalid"); err == nil {
		t.Fatal("accepted malformed hex")
	}
}
