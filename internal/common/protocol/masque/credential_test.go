package masque

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"testing"
)

func TestCertificateVerifier(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err := (Credential{PublicKeySPKI: der}).Validate(); err != nil {
		t.Fatal(err)
	}
	wrong, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	wrongDER, _ := x509.MarshalPKIXPublicKey(&wrong.PublicKey)
	ed, _, _ := ed25519.GenerateKey(rand.Reader)
	edDER, _ := x509.MarshalPKIXPublicKey(ed)
	for _, c := range []Credential{{}, {PasswordHash: "hash", PublicKeySPKI: der}, {PublicKeySPKI: wrongDER}, {PublicKeySPKI: edDER}, {PublicKeySPKI: append(append([]byte{}, der...), 0)}, {PublicKeySPKI: make([]byte, 91)}} {
		if c.Validate() == nil {
			t.Fatal("invalid verifier accepted")
		}
	}
}
