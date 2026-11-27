package cascade

import (
	"net/netip"
	"os/exec"
	"strings"
	"testing"
)

func TestLinuxRoutingExplicitSourcesAndNoFailOpen(t *testing.T) {
	sources := []LinuxSource{{Name: "amnezia", Interface: "awg0", Policy: Policy{Default: Tunnel, Rules: []Rule{{Kind: Network, Values: []string{"10.1.0.0/16"}, Action: Direct}}}}, {Name: "masque", LocalUser: "masque", Interface: "masque0", Policy: Policy{Default: Direct, Rules: []Rule{{Kind: Country, Values: []string{"RU"}, Action: Tunnel}}}}}
	script, err := LinuxRoutingScript(sources, CountryPrefixes{"RU": {netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("2001:db8::/32")}}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"-A LZC_IN -i awg0 -j LZC_S0", "-A LZC_IN -i masque0 -j LZC_S1", "--uid-owner masque", "--ctdir REPLY -j RETURN", "ip -4 route replace unreachable default", "ip -6 route replace unreachable default", "--noflush", "add lzc_6_1_0_new 2001:db8::/32", "default dev lz-awg-out"} {
		if !strings.Contains(script, want) {
			t.Errorf("missing %s", want)
		}
	}
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("shell syntax: %s %v", out, err)
	}
	single, err := LinuxRoutingScript(sources[:1], nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(single, "--uid-owner masque") || strings.Contains(single, "-i masque0") {
		t.Fatal("unenrolled MASQUE intercepted")
	}
	if strings.Contains(single, "ip -6 route replace default dev") {
		t.Fatal("IPv6 bypass enabled")
	}
}

func TestLinuxRoutingRejectsUnknownCountryAndSelectors(t *testing.T) {
	for _, s := range []LinuxSource{
		{Name: "awg", Interface: "awg0;id", Policy: Policy{Default: Tunnel}},
		{Name: "awg", Interface: OutgoingInterface, Policy: Policy{Default: Tunnel}},
		{Name: "awg", Interface: "awg0", Policy: Policy{Default: Tunnel, Rules: []Rule{{Kind: Country, Values: []string{"RU"}, Action: Direct}}}},
		{Name: "awg", Interface: "awg0", Policy: Policy{Default: Tunnel, Rules: []Rule{{Kind: Domain, Values: []string{"example.com"}, Action: Direct}}}},
	} {
		if _, err := LinuxRoutingScript([]LinuxSource{s}, nil, true); err == nil {
			t.Fatalf("invalid selector/policy accepted: %+v", s)
		}
	}
}
