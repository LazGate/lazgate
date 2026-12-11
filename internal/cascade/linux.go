package cascade

import (
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"regexp"
	"strings"

	"laz/internal/common/firewall"
	contract "laz/internal/common/protocol/cascade"
)

const (
	OutgoingInterface = "lz-awg-out"
	RoutingTable      = 51823
	RoutingMarkValue  = 0x20000000
	RoutingMark       = "0x20000000/0x20000000"
)

type CountryPrefixes map[string][]netip.Prefix

var linuxName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,14}$`)
var linuxUser = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// LinuxRoutingScript owns only LZC_* chains, lzc_* sets, the reserved mark and
// routing table. It never flushes host firewall rules or changes the WAN route.
// The caller must serialize application, retain the previous script and restore
// it on failure. Country data is validated before any live rule changes.
func LinuxRoutingScript(sources []LinuxSource, countries CountryPrefixes, ipv6 bool) (string, error) {
	return routingScript(sources, countries, ipv6, sources, filepath.Join(Directory, contract.TransportOwnerFile), false)
}

func validateRouting(sources []LinuxSource, countries CountryPrefixes) error {
	if len(sources) > 2 {
		return errors.New("at most two explicitly enrolled VPN sources are supported")
	}
	seen := map[string]bool{}
	for _, src := range sources {
		if !linuxName.MatchString(src.Name) || seen[src.Name] {
			return errors.New("invalid or duplicate cascade source")
		}
		seen[src.Name] = true
		if src.Interface == OutgoingInterface || (src.Interface != "" && !linuxName.MatchString(src.Interface)) || (src.LocalUser != "" && !linuxUser.MatchString(src.LocalUser)) || (src.Interface == "" && src.LocalUser == "") {
			return errors.New("invalid cascade packet selector")
		}
		if !validAction(src.Policy.Default) {
			return errors.New("invalid default cascade action")
		}
		for _, r := range src.Policy.Rules {
			if !validAction(r.Action) || len(r.Values) == 0 {
				return errors.New("invalid cascade rule")
			}
			for _, v := range r.Values {
				switch r.Kind {
				case Network:
					p, err := netip.ParsePrefix(v)
					if err != nil || p.Addr().Is4In6() {
						return errors.New("cascade networks must be normalized")
					}
				case Country:
					ps, ok := countries[v]
					if !ok {
						return fmt.Errorf("missing country networks: %s", v)
					}
					for _, p := range ps {
						if !p.IsValid() || p.Addr().Is4In6() || p.Bits() == 0 {
							return errors.New("invalid country network")
						}
					}
				default:
					return errors.New("Linux cascade does not support domain rules")
				}
			}
		}
	}
	return nil
}

func routingScript(sources []LinuxSource, countries CountryPrefixes, ipv6 bool, guards []LinuxSource, owner string, verifyRoute bool) (string, error) {
	if err := validateRouting(sources, countries); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("#!/bin/sh\nset -eu\ncommand -v ipset >/dev/null\ncommand -v iptables >/dev/null\ncommand -v ip6tables >/dev/null\n")
	// A failed apply leaves the guard in place until restoration succeeds. Never
	// remove it in a shell exit trap: that would expose partially changed rules.
	if len(sources) > 0 {
		dir := strings.ReplaceAll(filepath.Dir(owner), "'", "'\\''")
		fmt.Fprintf(&b, "test -d '%s' || install -d -m 700 '%s'\n", dir, dir)
		b.WriteString(transportRulesScript(owner))
		b.WriteString("transport_check\n")
	}
	b.WriteString(FilterGuardScript(guards, true))
	if len(sources) > 0 {
		b.WriteString("transport_install\n")
	}
	if len(sources) > 0 {
		// Validate the installed hooks behind the guard, including on boot and
		// recovery. Do not remove participants or route their packets directly
		// if a changed UFW layout invalidates the cascade's assumptions.
		b.WriteString(firewall.InspectUFW)
		b.WriteString("if test \"$ufw_state\" != absent; then\n")
		b.WriteString(firewall.CheckStockUFWHooks)
		b.WriteString("fi\nsysctl -q -w net.ipv4.conf.lz-awg-out.rp_filter=2\n")
	}
	// Unreachable fallback survives link loss, unlike a device route.
	for _, family := range []int{4, 6} {
		fmt.Fprintf(&b, "ip -%d route replace unreachable default metric 32760 table %d\nip -%d rule show | grep -Eq '^10123:[[:space:]]+from all fwmark %s lookup %d$' || ip -%d rule add priority 10123 fwmark %s lookup %d\n", family, RoutingTable, family, RoutingMark, RoutingTable, family, RoutingMark, RoutingTable)
		if len(sources) > 0 && (family == 4 || ipv6) {
			fmt.Fprintf(&b, "ip -%d route replace default dev %s metric 10 table %d\n", family, OutgoingInterface, RoutingTable)
		} else {
			fmt.Fprintf(&b, "ip -%d route del default dev %s metric 10 table %d 2>/dev/null || true\n", family, OutgoingInterface, RoutingTable)
		}
	}
	// Prepare all network sets before switching either address family's chains.
	for _, family := range []int{4, 6} {
		for i, src := range sources {
			for j, r := range src.Policy.Rules {
				name := fmt.Sprintf("lzc_%d_%d_%d", family, i, j)
				familyName := "inet"
				if family == 6 {
					familyName = "inet6"
				}
				fmt.Fprintf(&b, "ipset create %s hash:net family %s maxelem 1048576 -exist\nipset create %s_new hash:net family %s maxelem 1048576 -exist\nipset flush %s_new\nipset restore -exist <<'LZC_SET'\n", name, familyName, name, familyName, name)
				for _, v := range r.Values {
					prefixes := countries[v]
					if r.Kind == Network {
						prefixes = []netip.Prefix{netip.MustParsePrefix(v)}
					}
					for _, p := range prefixes {
						if p.Addr().Is6() != (family == 6) {
							continue
						}
						p = p.Masked()
						// hash:net rejects /0. Split it without changing the match.
						if p.Bits() == 0 {
							if family == 4 {
								fmt.Fprintf(&b, "add %s_new 0.0.0.0/1\nadd %s_new 128.0.0.0/1\n", name, name)
							} else {
								fmt.Fprintf(&b, "add %s_new ::/1\nadd %s_new 8000::/1\n", name, name)
							}
						} else {
							fmt.Fprintf(&b, "add %s_new %s\n", name, p)
						}
					}
				}
				fmt.Fprintf(&b, "LZC_SET\nipset swap %s_new %s\nipset destroy %s_new\n", name, name, name)
			}
		}
	}
	for _, family := range []int{4, 6} {
		bin := "iptables"
		if family == 6 {
			bin = "ip6tables"
		}
		fmt.Fprintf(&b, "%s-restore --wait 10 --noflush <<'LZC_RULES'\n*mangle\n:LZC_IN - [0:0]\n:LZC_OUT - [0:0]\n:LZC_TUNNEL - [0:0]\n-F LZC_IN\n-F LZC_OUT\n-F LZC_TUNNEL\n-A LZC_TUNNEL -j MARK --set-xmark %s\n-A LZC_TUNNEL -j ACCEPT\n-A LZC_IN -m addrtype --dst-type LOCAL -j RETURN\n-A LZC_OUT -m addrtype --dst-type LOCAL -j RETURN\n", bin, RoutingMark)
		b.WriteString(transportReturn("LZC_OUT"))
		b.WriteString(":LZC_S0 - [0:0]\n:LZC_S1 - [0:0]\n-F LZC_S0\n-F LZC_S1\n")
		for i, src := range sources {
			chain := fmt.Sprintf("LZC_S%d", i)
			if src.Interface != "" {
				fmt.Fprintf(&b, "-A LZC_IN -i %s -j %s\n", src.Interface, chain)
			}
			if src.LocalUser != "" {
				fmt.Fprintf(&b, "-A LZC_OUT -m owner --uid-owner %s -j %s\n", src.LocalUser, chain)
			}
			for j, r := range src.Policy.Rules {
				target := "ACCEPT"
				if r.Action == Tunnel {
					target = "LZC_TUNNEL"
				}
				fmt.Fprintf(&b, "-A %s -m set --match-set lzc_%d_%d_%d dst -j %s\n", chain, family, i, j, target)
			}
			target := "ACCEPT"
			if src.Policy.Default == Tunnel {
				target = "LZC_TUNNEL"
			}
			fmt.Fprintf(&b, "-A %s -j %s\n", chain, target)
		}
		b.WriteString("COMMIT\nLZC_RULES\n")
		for _, hook := range []struct{ from, to string }{{"PREROUTING", "LZC_IN"}, {"OUTPUT", "LZC_OUT"}} {
			fmt.Fprintf(&b, "%s -w 10 -t mangle -C %s -j %s 2>/dev/null || %s -w 10 -t mangle -I %s 1 -j %s\n", bin, hook.from, hook.to, bin, hook.from, hook.to)
		}
		if len(sources) > 0 && (family == 4 || ipv6) {
			fmt.Fprintf(&b, "%s -w 10 -t nat -C POSTROUTING -o %s -m mark --mark %s -j MASQUERADE 2>/dev/null || %s -w 10 -t nat -A POSTROUTING -o %s -m mark --mark %s -j MASQUERADE\n", bin, OutgoingInterface, RoutingMark, bin, OutgoingInterface, RoutingMark)
		} else {
			fmt.Fprintf(&b, "while %s -w 10 -t nat -C POSTROUTING -o %s -m mark --mark %s -j MASQUERADE 2>/dev/null; do %s -w 10 -t nat -D POSTROUTING -o %s -m mark --mark %s -j MASQUERADE; done\n", bin, OutgoingInterface, RoutingMark, bin, OutgoingInterface, RoutingMark)
		}
	}
	b.WriteString(mssScript(sources, ipv6, true))
	b.WriteString("for name in $(ipset list -name); do\n case \"$name\" in\n")
	for _, family := range []int{4, 6} {
		for i, src := range sources {
			for j := range src.Policy.Rules {
				fmt.Fprintf(&b, " lzc_%d_%d_%d) continue ;;\n", family, i, j)
			}
		}
	}
	b.WriteString(" lzc_[46]_[01]_[0-9]*) ipset destroy \"$name\" ;;\n esac\ndone\n")
	if len(sources) == 0 {
		b.WriteString(transportRulesScript(owner))
		b.WriteString("transport_remove\n")
	}
	if verifyRoute && len(sources) > 0 {
		b.WriteString(verifyTransportRouteScript())
	}
	b.WriteString(FilterGuardScript(nil, len(sources) > 0))
	return b.String(), nil
}

func transportReturn(chain string) string {
	return fmt.Sprintf("-A %s -m mark --mark %s -j RETURN\n", chain, contract.TransportMarkMatch)
}

// FilterGuardScript renders the same fail-closed filter hooks used by the cascade runtime.
func FilterGuardScript(sources []LinuxSource, protectTransport bool) string {
	var b strings.Builder
	for _, bin := range []string{"iptables", "ip6tables"} {
		fmt.Fprintf(&b, "%s-restore --wait 10 --noflush <<'LZC_GUARDS'\n*filter\n:LZC_GUARD_IN - [0:0]\n:LZC_GUARD_OUT - [0:0]\n-F LZC_GUARD_IN\n-F LZC_GUARD_OUT\n-A LZC_GUARD_OUT -m addrtype --dst-type LOCAL -j RETURN\n", bin)
		if protectTransport {
			fmt.Fprintf(&b, "-A LZC_GUARD_OUT -m mark --mark %s -o %s -j DROP\n", contract.TransportMarkMatch, OutgoingInterface)
			b.WriteString(transportReturn("LZC_GUARD_OUT"))
		}
		for _, src := range sources {
			if src.Interface != "" {
				// Permit only related errors headed back through the tunnel.
				// If the tunnel disappears, these cannot escape via the WAN.
				icmp := "-p icmp --icmp-type fragmentation-needed"
				if bin == "ip6tables" {
					icmp = "-p ipv6-icmp --icmpv6-type packet-too-big"
				}
				fmt.Fprintf(&b, "-A LZC_GUARD_IN -i %s -o %s %s -m conntrack --ctstate RELATED -j RETURN\n", src.Interface, OutgoingInterface, icmp)
				fmt.Fprintf(&b, "-A LZC_GUARD_IN -i %s -j DROP\n", src.Interface)
			}
			if src.LocalUser != "" {
				fmt.Fprintf(&b, "-A LZC_GUARD_OUT -m owner --uid-owner %s -j DROP\n", src.LocalUser)
			}
		}
		b.WriteString("COMMIT\nLZC_GUARDS\n")
		for _, hook := range []struct{ from, to string }{{"FORWARD", "LZC_GUARD_IN"}, {"OUTPUT", "LZC_GUARD_OUT"}} {
			// Amnezia's PostUp may have inserted a direct ACCEPT ahead of
			// the existing hook. Reposition all exact jumps atomically.
			fmt.Fprintf(&b, `guard_rules=$(%s -w 10 -t filter -S %s)
