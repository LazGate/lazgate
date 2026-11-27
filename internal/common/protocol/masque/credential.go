package masque

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"encoding/base64"
	"errors"
)

// Credential contains public verifiers only, never a private key or password.
type Credential struct {
	PasswordHash  string
	PublicKeySPKI []byte
}

// PublicKeyID validates the canonical P-256 SPKI representation used by MASQUE.
func PublicKeyID(der []byte) (string, error) {
	if len(der) != 91 {
		return "", errors.New("invalid MASQUE P-256 public key")
	}
	key, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return "", errors.New("invalid MASQUE P-256 public key")
	}
	ec, ok := key.(*ecdsa.PublicKey)
	if !ok || ec.Curve != elliptic.P256() {
		return "", errors.New("MASQUE requires a P-256 public key")
	}
	canonical, err := x509.MarshalPKIXPublicKey(ec)
	if err != nil || !bytes.Equal(der, canonical) {
		return "", errors.New("noncanonical MASQUE public key")
	}
	return "spki:" + base64.StdEncoding.EncodeToString(der), nil
}

func (c Credential) Validate() error {
	if c.PasswordHash != "" && len(c.PublicKeySPKI) == 0 {
		return nil
	}
	if c.PasswordHash == "" && len(c.PublicKeySPKI) > 0 {
		_, err := PublicKeyID(c.PublicKeySPKI)
		return err
	}
	return errors.New("MASQUE requires exactly one credential verifier")
}
