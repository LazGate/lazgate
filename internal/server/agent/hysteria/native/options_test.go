package native

import (
	"context"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestOptionsPreserveConnectionAndRedaction(t *testing.T) {
	conn := &ssh.Client{}
	calls := 0
	client := New(Options{Secrets: []string{"credential-secret"}, Execute: func(_ context.Context, got *ssh.Client, script string) (string, error) {
		calls++
		if got != conn || !strings.Contains(script, "systemctl restart 'hysteria-server'") {
			t.Fatalf("changed execution: %p %s", got, script)
		}
		return "", errors.New("failure credential-secret")
	}})
	err := client.StartService(context.Background(), conn, "hysteria-server")
	if calls != 1 || err == nil || err.Error() != "failure [redacted]" {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	if New(Options{}).options.Execute != nil {
		t.Fatal("default executor was overridden")
	}
}
