package hostfirewall

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"laz/internal/common/firewall"
)

func TestManagementSSHSocketActivation(t *testing.T) {
	ssh, err := firewall.ManagementSSHFlow("192.0.2.9 51000 192.0.2.10 2222")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, owner, unit string
		port              int
		ok                bool
	}{
		{"socket activated", "systemd", "ssh.socket", 2222, true},
		{"other socket", "systemd", "other.socket", 2222, false},
		{"other owner", "other", "ssh.socket", 2222, false},
		{"other port", "systemd", "ssh.socket", 22, false},
		{"sshd", "sshd", "ssh.service", 2222, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(_ context.Context, cmd string) (string, error) {
				addr := "0.0.0.0"
				if strings.Contains(cmd, "ss -6") {
					addr = "[::]"
				}
				return fmt.Sprintf(`tcp LISTEN 0 4096 %s:%d *:* users:(("%s",pid=1,fd=44)) cgroup:/system.slice/%s`, addr, tc.port, tc.owner, tc.unit), nil
			}
			err := CheckActivationSockets(t.Context(), run, []firewall.Requirement{{Flow: ssh, Reason: "Management SSH"}}, true)
			if (err == nil) != tc.ok {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}
