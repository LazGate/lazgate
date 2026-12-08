package cascade

import (
	"fmt"
	"strings"

	contract "laz/internal/common/protocol/cascade"
)

type mssHook struct {
	chain, selector, target string
}

var mssHooks = []mssHook{
	{"POSTROUTING", "-o " + OutgoingInterface, "LZC_MSS_OUT"},
	{"FORWARD", "-i " + OutgoingInterface, "LZC_MSS_FWD"},
	{"INPUT", "-i " + OutgoingInterface, "LZC_MSS_IN"},
}

func (h mssHook) rule() string {
	return h.chain + " " + h.selector + " -j " + h.target
}

const readLiveMTU = `tunnel_mtu=$(ip -o link show dev lz-awg-out | awk 'NR == 1 {for (i=1;i<NF;i++) if ($i=="mtu") { print $(i+1); exit }}')
case "$tunnel_mtu" in ""|*[!0-9]*) echo 'Cannot read lz-awg-out MTU for TCPMSS' >&2; exit 1 ;; esac
`

// Linux TCPMSS reverse lookup has no policy mark. On the way back from the
// tunnel, limit the advertisement explicitly by the tunnel MTU as well as by
// the current route to a forwarded client.
func mssRules(sources []LinuxSource) []string {
	const syn = "-p tcp -m tcp --tcp-flags SYN,RST SYN"
	const reply = "-m conntrack --ctstate SNAT"
	mark := fmt.Sprintf("%#x/%#x", RoutingMarkValue, RoutingMarkValue|contract.TransportMask)
	rules := []string{"LZC_MSS_OUT " + syn + " -m mark --mark " + mark + " -j TCPMSS --clamp-mss-to-pmtu"}
	local := false
	for _, src := range sources {
		local = local || src.LocalUser != ""
		if src.Interface != "" {
			match := "LZC_MSS_FWD -o " + src.Interface + " " + syn + " " + reply
			rules = append(rules, match+" -j TCPMSS --set-mss $mss", match+" -j TCPMSS --clamp-mss-to-pmtu")
		}
	}
	if local {
		rules = append(rules, "LZC_MSS_IN "+syn+" "+reply+" -j TCPMSS --set-mss $mss")
	}
	return rules
}

func mssScript(sources []LinuxSource, ipv6, apply bool) string {
	var b strings.Builder
	if len(sources) > 0 {
		b.WriteString(readLiveMTU)
	}
	for i, bin := range []string{"iptables", "ip6tables"} {
		if len(sources) == 0 || (i == 1 && !ipv6) {
			if apply {
				for _, hook := range mssHooks {
					fmt.Fprintf(&b, "while %s -w 10 -t mangle -C %s 2>/dev/null; do %s -w 10 -t mangle -D %s; done\n", bin, hook.rule(), bin, hook.rule())
				}
				for _, hook := range mssHooks {
					fmt.Fprintf(&b, "if %s -w 10 -t mangle -S %s >/dev/null 2>&1; then %s -w 10 -t mangle -F %s; %s -w 10 -t mangle -X %s; fi\n", bin, hook.target, bin, hook.target, bin, hook.target)
				}
			}
			continue
		}
		headerBytes := 40 + i*20 // Base IP and TCP headers.
		fmt.Fprintf(&b, "mss=$((tunnel_mtu - %d))\ntest \"$mss\" -gt 0\n", headerBytes)
		rules := mssRules(sources)
		if apply {
			fmt.Fprintf(&b, "%s-restore --wait 10 --noflush <<LZC_MSS\n*mangle\n", bin)
			for _, hook := range mssHooks {
				fmt.Fprintf(&b, ":%s - [0:0]\n-F %s\n", hook.target, hook.target)
			}
			for _, rule := range rules {
				fmt.Fprintf(&b, "-A %s\n", rule)
			}
			b.WriteString("COMMIT\nLZC_MSS\n")
			for _, hook := range mssHooks {
				fmt.Fprintf(&b, "%s -w 10 -t mangle -C %s 2>/dev/null || %s -w 10 -t mangle -I %s\n", bin, hook.rule(), bin, hook.rule())
			}
		}
		for _, hook := range mssHooks {
			fmt.Fprintf(&b, "%s -w 10 -t mangle -C %s\n", bin, hook.rule())
		}
		for _, rule := range rules {
			fmt.Fprintf(&b, "%s -w 10 -t mangle -C %s\n", bin, rule)
		}
		fmt.Fprintf(&b, "echo 'IPv%d TCPMSS verified: cascade POSTROUTING clamp, tunnel ingress ceiling' \"$mss\"\n", 4+i*2)
	}
	return b.String()
}
