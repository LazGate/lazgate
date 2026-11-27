package native

import (
	"testing"
)

func TestDiagnosticPrecedence(t *testing.T) {
	for _, tc := range []struct {
		text string
		want FailureKind
	}{
		{"ADDRESS ALREADY IN USE certificate", FailureAddressInUse},
		{"Permission denied connection refused", FailurePermission},
		{"CONNECTION REFUSED acme", FailureConnectionRefused},
		{"ACME failed", FailureCertificate},
		{"unknown", FailureUnknown},
	} {
		if got := ClassifyFailure(tc.text); got != tc.want {
			t.Fatalf("%q: %v", tc.text, got)
		}
	}
	if !MentionsACMEEmail("ACME EMAIL required") || MentionsACMEEmail("unrelated") {
		t.Fatal("email classification changed")
	}
}
