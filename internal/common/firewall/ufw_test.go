package firewall

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUFWInspection(t *testing.T) {
	for _, tt := range []struct {
		name, status, output  string
		requireInactive, fail bool
	}{
		{name: "active", status: "printf 'Status: active\nprivate rule text\n'", output: "UFW: active"},
		{name: "inactive", status: "printf 'Status: inactive\n'", output: "UFW: inactive", requireInactive: true},
		{name: "guard", status: "printf 'Status: active\n'", output: "FIREWALL_CONFIGURATION_FAILED", requireInactive: true, fail: true},
		{name: "command failed", status: "printf 'Status: inactive\n'; exit 2", output: "UFW_INSPECTION_FAILED", fail: true},
		{name: "unrecognized output", status: "printf 'unknown\n'", output: "UFW_INSPECTION_FAILED", fail: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, body := range map[string]string{
				"id":  "printf '0\n'",
				"ufw": "test \"$1\" = status || exit 1\n" + tt.status,
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			script := InspectUFW
			if tt.requireInactive {
				script = RequireInactiveUFW
			}
			command := exec.Command("/bin/sh", "-ec", script)
			command.Env = []string{"PATH=" + dir}
			out, err := command.CombinedOutput()
			if (err != nil) != tt.fail || !strings.Contains(string(out), tt.output) || strings.Contains(string(out), "private rule text") {
				t.Fatalf("output %q, error %v", out, err)
			}
		})
	}
}
