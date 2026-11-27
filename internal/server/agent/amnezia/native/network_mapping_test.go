package native

import (
	"net/netip"
	"testing"
)

func TestAWGSubnetOverlap(t *testing.T) {
	subnet := netip.MustParsePrefix("10.8.1.0/24")
	for _, tc := range []struct {
		raw string
		bad bool
	}{{`[{"dst":"default"},{"dst":"192.168.1.0/24"}]`, false}, {`[{"dst":"10.0.0.0/8"}]`, true}, {`[{"dst":"10.8.1.128/25"}]`, true}, {`bad`, true}} {
		if err := checkAWGRoutes(tc.raw, subnet); (err != nil) != tc.bad {
			t.Fatal(tc.raw, err)
		}
	}
}
