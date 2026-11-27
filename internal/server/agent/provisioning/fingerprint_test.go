package provisioning

import (
	"crypto/x509"
	"testing"

	digest "laz/internal/common/digest"
)

func TestCertificateFingerprintHashesRawDER(t *testing.T) {
	want, err := digest.ParseSHA256("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{Raw: []byte("abc"), RawSubjectPublicKeyInfo: []byte("different bytes")}
	if got := CertificateFingerprint(cert); got != want {
		t.Fatalf("fingerprint=%s, want %s", got, want)
	}
}
