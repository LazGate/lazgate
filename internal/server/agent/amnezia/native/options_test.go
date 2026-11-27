package native

import (
	"context"
	"errors"
	"testing"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

func TestOptionsKeepSSHAndExecutor(t *testing.T) {
	sshConfig := agentprovisioning.SSHConfig{Host: "host.example", Port: 2222, User: "admin", PrivateKey: "test-key"}
	failure := errors.New("remote command failed")
	calls := 0
	client := New(Options{SSH: sshConfig, Execute: func(context.Context, string) (string, error) { calls++; return "partial output", failure }})
	if client.options.SSH != sshConfig {
		t.Fatal("SSH settings changed")
	}
	if err := client.StartInterface(context.Background()); !errors.Is(err, failure) || calls != 1 {
		t.Fatalf("executor calls=%d err=%v", calls, err)
	}
	// Empty Options preserve the production SSH path, without installing a test hook.
	if New(Options{}).options.Execute != nil {
		t.Fatal("default executor was overridden")
	}
}
