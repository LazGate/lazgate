package firewall

import (
	"crypto/sha256"
	"net/netip"
	"strings"
	"testing"
)

const livePolicies4 = "-P INPUT DROP\n-P FORWARD DROP\n-P OUTPUT DROP\n"

const testUFWConfigChecksums = `--- config
0000000000000000000000000000000000000000000000000000000000000000  /etc/default/ufw
0000000000000000000000000000000000000000000000000000000000000000  /etc/ufw/ufw.conf
0000000000000000000000000000000000000000000000000000000000000000  /etc/ufw/before.rules
0000000000000000000000000000000000000000000000000000000000000000  /etc/ufw/after.rules
`

func policy4(t *testing.T, live, saved string) UFWPolicy {
	t.Helper()
	report := "UFW: active\nGLOBAL6: no\nIPV6: no\n" + testUFWConfigChecksums + "--- live4\n" + livePolicies4 + live +
		"--- saved4\n*filter\n" + saved + "COMMIT\n--- end\n"
	policy, err := ParseUFWPolicy(report)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

func TestPlanUFWRuleScopeAndDrift(t *testing.T) {
	allow := "-A ufw-user-input -p udp -m udp --dport 443 -m comment --comment \"-j DROP external\" -j ACCEPT\n"
	restricted := "-A ufw-user-input -s 192.0.2.0/24 -p udp -m udp --dport 443 -j ACCEPT\n"
	deny := "-A ufw-user-input -s 192.0.2.0/24 -p udp -m udp --dport 443 -j DROP\n"
	unrelated := "-A ufw-user-input -p tcp -m tcp --dport 443 -j REJECT --reject-with tcp-reset\n"
	otherInterface := "-A ufw-user-forward -i other0 -s 10.77.0.0/24 -j DROP\n"
	routed := "-A ufw-user-forward -i awg0 -s 10.77.0.0/24 -j ACCEPT\n"
	for _, tt := range []struct {
		name, live, saved string
		want              disposition
		edit              func(*Flow)
	}{
		{name: "both representations", live: unrelated + allow, saved: unrelated + allow, want: alreadyAllowed},
		{name: "restricted allow cannot be expanded", live: restricted, saved: restricted, want: conflictingRule},
		{name: "existing full permission does not expand scope", live: restricted + allow, saved: restricted + allow, want: alreadyAllowed},
		{name: "restricted allow covers the exact source", live: restricted, saved: restricted, want: alreadyAllowed, edit: func(f *Flow) {
			f.Source = netip.MustParsePrefix("192.0.2.128/25")
		}},
		{name: "live only", live: allow, want: presenceDrift},
		{name: "saved only", saved: allow, want: presenceDrift},
		{name: "root reject outside CLI", live: "-A INPUT -s 192.0.2.0/24 -p udp --dport 443 -j REJECT\n" + allow, saved: allow, want: conflictingRule},
		{name: "before hook blocks CLI allow", live: "-A ufw-before-input -s 192.0.2.0/24 -p udp --dport 443 -j DROP\n" + allow, saved: allow, want: conflictingRule},
		{name: "before hook drops by source without a port or protocol", live: "-A ufw-before-input -s 192.0.2.0/24 -j DROP\n" + allow, saved: allow, want: conflictingRule},
		{name: "before hook can jump to a custom deny chain", live: "-A ufw-before-input -s 192.0.2.0/24 -j CUSTOM\n-A CUSTOM -j DROP\n" + allow, saved: allow, want: conflictingRule},
		{name: "altered stock subchain can drop before local return",
			live:  "-A ufw-before-input -j ufw-not-local\n-A ufw-not-local -s 192.0.2.0/24 -j DROP\n-A ufw-not-local -m addrtype --dst-type LOCAL -j RETURN\n" + allow,
			saved: allow, want: conflictingRule},
		{name: "stock local input returns before nonlocal drop",
			live:  "-A ufw-before-input -j ufw-not-local\n-A ufw-not-local -m addrtype --dst-type LOCAL -j RETURN\n-A ufw-not-local -j DROP\n" + allow,
			saved: allow, want: alreadyAllowed},
		{name: "stock invalid-state hook", live: "-A ufw-before-input -m conntrack --ctstate INVALID -j DROP\n" + allow, saved: allow, want: alreadyAllowed},
		{name: "root reply allow", live: "-A INPUT -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT\n" + allow, saved: allow, want: alreadyAllowed},
		{name: "root unknown jump", live: "-A INPUT -j PRIVATE_FILTER\n" + allow, saved: allow, want: configurationDrift},
		{name: "stock root dispatch", live: "-A INPUT -j ufw-before-input\n" + allow, saved: allow, want: alreadyAllowed},
		{name: "loopback allow", live: "-A INPUT -i lo -j ACCEPT\n" + allow, saved: allow, want: alreadyAllowed},
		{name: "limit is not replaced by a plain allow",
			live:  "-A ufw-user-input -s 192.0.2.0/24 -p udp --dport 443 -m conntrack --ctstate NEW -j ufw-user-limit\n" + allow,
			saved: allow, want: conflictingRule},
		{name: "unknown jump can preempt an appended rule",
			live:  "-A ufw-user-input -s 192.0.2.0/24 -p udp --dport 443 -g CUSTOM\n" + allow,
			saved: allow, want: conflictingRule},
		{name: "explicit deny before allow", live: deny + allow, saved: allow, want: conflictingRule},
		{name: "deny after allow", live: allow + deny, saved: allow + deny, want: alreadyAllowed},
		{name: "unrelated source deny", live: deny + allow, saved: deny + allow, want: alreadyAllowed, edit: func(f *Flow) {
			f.Source = netip.MustParsePrefix("203.0.113.0/24")
		}},
		{name: "IPv6 unavailable", want: unavailableIP, edit: func(f *Flow) { f.Family = IPv6 }},
		{name: "output deny policy", want: outgoingPolicy, edit: func(f *Flow) { f.Direction = Outgoing }},
		{name: "routed with separate interface", live: otherInterface + routed, saved: routed, want: alreadyAllowed, edit: func(f *Flow) {
			*f = Flow{Family: IPv4, Direction: Routed, Input: "awg0", Source: netip.MustParsePrefix("10.77.0.1/24")}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			flow := Flow{Family: IPv4, Direction: Incoming, Transport: UDP, Port: 443}
			if tt.edit != nil {
				tt.edit(&flow)
			}
			plan, err := PlanUFW(policy4(t, tt.live, tt.saved), []Requirement{{Flow: flow, Reason: "VPN"}})
			if err != nil || len(plan) != 1 || plan[0].Disposition != tt.want {
				t.Fatalf("plan %+v, error %v, want %s", plan, err, tt.want)
			}
			if tt.want == conflictingRule && !strings.Contains(plan[0].Detail, "192.0.2.0/24") {
				t.Fatalf("missing conflict scope: %+v", plan[0])
			}
		})
	}
}

func TestUFWPolicyRequiresCompleteReport(t *testing.T) {
	for _, raw := range []string{"UFW: active", "UFW: inactive\nunexpected", "UFW: active\nGLOBAL6: yes\nIPV6: no\n--- live4\n--- saved4\n--- end\n"} {
		if _, err := ParseUFWPolicy(raw); err == nil {
			t.Fatalf("accepted malformed report %q", raw)
		}
	}
}

func TestInactiveUFWPlansPersistentListenerWithoutKernelRules(t *testing.T) {
	allow := "-A ufw-user-input -p udp --dport 443 -j ACCEPT\n"
	for _, tt := range []struct {
		name, saved string
		want        disposition
	}{
		{"existing", allow, alreadyAllowed},
		{"missing", "", missingAllow},
		{"foreign deny", "-A ufw-user-input -p udp --dport 443 -j DROP\n", conflictingRule},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report := "UFW: inactive\nGLOBAL6: no\nIPV6: no\n" + testUFWConfigChecksums +
				"--- live4\n-P INPUT ACCEPT\n-P FORWARD ACCEPT\n-P OUTPUT ACCEPT\n" +
				"--- saved4\n*filter\n" + tt.saved + "COMMIT\n--- end\n"
			policy, err := ParseUFWPolicy(report)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := PlanUFW(policy, []Requirement{{Flow: Flow{Family: IPv4, Direction: Incoming, Transport: UDP, Port: 443}, Reason: "listener"}})
			if err != nil || len(plan) != 1 || plan[0].Disposition != tt.want {
				t.Fatalf("plan %+v: %v", plan, err)
			}
			if _, ok := policy.RuleFileDigest(IPv4); !ok {
				t.Fatal("missing persistent fingerprint")
			}
		})
	}
}

