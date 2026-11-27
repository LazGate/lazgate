package pki

import (
	"crypto/x509"
	"encoding/pem"
	"errors"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func PKCS12(identity Identity, caPEM, password string) ([]byte, error) {
	certBlock, _ := pem.Decode([]byte(identity.CertificatePEM))
	keyBlock, _ := pem.Decode([]byte(identity.PrivateKeyPEM))
	caBlock, _ := pem.Decode([]byte(caPEM))
	if certBlock == nil || keyBlock == nil || caBlock == nil {
		return nil, errors.New("incomplete client identity")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, err
	}
	key, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, err
	}
	ca, err := x509.ParseCertificate(caBlock.Bytes)
	if err != nil {
		return nil, err
	}
	return pkcs12.Modern2023.Encode(key, cert, []*x509.Certificate{ca}, password)
}
