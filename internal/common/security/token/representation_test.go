package token

import (
	"crypto/sha256"
	"testing"

	"laz/internal/common/digest"
)

func TestTokenRepresentationAndHash(t *testing.T) {
	token, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if token.IsZero() || len(token.String()) != 43 {
		t.Fatal("invalid generated token")
	}
	parsed, err := Parse(token.String())
	if err != nil || parsed != token {
		t.Fatalf("token round trip: %v", err)
	}
	want := sha256.Sum256([]byte(token.String()))
	if token.Hash() != digest.SHA256(want) {
		t.Fatal("hash must cover base64url wire representation")
	}
}
