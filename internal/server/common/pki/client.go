package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"time"
)

type Identity struct {
	CertificatePEM string
	PrivateKeyPEM  string
	PublicKeySPKI  []byte
}

func serial() (*big.Int, error) {
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err == nil && n.Sign() == 0 {
		n.SetInt64(1)
	}
	return n, err
}

func NewAuthority(name string, now, expires time.Time) (Identity, error) {
	if name == "" || !expires.After(now) {
		return Identity{}, errors.New("invalid certificate authority lifetime or name")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Identity{}, err
	}
	n, err := serial()
	if err != nil {
		return Identity{}, err
	}
	cert := &x509.Certificate{SerialNumber: n, Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-5 * time.Minute), NotAfter: expires, IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageCRLSign}
	return encode(cert, cert, key, key)
}

func IssueClient(ca Identity, name string, now, expires time.Time) (Identity, error) {
	certBlock, _ := pem.Decode([]byte(ca.CertificatePEM))
	keyBlock, _ := pem.Decode([]byte(ca.PrivateKeyPEM))
	if certBlock == nil || keyBlock == nil {
		return Identity{}, errors.New("invalid client certificate authority")
	}
	parent, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return Identity{}, err
	}
	parsed, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		return Identity{}, err
	}
	parentKey, ok := parsed.(*ecdsa.PrivateKey)
	if expires.After(parent.NotAfter) {
		expires = parent.NotAfter
	}
	if !ok || !parent.IsCA || !parent.BasicConstraintsValid || parent.KeyUsage&x509.KeyUsageCertSign == 0 || !parentKey.PublicKey.Equal(parent.PublicKey) || now.Before(parent.NotBefore) || !expires.After(now) || expires.After(parent.NotAfter) || name == "" {
		return Identity{}, errors.New("invalid client certificate authority or lifetime")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Identity{}, err
	}
	n, err := serial()
	if err != nil {
		return Identity{}, err
	}
	cert := &x509.Certificate{SerialNumber: n, Subject: pkix.Name{CommonName: name}, NotBefore: now.Add(-5 * time.Minute), NotAfter: expires, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, BasicConstraintsValid: true}
	return encode(cert, parent, key, parentKey)
}

func encode(cert, parent *x509.Certificate, key, signer *ecdsa.PrivateKey) (Identity, error) {
	der, err := x509.CreateCertificate(rand.Reader, cert, parent, &key.PublicKey, signer)
	if err != nil {
		return Identity{}, err
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return Identity{}, err
	}
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return Identity{}, err
	}
	return Identity{string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})), public}, nil
}
