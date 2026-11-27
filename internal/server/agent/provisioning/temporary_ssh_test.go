package provisioning

import (
	"context"
	"errors"
	"testing"
)

func TestTemporarySSHAddressScopeAndValidation(t *testing.T) {
	ctx, err := WithTemporarySSHAddress(context.Background(), "192.0.2.1", 22, "2001:db8::1")
	if err != nil {
		t.Fatal(err)
	}
	if got := temporarySSHHost(ctx, "192.0.2.1", 22); got != "2001:db8::1" {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		host string
		port int
	}{{"192.0.2.2", 22}, {"192.0.2.1", 2222}} {
		if got := temporarySSHHost(ctx, tc.host, tc.port); got != tc.host {
			t.Fatal("redirected another participant", got)
		}
	}
	if temporarySSHHost(context.Background(), "192.0.2.1", 22) != "192.0.2.1" {
		t.Fatal("escaped context")
	}
	for _, value := range []string{"", "auto", "example.com", "127.0.0.1:22", "fe80::1%eth0"} {
		if _, err := WithTemporarySSHAddress(context.Background(), "192.0.2.1", 22, value); err == nil {
			t.Fatal("accepted", value)
		}
	}
}

func TestTemporarySSHKeepsHostKeyVerification(t *testing.T) {
	cfg, attempts := sshTestServer(t, nil)
	actual := cfg.Host
	cfg.Host = "192.0.2.1"
	ctx, err := WithTemporarySSHAddress(context.Background(), cfg.Host, cfg.Port, actual)
	if err != nil {
		t.Fatal(err)
	}
	good := cfg.Trust
	other, _ := sshTestServer(t, nil)
	cfg.Trust = other.Trust
	if _, err = DialSSH(ctx, cfg); !errors.Is(err, ErrSSHTrust) {
		t.Fatal(err)
	}
	if attempts.Load() != 0 {
		t.Fatal("authenticated before trust check")
	}
	cfg.Trust = good
	c, err := DialSSH(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if cfg.Host != "192.0.2.1" {
		t.Fatal("changed saved address")
	}
}
