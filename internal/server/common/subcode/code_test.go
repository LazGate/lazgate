package subcode

import (
	"math"
	"strings"
	"testing"

	"laz/internal/common/security/token"
)

func TestCodeLengths(t *testing.T) {
	key, err := token.New()
	if err != nil {
		t.Fatal(err)
	}
	for ordinal, want := range map[int64]int{1: 13, 64: 13, 65: 14, 4096: 14, 4097: 15, 262144: 15, 262145: 16, math.MaxInt64: 23} {
		code := Derive(key, ordinal, 0)
		if len(code) != want || !Valid(code) || code != Derive(key, ordinal, 0) || code == Derive(key, ordinal, 1) {
			t.Fatalf("invalid code for ordinal %d", ordinal)
		}
	}
	for _, raw := range []string{"", strings.Repeat("x", 12), strings.Repeat("x", 24), "123456789012+", "123456789012/", "123456789012="} {
		if Valid(raw) {
			t.Fatal("invalid alphabet or length accepted")
		}
	}
}
