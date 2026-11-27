package native

import (
	"context"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestInstallHysteriaUsesPinnedFork(t *testing.T) {
	called := false
	c := New(Options{Execute: func(_ context.Context, _ *ssh.Client, script string) (string, error) {
		called = true
		for _, want := range []string{
			"https://raw.githubusercontent.com/ro-gri/laz-hysteria/app/v2.0.0%2Bhy.2.14.0/scripts/install_server.sh",
			"--version 'v2.0.0+hy.2.14.0'", "set -eu", "trap", "curl -fsSL --retry 3",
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
