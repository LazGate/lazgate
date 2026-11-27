package native

import (
	"context"
	"errors"
	"reflect"
	"syscall"
	"testing"
)

func TestNativeStatusAndRestartDecoding(t *testing.T) {
	failure := errors.New("exit status 1")
	for _, tc := range []struct {
		out                 string
		commandErr, wantErr error
		want                string
	}{
		{out: " active\n", want: "active"},
		{out: "inactive\n", want: "inactive"},
		{out: "failed\n", want: "failed"},
		{out: " \n", wantErr: ErrEmptyStatus},
		{out: "failed\n", commandErr: failure, wantErr: failure, want: "failed"},
	} {
		client := New(Options{ServiceName: "hysteria-server", Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name != "systemctl" || !reflect.DeepEqual(args, []string{"show", "hysteria-server", "--property=ActiveState", "--value"}) {
				t.Fatalf("unexpected status command: %s %v", name, args)
			}
			return []byte(tc.out), tc.commandErr
		}})
		got, err := client.Status(context.Background())
		if got != tc.want || !errors.Is(err, tc.wantErr) {
			t.Fatalf("status %q: %q %v", tc.out, got, err)
		}
	}
	for _, output := range []string{"ADDRESS ALREADY IN USE", "other failure"} {
		client := New(Options{BaseURL: "", Secret: "", Run: func(context.Context, string, ...string) ([]byte, error) { return []byte(output), failure }})
		got, err := client.Restart(context.Background())
		if got != output || err.Error() != failure.Error() || !errors.Is(err, failure) || errors.Is(err, syscall.EADDRINUSE) != (output == "ADDRESS ALREADY IN USE") {
			t.Fatalf("restart: %q %v", got, err)
		}
	}
}
