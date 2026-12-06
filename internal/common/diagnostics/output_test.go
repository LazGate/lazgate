package diagnostics

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestOutputHeadTail(t *testing.T) {
	const marker = "\n...<middle omitted>...\n"
	for _, size := range []int{6000, 8001, 12000, 12001, 20000} {
		raw := strings.Repeat("a", size-4) + "last"
		want := raw
		if size > 12000 {
			want = raw[:6000] + marker + raw[len(raw)-6000:]
		}
		got := Output(raw)
		if got != want || Output(got) != got {
			t.Fatalf("size %d: changed retained output", size)
		}
	}
	raw := strings.Repeat("Ж🙂", 3000)
	if got := Output(raw); !utf8.ValidString(got) || len(got) > 12000+len(marker) {
		t.Fatal("invalid UTF-8 or exceeded bound")
	}
	if got := Output(strings.Repeat("x", 7000) + " token=hidden " + strings.Repeat("y", 7000)); got != Redacted {
		t.Fatal("sensitive middle was not redacted")
	}
}

func TestFullOutputMatchesPreviewCredentialRulesWithoutTruncation(t *testing.T) {
	for _, label := range []string{"psk=", "api_key=", "Cookie: ", "passwd=", "password=", "pass-hash=", "password_hash=", "private key=", "preshared_key=", "pre-shared key=", "header_protection-key=", "secret_key=", "encryption-key=", "sshkey=", "Authorization: ", "invite_code=", "Bearer ", "--api-key "} {
		raw := "diagnostic\n" + label + "fixture-sensitive-value"
		if FullOutput(raw) != Redacted || Output(raw) != Redacted {
			t.Errorf("different credential rules: %s", label)
		}
	}
	raw := strings.Repeat("normal diagnostic\n", 2000)
	if FullOutput(raw) != raw {
		t.Fatal("full output was truncated")
	}
}
