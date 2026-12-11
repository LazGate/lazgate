package hysteria

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"reflect"
	"strings"
	"testing"
	"time"

	"laz/internal/server/agent/amnezia"
	"laz/internal/server/agent/provisioning"
)

func TestNormalizeUsesInternalTrafficStatsAddress(t *testing.T) {
	input := normalize(Hysteria2Request{})
	if input.TrafficStatsListen != "127.0.0.1:25413" {
		t.Fatalf("unexpected stats address: %q", input.TrafficStatsListen)
	}
}

func TestInstallationRequestsExcludeInternalSettings(t *testing.T) {
	for _, tc := range []struct {
		request any
		fields  []string
	}{
		{Hysteria2Request{}, []string{"TrafficStatsEnabled"}},
		{amnezia.AWGRequest{}, []string{"InterfaceName", "InstallerVersion"}},
	} {
		for _, field := range tc.fields {
			if _, ok := reflect.TypeOf(tc.request).FieldByName(field); ok {
				t.Errorf("%T exposes internal setting %s", tc.request, field)
			}
		}
	}
}

func TestHysteriaProvisioningRejectsInvalidServerTrustBeforeBootstrap(t *testing.T) {
	command := Hysteria2Command{Request: Hysteria2Request{BootstrapPassword: "bootstrap-secret"}}
	for _, tt := range []struct {
		name string
		pem  string
	}{
		{name: "missing", pem: ""},
		{name: "malformed", pem: "not a PEM certificate"},
		{name: "non-certificate PEM", pem: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("not-a-key")}))},
		{name: "CA certificate", pem: testServerCertificatePEM(t, true, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, time.Now().Add(time.Hour))},
		{name: "client-only certificate", pem: testServerCertificatePEM(t, false, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, time.Now().Add(time.Hour))},
		{name: "no extended key usage certificate", pem: testServerCertificatePEM(t, false, nil, time.Now().Add(time.Hour))},
		{name: "any extended key usage certificate", pem: testServerCertificatePEM(t, false, []x509.ExtKeyUsage{x509.ExtKeyUsageAny}, time.Now().Add(time.Hour))},
		{name: "expired certificate", pem: testServerCertificatePEM(t, false, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, time.Now().Add(-time.Minute))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			installer := NewInstaller(nil)
			installer.SetAgentServerCertPEM(tt.pem)

			// This call has no reachable SSH target; a trust error proves validation
			// occurred before bootstrap or any remote mutation was attempted.
			bootstrap, err := installer.BootstrapHysteriaInstall(nil, command)
			if err == nil || len(bootstrap.Steps) != 0 {
				t.Fatalf("bootstrap did not stop before remote actions: state=%+v err=%v", bootstrap, err)
			}
		})
	}
}

func TestServerTrustValidationAcceptsUsableServerCertificate(t *testing.T) {
	installer := NewInstaller(nil)
	installer.SetAgentServerCertPEM(testServerCertificatePEM(t, false, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, time.Now().Add(time.Hour)))
	if err := provisioning.ValidateAgentServerTrustMaterial(installer.agentServerCertPEM); err != nil {
		t.Fatalf("usable server certificate rejected: %v", err)
	}
}

func testServerCertificatePEM(t *testing.T, isCA bool, usages []x509.ExtKeyUsage, notAfter time.Time) string {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(time.Now().UnixNano()),
		Subject:               pkix.Name{CommonName: "laz.example"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           usages,
		BasicConstraintsValid: true,
		IsCA:                  isCA,
	}
	if isCA {
		template.KeyUsage |= x509.KeyUsageCertSign
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, privateKey.Public(), privateKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestInitialInstallStateDoesNotPersistBootstrapCredentials(t *testing.T) {
	const password = "root-password-for-bootstrap-only"
	state, err := InitialInstallState(Hysteria2Command{
		Request: Hysteria2Request{
			EnableUFW:          true,
			SSHHost:            "203.0.113.10",
			SSHPort:            22,
			BootstrapUser:      "root",
			BootstrapPassword:  password,
			NodeName:           "test-node",
			MasqueradeURL:      "https://example.com/",
			TrafficStatsListen: "127.0.0.1:25413",
		},
		ServerURL:         "https://laz.example.com",
		AgentGRPCTarget:   "laz.example.com:9443",
		AgentDownloadBase: "https://github.com/ro-gri/lazgate/releases/latest/download",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !state.Input.EnableUFW {
		t.Fatal("lost explicit UFW choice in queued state")
	}
	if !state.Input.TrafficStatsEnabled {
		t.Fatal("installation must enable traffic stats without an API parameter")
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	serialized := string(raw)
	if strings.Contains(serialized, "bootstrap_password") || strings.Contains(serialized, password) || strings.Contains(serialized, "bootstrap_user") {
		t.Fatalf("bootstrap credentials leaked into async install state: %s", serialized)
	}
}
