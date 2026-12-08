package firewall

import (
	"strings"
	"testing"
)

func TestPMTUDInspectionFollowsFilterOrder(t *testing.T) {
	for _, tc := range []struct {
		name     string
		family   Family
		path     PMTUDPath
		rules    string
		want     string
		definite bool
	}{
		{
			name:   "explicit IPv4 deny precedes UFW",
			family: IPv4, path: PMTUDPath{Direction: Incoming, Input: "wan"},
			rules: `-N ufw-before-input
-A INPUT -p icmp -m icmp --icmp-type 3/4 -j DROP
-A INPUT -j ufw-before-input
-A ufw-before-input -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT`,
			want: "INPUT rule 1", definite: true,
		},
		{
			name:   "related allow makes custom deny unreachable",
			family: IPv4, path: PMTUDPath{Direction: Incoming, Input: "wan"},
			rules: `-N ufw-before-input
-A INPUT -j ufw-before-input
-A INPUT -p icmp -m icmp --icmp-type 3/4 -j DROP
-A ufw-before-input -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT`,
		},
		{
			name:   "IPv6 reject in a reachable chain",
			family: IPv6, path: PMTUDPath{Direction: Routed, Input: "lz-awg-out", Output: "masque0"},
			rules: `-N SITE
-A FORWARD -i lz-awg-out -j SITE
-A SITE -p ipv6-icmp -m icmp6 --icmpv6-type 128 -j RETURN
-A SITE -o masque+ -p ipv6-icmp -m icmp6 --icmpv6-type packet-too-big -m comment --comment "private tag" -j REJECT`,
			want: "SITE rule 2", definite: true,
		},
		{
			name:   "unrelated interface, invalid state and ICMP code",
			family: IPv4, path: PMTUDPath{Direction: Routed, Input: "lz-awg-out", Output: "masque0"},
			rules: `-N SITE
-A FORWARD -i other0 -j SITE
-A SITE -p icmp --icmp-type fragmentation-needed -j DROP
-A FORWARD -m conntrack --ctstate INVALID,NEW -j DROP
-A FORWARD -p icmp --icmp-type 3/3 -j DROP
-A FORWARD -p icmp --icmp-type 8 -j DROP`,
		},
		{
			name:   "unconditional RETURN continues in caller",
			family: IPv6, path: PMTUDPath{Direction: Routed, Input: "awg0", Output: "lz-awg-out"},
			rules: `-N LZC_GUARD_IN
-A FORWARD -j LZC_GUARD_IN
-A LZC_GUARD_IN -i awg0 -o lz-awg-out -p ipv6-icmp -m icmp6 --icmpv6-type 2 -m conntrack --ctstate RELATED -j RETURN
-A LZC_GUARD_IN -i awg0 -j DROP
-A FORWARD -p ipv6-icmp --icmpv6-type 2 -j DROP`,
			want: "FORWARD rule 2", definite: true,
		},
		{
			name:   "goto with RETURN skips following root drop",
			family: IPv4, path: PMTUDPath{Direction: Outgoing, Output: "masque0"},
			rules: `-N SITE
-A OUTPUT -o masque0 -g SITE
-A OUTPUT -p icmp -j DROP
-A SITE -j RETURN`,
		},
		{
			name:   "address restriction could block errors from certain routers",
			family: IPv4, path: PMTUDPath{Direction: Incoming, Input: "wan"},
			rules: `-A INPUT -s 192.0.2.0/24 -p icmp --icmp-type fragmentation-needed -j DROP`,
			want:  "INPUT rule 1",
		},
		{
			name:   "protocol-wide deny with an address restriction",
			family: IPv4, path: PMTUDPath{Direction: Incoming, Input: "wan"},
			rules: `-A INPUT -s 192.0.2.0/24 -p icmp -j DROP`,
			want:  "INPUT rule 1",
		},
		{
			name:   "policy applies to an ordinary outgoing error",
			family: IPv6, path: PMTUDPath{Direction: Outgoing, Output: "awg0"},
			rules: `-P OUTPUT DROP
-A OUTPUT -p ipv6-icmp --icmpv6-type echo-request -j ACCEPT`,
			want: "-P OUTPUT DROP", definite: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policies := "-P INPUT ACCEPT\n-P FORWARD ACCEPT\n-P OUTPUT ACCEPT\n"
			obstructions, err := InspectPMTUD(tc.family, policies+tc.rules, []PMTUDPath{tc.path})
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if len(obstructions) != 0 {
					t.Fatalf("unexpected obstructions: %+v", obstructions)
				}
				return
			}
			if len(obstructions) != 1 || !strings.Contains(obstructions[0].Rule, tc.want) ||
				obstructions[0].Definite != tc.definite || strings.Contains(obstructions[0].Rule, "private tag") {
				t.Fatalf("unexpected obstructions: %+v", obstructions)
			}
		})
	}
}
