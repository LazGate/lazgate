package native

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPrepareDecodesBootID(t *testing.T) {
	const boot = "11111111-1111-4111-8111-111111111111"
	for _, output := range []string{boot + "\n", "apt update output\npackages installed\n" + boot + "\n"} {
		client := New(Options{Execute: func(_ context.Context, script string) (string, error) {
			if !strings.Contains(script, "sh -s 1>&2 <<'AWG_PREPARE'") {
				t.Fatal("preparation stdout is not separated")
			}
			return output, nil
		}})
		got, err := client.Prepare(context.Background())
		if err != nil || got != boot {
			t.Fatalf("%q %v", got, err)
		}
	}
	for _, output := range []string{"", "apt finished", "not-a-boot-id", "00000000-0000-0000-0000-000000000000"} {
		client := New(Options{Execute: func(context.Context, string) (string, error) { return output, nil }})
		if _, err := client.Prepare(context.Background()); err == nil {
			t.Fatalf("accepted %q", output)
		}
	}
	failure := errors.New("SSH interrupted")
	client := New(Options{Execute: func(context.Context, string) (string, error) { return boot, failure }})
	if got, err := client.Prepare(context.Background()); got != "" || !errors.Is(err, failure) {
		t.Fatalf("%q %v", got, err)
	}
}
