package native

import (
	"strings"
	"testing"
)

func TestInstallationRefreshesPackageIndexBeforePackageChecks(t *testing.T) {
	checks := InstallationChecks(InterfaceOptions{})
	updated := false
	for _, check := range checks {
		if check.ID == "package_index" {
			if !strings.Contains(check.Script, "sudo -n apt-get -o APT::Update::Error-Mode=any update") {
				t.Fatal("package refresh must fail on repository errors")
			}
			updated = true
		}
		if (check.ID == "headers" || check.ID == "dkms") && !updated {
			t.Fatalf("%s checked before refreshing package index", check.ID)
		}
	}
	if !updated {
		t.Fatal("missing package index refresh")
	}
}
