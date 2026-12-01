package native

import (
	"strings"
	"testing"
)

// Refresh is owned by provisioning.PreparePackages before native checks.
func TestInstallationChecksDoNotRefreshTwice(t *testing.T) {
	for _, check := range InstallationChecks(InterfaceOptions{}) {
		if strings.Contains(check.Script, "apt-get") {
			t.Fatal("native diagnostics must not mutate package indexes")
		}
	}
}
