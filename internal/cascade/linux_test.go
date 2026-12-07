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
	for _, want := range []string{"-A LZC_IN -i awg0 -j LZC_S0", "-A LZC_IN -i masque0 -j LZC_S1", "--uid-owner masque", "-A LZC_OUT -m mark --mark 0x40000000/0x40000000 -j RETURN", "-A LZC_GUARD_OUT -m mark --mark 0x40000000/0x40000000 -o lz-awg-out -j DROP", "ip -4 route replace unreachable default", "ip -6 route replace unreachable default", "--noflush", "add lzc_6_1_0_new 2001:db8::/32", "default dev lz-awg-out"} {
		if !strings.Contains(script, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(script, "--ctdir REPLY") || strings.Contains(script, "CONNMARK") {
		t.Fatal("client transport bypass depends on conntrack")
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

func TestVerifyOutgoingTransportRouteUsesLiveEndpointAndBothMarks(t *testing.T) {
	for _, test := range []struct {
		name, endpoint, family, address, device string
		wantError                               string
	}{
		{"IPv4 endpoint", "192.0.2.9:51820", "-4", "192.0.2.9", "wan0", ""},
		{"IPv6 endpoint", "[2001:db8::9]:51821", "-6", "2001:db8::9", "wan0", ""},
		{"no external route", "192.0.2.9:51820", "-4", "192.0.2.9", "", "no external route"},
		{"main points into the tunnel", "[2001:db8::9]:51821", "-6", "2001:db8::9", OutgoingInterface, "invalid external transport route"},
	} {
		t.Run(test.name, func(t *testing.T) {
			script := `set -eu
awg() {
 case "$3" in
  fwmark) echo 0x40000000 ;;
  endpoints) echo fixture-peer "$ENDPOINT" ;;
  *) exit 99 ;;
 esac
}
ip() {
 test "$1 $2 $3 $4 $5" = "$FAMILY route get $ADDRESS mark"
 test "$6" = 0x40000000 || test "$6" = 0x60000000
 test -n "$DEVICE" || return 2
 echo "$ADDRESS dev $DEVICE"
}
` + verifyTransportRouteScript()
			cmd := exec.Command("sh", "-c", script)
			cmd.Env = append(cmd.Environ(), "ENDPOINT="+test.endpoint, "FAMILY="+test.family, "ADDRESS="+test.address, "DEVICE="+test.device)
			out, err := cmd.CombinedOutput()
			if test.wantError != "" {
				if err == nil || !strings.Contains(string(out), test.wantError) {
					t.Fatalf("unexpected result: %v\n%s", err, out)
				}
			} else if err != nil || !strings.Contains(string(out), "0x40000000 uses "+test.device) ||
				!strings.Contains(string(out), "0x60000000 uses "+test.device) {
				t.Fatalf("unexpected route verification: %v\n%s", err, out)
			}
		})
	}
}

func TestTransportPreflightRejectsUnmarkedTunnel(t *testing.T) {
	script := "set -eu\nawg() { echo off; }\n" + transportProducersScript([]LinuxSource{{Name: "amnezia"}})
	cmd := exec.Command("sh", "-c", script)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "Amnezia transport FwMark mismatch") {
		t.Fatalf("unexpected transport preflight result: %v\n%s", err, out)
	}
}
