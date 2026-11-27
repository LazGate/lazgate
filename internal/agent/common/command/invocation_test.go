package command

import (
	"context"

	"github.com/google/uuid"

	"os"
	"os/exec"
	"testing"
	"time"
)

func TestSystemdInvocationID(t *testing.T) {
	service := os.Getenv("LAZ_TEST_SYSTEMD_SERVICE")
	if service == "" {
		t.Skip("requires a disposable systemd environment")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id, err := InvocationID(ctx, service)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("VPN service %s invocation %s", service, id)
	unit := "lazgate-identity-test-" + uuid.NewString()
	if raw, err := exec.CommandContext(ctx, "systemd-run", "--unit="+unit, "--property=Type=exec", "/bin/sleep", "30").CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	defer exec.Command("systemctl", "stop", unit).Run()
	first, err := InvocationID(ctx, unit)
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := exec.CommandContext(ctx, "systemctl", "restart", unit).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", raw, err)
	}
	second, err := InvocationID(ctx, unit)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("restart did not change invocation")
	}
}
