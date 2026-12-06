package hysteria

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	hy2web "laz/internal/common/managedweb"
	"laz/internal/server/agent/hysteria/native"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

func TestInstallConfigurationOrdersNativeCommands(t *testing.T) {
	for _, tt := range []struct {
		managed, failWrite, failFirewall bool
	}{
		{}, {failWrite: true}, {managed: true},
		{managed: true, failWrite: true}, {managed: true, failFirewall: true},
	} {
		managed, failWrite := tt.managed, tt.failWrite
		var calls []string
		client := native.New(native.Options{Execute: func(_ context.Context, _ *ssh.Client, script string) (string, error) {
			switch {
			case script == "sudo sh -c "+agentprovisioning.ShellQuote(hy2web.ProbeScript):
				calls = append(calls, "probe")
				if managed {
					return "managed", nil
				}
				return "standalone", nil
			case script == "sudo sh -c "+agentprovisioning.ShellQuote(hy2web.PrepareScript):
				calls = append(calls, "prepare")
			case strings.HasPrefix(script, "systemctl cat"):
				calls = append(calls, "service")
			case strings.Contains(script, ".lazgate-initial-"):
				calls = append(calls, "write")
				if failWrite {
					return "", errors.New("write failure")
				}
			default:
				calls = append(calls, "route")
			}
			return "", nil
		}})
		r := &runner{Client: client, Input: InstallInput{HysteriaPort: 443, PublicDomain: "vpn.example.com", MasqueradeURL: "https://example.com"}}
		_, err := r.writeConfiguration(context.Background(), nil, "", "stats", func() error {
			calls = append(calls, "firewall")
			if tt.failFirewall {
				return errors.New("shared HTTPS rule rejected")
			}
			return nil
		})
		if (err != nil) != (failWrite || tt.failFirewall) {
			t.Fatal(err)
		}
		want := []string{"probe"}
		if managed {
			want = append(want, "prepare")
		}
		want = append(want, "service", "write")
		if managed && !failWrite {
			want = append(want, "firewall")
			if !tt.failFirewall {
				want = append(want, "route")
			}
		}
		if !slices.Equal(calls, want) {
			t.Fatalf("got %v want %v", calls, want)
		}
	}
}

func TestVerificationFollowupAndSecretRedaction(t *testing.T) {
	for _, tc := range []struct {
		name, log, email string
		fail             bool
		want             string
	}{
		{name: "healthy"}, {name: "native failure", log: "failed credential-secret", fail: true, want: "[redacted]"},
		{name: "missing ACME email", log: "email required", fail: true, want: "Укажите ACME email"},
		{name: "configured ACME email", email: "owner@example.com", log: "email failed", fail: true, want: "recent logs:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := native.New(native.Options{Secrets: []string{"credential-secret"}, Execute: func(_ context.Context, _ *ssh.Client, script string) (string, error) {
				calls++
				if calls == 1 {
					if !strings.Contains(script, "is-active") {
						t.Fatal("verification not first")
					}
					if tc.fail {
						return "", errors.New("service failed")
					}
					return "", nil
				}
				if calls != 2 || !strings.Contains(script, "journalctl") {
					t.Fatal("unexpected verification follow-up")
				}
				return tc.log, nil
			}})
			r := &runner{Client: client, Input: InstallInput{ACMEEmail: tc.email}}
			err := r.verify(context.Background(), nil, "hysteria-server")
			if !tc.fail {
				if err != nil || calls != 1 {
					t.Fatalf("healthy service fetched logs: %v %d", err, calls)
				}
				return
			}
			if err == nil || calls != 2 || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "credential-secret") {
				t.Fatalf("bad failure: %v calls=%d", err, calls)
			}
		})
	}
}