func TestInactiveUFWPlansConfiguredOutput(t *testing.T) {
	for _, test := range []struct {
		policy string
		want   disposition
	}{{"ACCEPT", defaultAllows}, {"DROP", outgoingPolicy}, {"REJECT", outgoingPolicy}} {
		t.Run(test.policy, func(t *testing.T) {
			report := "UFW: inactive\nGLOBAL6: no\nIPV6: no\nOUTPUT: " + test.policy + "\n" + testUFWConfigChecksums +
				"--- live4\n-P INPUT ACCEPT\n-P FORWARD ACCEPT\n-P OUTPUT DROP\n--- saved4\n*filter\nCOMMIT\n--- end\n"
			policy, err := ParseUFWPolicy(report)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := PlanUFW(policy, []Requirement{{Flow: Flow{Family: IPv4, Direction: Outgoing, Transport: TCP, Port: 443}, Reason: "download"}})
			if err != nil || len(plan) != 1 || plan[0].Disposition != test.want {
				t.Fatalf("%+v %v", plan, err)
			}
		})
	}
}

func TestActivationPlansOnlyScopedOutboundPermissions(t *testing.T) {
	server := netip.MustParsePrefix("192.0.2.53/32")
	for _, tt := range []struct {
		name, policy, saved string
		target              netip.Prefix
		want                disposition
	}{
		{"DNS resolver", "DROP", "", server, missingAllow},
		{"changing upstreams", "DROP", "", netip.Prefix{}, outgoingPolicy},
		{"default allows DNS", "ACCEPT", "", server, defaultAllows},
		{"explicit reject", "ACCEPT", "-A ufw-user-output -d 192.0.2.53/32 -p udp --dport 53 -j REJECT\n", server, conflictingRule},
	} {
		t.Run(tt.name, func(t *testing.T) {
			report := "UFW: inactive\nGLOBAL6: no\nIPV6: no\nOUTPUT: " + tt.policy + "\n" + testUFWConfigChecksums +
				"--- live4\n" + livePolicies4 + "--- saved4\n*filter\n" + tt.saved + "COMMIT\n--- end\n"
			policy, err := ParseUFWPolicy(report)
			if err != nil {
				t.Fatal(err)
			}
			req := Requirement{Flow: Flow{Family: IPv4, Direction: Outgoing, Transport: UDP, Port: 53, Destination: tt.target}, Reason: "DNS"}
			plan, err := PlanActivation(policy, []Requirement{req})
			if err != nil || len(plan) != 1 || plan[0].Disposition != tt.want {
				t.Fatalf("%v %v", plan, err)
			}
		})
	}
}

