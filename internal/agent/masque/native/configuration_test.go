package native

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pelletier/go-toml/v2"
	"laz/internal/agent/common/command"
	masqueconfig "laz/internal/common/protocol/masque/config"
)

type configurationRunner struct {
	t              *testing.T
	restarts       int
	failRestart    bool
	failValidation bool
	networkScripts []string
}

func (r *configurationRunner) Run(ctx context.Context, argv []string, stdin []byte, _ int) (command.Result, error) {
	if err := ctx.Err(); err != nil {
		return command.Result{}, err
	}
	if len(argv) < 3 || argv[0] != "sudo" || argv[1] != "-n" {
		r.t.Fatalf("unexpected command %v", argv)
	}
	a := argv[2:]
	result := command.Result{}
	switch a[0] {
	case "ip":
		result.Stdout = "[]"
		return result, nil
	case "sh":
		if len(a) != 2 || a[1] != "-s" || !strings.Contains(string(stdin), masqueconfig.NetworkScriptPath) {
			r.t.Fatalf("unexpected network command %v", argv)
		}
		r.networkScripts = append(r.networkScripts, string(stdin))
		return result, nil
	case "cat":
		raw, err := os.ReadFile(a[1])
		result.Stdout = string(raw)
		return result, err
	case "cp", "install":
		raw, err := os.ReadFile(a[len(a)-2])
		if err != nil {
			return result, err
		}
		return result, os.WriteFile(a[len(a)-1], raw, 0640)
	case "mv":
		return result, os.Rename(a[len(a)-2], a[len(a)-1])
	case "rm":
		err := os.Remove(a[len(a)-1])
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
		return result, err
	case "systemctl":
		r.restarts++
		if r.failRestart && r.restarts == 1 {
			return result, errors.New("address already in use")
		}
		return result, nil
	default:
		if filepath.Base(a[0]) != "laz-masque-server" || len(a) != 4 || a[1] != "--config" || a[3] != "check-config" {
			r.t.Fatalf("unexpected command %v", argv)
		}
		if r.failValidation {
			return result, errors.New("invalid TOML")
		}
		raw, err := os.ReadFile(a[2])
		if err != nil {
			return result, err
		}
		var document map[string]any
		return result, toml.Unmarshal(raw, &document)
	}
}

func setupConfiguration(t *testing.T) (*Client, *configurationRunner, []byte) {
	t.Helper()
	dir := t.TempDir()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "vpn.example.com"}, DNSNames: []string{"vpn.example.com"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(dir, "server.crt")
	if err = os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644); err != nil {
		t.Fatal(err)
	}
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz/connect-ip" && r.URL.Path != "/readyz" {
			t.Errorf("unexpected readiness path %s", r.URL.Path)
		}
		w.WriteHeader(200)
	}))
	t.Cleanup(health.Close)
	u, _ := url.Parse(health.URL)
	i := masqueconfig.Integration{Domain: "vpn.example.com", AuthorizationURL: "http://127.0.0.1:28263/authorize", AccountingAddress: "127.0.0.1:9091", HealthAddress: u.Host, CertificatePath: certPath, PrivateKeyPath: filepath.Join(dir, "server.key")}
	settings := masqueconfig.Defaults()
	original, err := masqueconfig.Render(settings, i)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "masque.toml")
	if err = os.WriteFile(path, original, 0640); err != nil {
		t.Fatal(err)
	}
	runner := &configurationRunner{t: t}
	c := New(Options{ConfigPath: path, BinaryPath: "/usr/local/bin/laz-masque-server", ServiceName: "laz-masque", Integration: i, Runtime: command.New(command.WithRunner(runner))})
	t.Cleanup(c.Close)
	settings.Limits.IdleTimeoutSeconds = 120
	raw, _ := json.Marshal(settings)
	return c, runner, raw
}

func TestApplyConfiguration(t *testing.T) {
	c, runner, raw := setupConfiguration(t)
	if err := c.ApplyConfiguration(context.Background(), raw, "vpn.example.com", true); err != nil {
		t.Fatal(err)
	}
	if runner.restarts != 1 {
		t.Fatal(runner.restarts)
	}
	data, _ := os.ReadFile(c.options.ConfigPath)
	if !strings.Contains(string(data), "idle_timeout_secs = 120") {
		t.Fatal(string(data))
	}
	if _, err := os.Stat(c.options.ConfigPath + ".lazgate-settings-previous"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("backup retained", err)
	}
}

func TestApplyConfigurationRollback(t *testing.T) {
	c, runner, raw := setupConfiguration(t)
	runner.failRestart = true
	before, _ := os.ReadFile(c.options.ConfigPath)
	err := c.ApplyConfiguration(context.Background(), raw, "vpn.example.com", true)
	if err == nil || !strings.Contains(err.Error(), "address already in use") || !strings.Contains(err.Error(), "restored") {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(c.options.ConfigPath)
	if string(before) != string(after) || runner.restarts != 2 {
		t.Fatal("rollback failed", runner.restarts)
	}
	expected, err := masqueconfig.NetworkFromNative(before)
	if err != nil || len(runner.networkScripts) != 2 || runner.networkScripts[1] != expected {
		t.Fatal("host network was not restored from previous configuration", err)
	}
}

func TestRejectConfigurationBeforeWrite(t *testing.T) {
	for _, test := range []struct {
		name, domain  string
		invalidNative bool
	}{
		{"IP", "1.2.3.4", false}, {"wrong certificate", "other.example.com", false}, {"native check", "vpn.example.com", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, r, raw := setupConfiguration(t)
			r.failValidation = test.invalidNative
			before, _ := os.ReadFile(c.options.ConfigPath)
			if err := c.ApplyConfiguration(context.Background(), raw, test.domain, false); err == nil {
				t.Fatal("invalid configuration accepted")
			}
			after, _ := os.ReadFile(c.options.ConfigPath)
			if string(before) != string(after) || r.restarts != 0 {
				t.Fatal("active configuration changed")
			}
		})
	}
}
