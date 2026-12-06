package provisioning

import (
	"net/netip"
	"testing"

	"laz/internal/common/firewall"
)

func TestHysteriaReboundRequirements(t *testing.T) {
	wildcard := firewall.Flow{Direction: firewall.Incoming, Transport: firewall.TCP, Port: 8446}
	bound := netip.MustParsePrefix("192.0.2.1/32")
	for _, tc := range []struct {
		name        string
		family      firewall.Family
		destination netip.Prefix
		bind        string
		keep        bool
		replacement int
	}{
		{name: "IPv4 wildcard stays", family: firewall.IPv4, bind: "0.0.0.0", keep: true},
		{name: "retire unused IPv6", family: firewall.IPv6, bind: "0.0.0.0"},
		{name: "IPv6 wildcard stays", family: firewall.IPv6, bind: "::", keep: true},
		{name: "retire unused IPv4", family: firewall.IPv4, bind: "::"},
		{name: "narrow IPv4 scope", family: firewall.IPv4, bind: "192.0.2.1", replacement: 1},
		{name: "restore wildcard", family: firewall.IPv4, destination: bound, bind: "", replacement: 1},
		{name: "local address needs no rule", family: firewall.IPv4, bind: "127.0.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := wildcard
			old.Family, old.Destination = tc.family, tc.destination
			plan, keep, err := hysteriaReboundRequirements(old, []string{tc.bind})
			if err != nil || keep != tc.keep || len(plan) != tc.replacement {
				t.Fatalf("keep=%t, requirements=%v, error=%v", keep, plan, err)
			}
		})
	}
}
