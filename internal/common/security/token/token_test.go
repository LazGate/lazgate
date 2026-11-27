package token

import (
	"encoding/json"
	"laz/internal/common/digest"
	"testing"
)

func TestTokenAndHashRoundTrip(t *testing.T) {
	token, err := New()
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(token.String())
	if err != nil || parsed != token {
		t.Fatalf("token parse: %v", err)
	}
	hash := token.Hash()
	parsedHash, err := digest.ParseSHA256(hash.String())
	if err != nil || parsedHash != hash {
		t.Fatalf("hash parse: %v", err)
	}
	value, err := token.Value()
	if err != nil {
		t.Fatal(err)
	}
	var scanned Token
	if err := scanned.Scan(value); err != nil || scanned != token {
		t.Fatalf("token SQL: %v", err)
	}
	if err := scanned.Scan(token.String()); err == nil {
		t.Fatal("accepted text token in binary storage")
	}
	if err := scanned.Scan(make([]byte, 32)); err == nil || scanned != token {
		t.Fatal("accepted zero token or changed value after failed scan")
	}
	var decoded Token
	raw, _ := json.Marshal(token)
	if err := json.Unmarshal(raw, &decoded); err != nil || decoded != token {
		t.Fatalf("token JSON: %v", err)
	}
	for _, value := range []string{"", "invalid", token.String() + "=", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		if _, err := Parse(value); err == nil {
			t.Fatalf("accepted token %q", value)
		}
	}
	if _, err := digest.ParseSHA256("not-a-hash"); err == nil {
		t.Fatal("accepted malformed hash")
	}
}
