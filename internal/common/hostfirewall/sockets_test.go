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

func TestSSHActivationPreservesPublicBindings(t *testing.T) {
	run := func(_ context.Context, cmd string) (string, error) {
		if strings.Contains(cmd, "ss -6") {
			return `LISTEN 0 128 [2001:db8::8]:2222 [::]:* users:(("systemd",pid=1,fd=5)) cgroup:/system.slice/ssh.socket`, nil
		}
		return `LISTEN 0 128 0.0.0.0:2222 0.0.0.0:* users:(("sshd",pid=80,fd=3))
LISTEN 0 128 127.0.0.1:2222 0.0.0.0:* users:(("sshd",pid=80,fd=4))`, nil
	}
	flows, err := SSHActivationRequirements(t.Context(), run, "192.0.2.9 51000 192.0.2.10 2222", true)
	if err != nil || len(flows) != 2 {
		t.Fatal(flows, err)
	}
	for _, entry := range flows {
		if entry.Source.IsValid() || entry.Port != 2222 {
			t.Fatal(entry)
		}
		if entry.Family == firewall.IPv6 && entry.Destination.String() != "2001:db8::8/128" {
			t.Fatal(entry)
		}
		if entry.Family == firewall.IPv4 && entry.Destination.IsValid() {
			t.Fatal(entry)
		}
	}
}