guard_jump='-A %s -j %s'
guard_count=$(printf '%%s\n' "$guard_rules" | awk -v rule="$guard_jump" '$0 == rule { n++ } END { print n+0 }')
guard_first=$(printf '%%s\n' "$guard_rules" | awk '/^-A / { print; exit }')
if test "$guard_count" -ne 1 || test "$guard_first" != "$guard_jump"; then
 {
  printf '%%s\n' '*filter'
  while test "$guard_count" -gt 0; do
   printf '%%s\n' '-D %s -j %s'
   guard_count=$((guard_count - 1))
  done
  printf '%%s\n' '-I %s 1 -j %s' COMMIT
 } | %s-restore --wait 10 --noflush
fi
`, bin, hook.from, hook.from, hook.to, hook.from, hook.to, hook.from, hook.to, bin)
		}
	}
	return b.String()
}

// GeoIP refresh cannot release a guard placed by a pending tunnel operation.
const checkNoTransitionGuard = `for bin in iptables ip6tables; do
 guards=$("$bin" -w 10 -t filter -S LZC_GUARD_IN)
 output_guards=$("$bin" -w 10 -t filter -S LZC_GUARD_OUT)
 if printf '%s\n' "$guards" | grep -q -- ' -j DROP$' ||
    printf '%s\n' "$output_guards" | grep -q -- ' --uid-owner .* -j DROP$'; then
  echo 'GeoIP refresh waits for the cascade transport operation' >&2
  exit 1
 fi
done
`
