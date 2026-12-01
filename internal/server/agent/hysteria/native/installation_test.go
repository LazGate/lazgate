package native

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"laz/internal/server/agent/provisioning"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestInstallHysteriaUsesPinnedFork(t *testing.T) {
	called := false
	c := New(Options{Execute: func(_ context.Context, _ *ssh.Client, script string) (string, error) {
		called = true
		for _, want := range []string{
			"https://github.com/ro-gri/laz-hysteria/releases/download/", "hysteria-linux-", "sha256sum -c -", "User=hysteria",
			"v2.0.1+hy.2.14.0", "hashes.txt", "--config /etc/hysteria/config.yaml", "set -eu", "trap", "--retry 3",
		} {
			if !strings.Contains(script, want) {
				t.Fatalf("installer missing %q", want)
			}
		}
		return "", nil
	}})
	if err := c.InstallHysteria(context.Background(), nil); err != nil || !called {
		t.Fatalf("installation: called=%v err=%v", called, err)
	}
}

func TestInstallHysteriaPropagatesFailure(t *testing.T) {
	c := New(Options{Execute: func(context.Context, *ssh.Client, string) (string, error) {
		return "", errors.New("installer failed")
	}})
	if err := c.InstallHysteria(context.Background(), nil); err == nil {
		t.Fatal("installation failure was ignored")
	}
}

func TestReleaseChecksumVerification(t *testing.T) {
	body := []byte("fixture Hysteria binary\n")
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	for _, tc := range []struct {
		name, manifest string
		ok             bool
	}{
		{"release workflow path", digest + "  build/hysteria-linux-arm64\n", true},
		{"plain asset name", digest + "  hysteria-linux-arm64\n", true},
		{"wrong architecture", digest + "  build/hysteria-linux-amd64\n", false},
		{"wrong digest", strings.Repeat("0", 64) + "  build/hysteria-linux-arm64\n", false},
		{"duplicate entries", digest + "  hysteria-linux-arm64\n" + digest + "  build/hysteria-linux-arm64\n", false},
		{"invalid digest", "not-a-sha256  hysteria-linux-arm64\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "hysteria"), body, 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "hashes.txt"), []byte(tc.manifest), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "-c", "set -eu\narch=arm64\ntmp="+provisioning.ShellQuote(dir)+"\n"+releaseChecksumScript)
			output, err := cmd.CombinedOutput()
			if (err == nil) != tc.ok {
				t.Fatalf("verification: %v: %s", err, output)
			}
		})
	}
	if strings.Contains(installHysteriaScript, "prepare-runtime") || strings.Contains(installHysteriaScript, "/var/lib/hysteria/runtime") {
		t.Fatal("adapter still enabled")
	}
}
