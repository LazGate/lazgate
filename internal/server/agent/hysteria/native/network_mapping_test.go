package native

import (
	"testing"
)

func TestListenerDecodingVariants(t *testing.T) {
	for _, tc := range []struct {
		line, requested string
		overlap         bool
	}{
		{"LISTEN 0 128 [::]:443 [::]:*", ":443", true},
		{"LISTEN 0 128 :::443 *:*", "127.0.0.1:443", true},
		{"LISTEN 0 128 *:443 *:*", ":443", true},
		{"LISTEN 0 128 127.0.0.1:443 *:*", "192.0.2.1:443", false},
		{"LISTEN 0 128 [::1]:443 *:*", "[::1]:443", true},
		{"LISTEN 0 128 *:80 *:*", ":443", false},
	} {
		parsed := ParseTCPListeners("malformed\n" + tc.line + "\n")
		if len(parsed) != 1 || parsed[0].Overlaps(tc.requested) != tc.overlap {
			t.Fatalf("%q: %+v", tc.line, parsed)
		}
	}
}
