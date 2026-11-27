package native

import (
	"errors"
	"testing"
)

func TestInstallerDiagnosticCodes(t *testing.T) {
	for _, tc := range []struct {
		text string
		want FailureKind
	}{
		{"exit: MISSING_KERNEL_HEADERS", "MISSING_KERNEL_HEADERS"},
		{"UNSUPPORTED_OS INSTALLER_FAILED", "UNSUPPORTED_OS"},
		{"unknown", ""},
	} {
		if got := FailureCode(errors.New(tc.text)); got != tc.want {
			t.Fatalf("%q: %q", tc.text, got)
		}
	}
}
