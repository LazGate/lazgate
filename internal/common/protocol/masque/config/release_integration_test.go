package config

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"laz/internal/server/common/pki"
)

// Opt-in validation against an extracted Linux release, without host networking
// or privileges. The runtime image must match the artifact architecture.
func TestReleasedBinaryConfig(t *testing.T) {
	release, image := os.Getenv("MASQUE_RELEASE_DIR"), os.Getenv("MASQUE_RUNTIME_IMAGE")
	if release == "" || image == "" {
		t.Skip("set MASQUE_RELEASE_DIR and MASQUE_RUNTIME_IMAGE")
	}
	release, err := filepath.Abs(release)
	if err != nil {
		t.Fatal(err)
	}
	fixture := t.TempDir()
	ca, err := pki.NewAuthority("Test", time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"vpn.example.com"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"server.crt": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), "server.key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})), "client-ca.pem": ca.CertificatePEM} {
		if err := os.WriteFile(filepath.Join(fixture, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []AuthMode{Basic, ClientCertificate} {
		t.Run(string(mode), func(t *testing.T) {
			c := Defaults()
			c.AuthMode = mode
			c.Listeners = append(c.Listeners, Listener{HTTP2, 8443})
			i := integration()
			i.BindIPv6 = true
			i.OutgoingIPv6 = true
			i.CertificatePath, i.PrivateKeyPath, i.ClientCAPath = "/fixture/server.crt", "/fixture/server.key", "/fixture/client-ca.pem"
			raw, err := Render(c, i)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(fixture, "masque.toml"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			command := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "-v", release+":/release:ro", "-v", fixture+":/fixture:ro", image, "/release/bin/laz-masque-server", "--config", "/fixture/masque.toml", "check-config")
			if out, err := command.CombinedOutput(); err != nil {
				t.Fatalf("release rejected managed configuration: %v\n%s", err, out)
			}
		})
	}
}
