package managedweb

import "testing"

func TestParseProbe(t *testing.T) {
	for _, tc := range []struct {
		raw              string
		managed, invalid bool
	}{
		{"managed\n", true, false}, {" standalone \n", false, false}, {"", false, true}, {"managed\nstandalone", false, true}, {"unexpected", false, true},
	} {
		got, err := ParseProbe(tc.raw)
		if got != tc.managed || (err != nil) != tc.invalid {
			t.Fatalf("%q: got %v, %v", tc.raw, got, err)
		}
	}
}
