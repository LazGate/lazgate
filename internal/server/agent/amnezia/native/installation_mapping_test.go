package native

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPollDecodesNativeVocabulary(t *testing.T) {
	const boot = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		stage, exit string
		state       InstallerState
		reboot      bool
	}{
		{"absent", "0", InstallerComplete, false},
		{"99", "0", InstallerComplete, false},
		{"2", "running", InstallerPending, true},
		{"3", "1", InstallerPending, true},
		{"2", "0", InstallerStopped, true},
		{"3", "42", InstallerStopped, true},
		{"unknown", "running", InstallerPending, false},
		{"unknown", "unknown", InstallerStopped, false},
	} {
		client := New(Options{Execute: func(context.Context, string) (string, error) {
			return boot + "\n" + tc.stage + "\n" + tc.exit + "\n", nil
		}})
		status, err := client.Poll(context.Background())
		if err != nil || status.BootID != boot || status.State != tc.state || status.RebootStage != tc.reboot {
			t.Fatalf("%+v: %+v %v", tc, status, err)
		}
		if !strings.Contains(status.Failure().Error(), "step "+tc.stage+" exited "+tc.exit) {
			t.Fatal("lost native diagnostic")
		}
	}
	for _, raw := range []string{"", boot + "\n99", boot + "\n99\n0\nextra", "invalid\n99\n0"} {
		client := New(Options{Execute: func(context.Context, string) (string, error) { return raw, nil }})
		if _, err := client.Poll(context.Background()); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
	failure := errors.New("connection lost")
	client := New(Options{Execute: func(context.Context, string) (string, error) { return "partial", failure }})
	if _, err := client.Poll(context.Background()); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}