func TestUFWPolicyPreservesRuleFileEndings(t *testing.T) {
	for _, ipv6 := range []bool{false, true} {
		for _, lf4 := range []string{"", "\n", "\n\n"} {
			for _, lf6 := range []string{"", "\n"} {
				mode := "no"
				if ipv6 {
					mode = "yes"
				}
				saved4, saved6 := "*filter\nCOMMIT"+lf4, "*filter\nCOMMIT"+lf6
				report := "UFW: active\nGLOBAL6: no\nIPV6: " + mode + "\n" + testUFWConfigChecksums + "--- live4\n" + livePolicies4 + "--- saved4\n" + saved4
				files := map[Family]string{IPv4: saved4}
				if ipv6 {
					report += "--- live6\n" + livePolicies4 + "--- saved6\n" + saved6
					files[IPv6] = saved6
				}
				report += "--- end\n"
				for _, input := range []string{report, strings.TrimSuffix(report, "\n")} {
					policy, err := ParseUFWPolicy(input)
					if err != nil {
						t.Fatal(err)
					}
					if policy.Fingerprint != sha256.Sum256([]byte(report)) {
						t.Fatal("changed raw report fingerprint")
					}
					for family, file := range files {
						if digest, ok := policy.RuleFileDigest(family); !ok || digest != sha256.Sum256([]byte(file)) {
							t.Fatalf("incorrect IPv%d digest for %q", family, file)
						}
					}
				}
				if _, err := ParseUFWPolicy(strings.Replace(report, "COMMIT", "COMMI", 1)); err == nil {
					t.Fatal("accepted incomplete rules")
				}
			}
		}
	}
}
