// Package testfixture supplies temporary certificates for isolated systemd tests.
package testfixture

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

const SeedCertificate = `
cd /var/lib/shoes/acme
mkdir -p production/test.example.org
cd production/test.example.org
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 90 -subj /CN=test.example.org -addext subjectAltName=DNS:test.example.org -keyout test.key -out test.crt
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:prime256v1 -out account.key
python3 - <<'PYTHON'
import json,pathlib,time
def read(name):return pathlib.Path(name).read_text()
pathlib.Path("state.json").write_text(json.dumps(dict(directory_url="https://acme-v02.api.letsencrypt.org/directory",domains=["test.example.org"],account_key=read('account.key'),certificate=read('test.crt'),private_key=read('test.key'),retry_at=int(time.time())+86400)))
PYTHON
rm test.key account.key
chmod 600 state.json
cd ../..
chown -R shoes:shoes production
chmod 700 production production/test.example.org
`

func ServerCertificate(t *testing.T) ([]byte, []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{Subject: pkix.Name{CommonName: "host.docker.internal"}, SerialNumber: big.NewInt(1), DNSNames: []string{"host.docker.internal"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	cert, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})
}
