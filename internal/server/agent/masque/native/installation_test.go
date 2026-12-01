package native_test

import (
	"context"
	"errors"
	"laz/internal/server/agent/masque/native"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRootPreflightPlansMissingSudo(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"id", "apt-get", "curl", "ss"} {
		body := "#!/bin/sh\nexit 0\n"
		if name == "id" {
			body = "#!/bin/sh\necho 0\n"
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	p := preflight.Installation{IPv6: provisioning.IPv6Off, Commands: []preflight.Command{{ID: "masque:system", Script: native.SystemRequirements}}}
	report := preflight.CheckInstallation(context.Background(), p, func(ctx context.Context, script string) (string, error) {
		switch {
		case script == provisioning.InspectPlatform:
			return "ubuntu\n24.04\nx86_64\n6.8", nil
		case strings.Contains(script, "apt-get install"):
			t.Fatal("preflight installed a package")
		case strings.Contains(script, "dpkg-query") && strings.Contains(script, "'sudo'"):
			return "", errors.New("sudo absent")
		case script == native.SystemRequirements:
			cmd := exec.CommandContext(ctx, "/bin/sh", "-c", strings.ReplaceAll(script, "/run/systemd/system", root))
			cmd.Env = []string{"PATH=" + root}
			out, err := cmd.CombinedOutput()
			return string(out), err
		}
		return "", nil
	})
	if !report.OK || report.PackagePlan == nil || !slices.Contains(report.PackagePlan.Missing, "sudo") {
		t.Fatalf("missing sudo blocked root installation: %+v", report)
	}
}
