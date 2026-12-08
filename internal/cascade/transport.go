package cascade

import (
	"fmt"
	"strings"

	contract "laz/internal/common/protocol/cascade"
)

// The protocol tag distinguishes our rules from manual rules with the same
// selector. The ownership file records intent before the first add, including
// when interrupted between adding the IPv4 and IPv6 rules.
func transportRulesScript(owner string) string {
	return fmt.Sprintf(`transport_owner='%s'
transport_mark='%s'
transport_main=%d
transport_stop=%d
transport_proto=%d

transport_rule_count() {
 printf '%%s\n' "$rules" | awk -v p="$1:" -v m="$transport_mark" -v a="$2" -v proto="$transport_proto" '
 $1 == p && $2 == "from" && $3 == "all" && $4 == "fwmark" && $5 == m &&
 ((a == "main" && $6 == "lookup" && $7 == "254" && $8 == "proto" && $9 == proto && NF == 9) ||
  (a == "stop" && $6 == "7" && $7 == "proto" && $8 == proto && NF == 8)) { n++ }
 END { print n+0 }'
}
transport_read_rules() {
 rules=$(ip -N -"$family" -details rule show) || return 1
 own_main=$(transport_rule_count "$transport_main" main)
 own_stop=$(transport_rule_count "$transport_stop" stop)
 if [ "$own_main" -gt 1 ] || [ "$own_stop" -gt 1 ]; then
  echo "IPv$family: ambiguous LazGate transport rule ownership" >&2
  return 1
 fi
 if test -e "$transport_owner" || test -L "$transport_owner"; then
  if ! test -f "$transport_owner" || test -L "$transport_owner" ||
     ! test "$(stat -c '%%u:%%a:%%s' "$transport_owner")" = 0:600:0; then
   echo 'Unsafe LazGate transport ownership file' >&2
   return 1
  fi
 elif [ "$own_main" -ne 0 ] || [ "$own_stop" -ne 0 ]; then
  echo "IPv$family: transport policy rule has no LazGate ownership record" >&2
  return 1
 fi
}
transport_check() {
 for family in 4 6; do
  transport_read_rules || return 1
  # The historical hand-added address rule has no ownership here.
  if printf '%%s\n' "$rules" | awk '$1 == "10122:" && / to / && / lookup 254( |$)/ { found=1 } END { exit !found }'; then
   echo "IPv$family: existing address-specific priority 10122 rule preserved" >&2
  fi
  if ! printf '%%s\n' "$rules" | awk -v first="$transport_main" -v last="$transport_stop" -v own="$((own_main+own_stop))" -v cascade="%s" -v bit="%d" -v cascade_bit="%d" '
    $1 == "0:" && $2 == "from" && $3 == "all" && $4 == "lookup" && $5 == "255" && $6 == "proto" && $7 == "2" && NF == 7 { next }
    $1 == "10123:" && $2 == "from" && $3 == "all" && $4 == "fwmark" && $5 == cascade &&
    $6 == "lookup" && $7 == "51823" && $8 == "proto" && $9 == "0" && NF == 9 { cascade_count++; next }
    function set_bit(number, bit) { return int(number/bit) %% 2 }
    function disjoint(bit,    i,f) {
      if ($2 == "not") return 0
      for (i=1;i<NF;i++) if ($i=="fwmark") {
        split($(i+1), f, "/")
        return !set_bit(f[1]+0, bit) && (f[2]=="" || set_bit(f[2]+0, bit))
      }
      return 0
    }
    /^[0-9]+:/ && $1+0 < first && !(disjoint(bit) && disjoint(cascade_bit)) { conflict=1 }
    /^[0-9]+:/ && $1+0 > last && $1+0 <= 10123 && !disjoint(cascade_bit) { conflict=1 }
    / lookup 51823( |$)/ { conflict=1 }
    /^[0-9]+:/ && $1+0 >= first && $1+0 <= last { count++ }
    $1+0 > 10123 {
      for (i=1;i<NF;i++) if ($i=="fwmark") {
        split($(i+1), mark, "/")
        # A positive test of the reserved bit would also match our transport.
        if (int((mark[1]+0)/bit) %% 2) conflict=1
      }
    }
    END { exit (conflict || cascade_count > 1 || count+0 != own) }'; then
   echo "IPv$family: foreign policy rule conflicts with LazGate priorities or the reserved transport mark" >&2
   return 1
  fi
  routes=$(ip -N -"$family" route show table all) || return 1
  if ! printf '%%s\n' "$routes" | awk '
    / table 51823( |$)/ {
      if ($1 == "7" && $2 == "default" && / metric 32760( |$)/) next
      if ($1 == "default" && $2 == "dev" && $3 == "%s" && / metric 10( |$)/) next
      conflict=1
    }
    END { exit conflict }'; then
   echo "IPv$family: foreign route in cascade table 51823" >&2
   return 1
  fi
 done
}
transport_install() {
 transport_check || return 1
 if ! test -e "$transport_owner"; then
  (umask 077; set -C; : > "$transport_owner")
  sync -f "$transport_owner"
 fi
 for family in 4 6; do
  transport_read_rules || return 1
  if [ "$own_stop" -eq 0 ]; then
   ip -"$family" rule add priority "$transport_stop" fwmark "$transport_mark" unreachable protocol "$transport_proto"
  fi
  if [ "$own_main" -eq 0 ]; then
   ip -"$family" rule add priority "$transport_main" fwmark "$transport_mark" lookup main protocol "$transport_proto"
  fi
 done
 transport_verify_rules
}
transport_verify_rules() {
 transport_check || return 1
 for family in 4 6; do
  transport_read_rules || return 1
  if [ "$own_main" -ne 1 ] || [ "$own_stop" -ne 1 ]; then
   echo "IPv$family: LazGate transport policy rules missing" >&2
   return 1
  fi
  echo "IPv$family fwmark $transport_mark: priority $transport_main lookup main, priority $transport_stop unreachable"
 done
}
transport_remove() {
 test -e "$transport_owner" || test -L "$transport_owner" || return 0
 # Validate ownership for both families before removing either one.
 for family in 4 6; do transport_read_rules || return 1; done
 for family in 4 6; do
  transport_read_rules || return 1
  if [ "$own_main" -eq 1 ]; then
   ip -"$family" rule del priority "$transport_main" fwmark "$transport_mark" lookup main protocol "$transport_proto"
  fi
  if [ "$own_stop" -eq 1 ]; then
   ip -"$family" rule del priority "$transport_stop" fwmark "$transport_mark" unreachable protocol "$transport_proto"
  fi
 done
 rm -f "$transport_owner"
}
`, strings.ReplaceAll(owner, "'", "'\\''"), contract.TransportMarkMatch, contract.TransportMainPriority, contract.TransportStopPriority, contract.TransportRuleProtocol, RoutingMark, contract.TransportMark, RoutingMarkValue, OutgoingInterface)
}

func verifyTransportFWMarkScript() string {
	return fmt.Sprintf(`actual=$(awg show %s fwmark) || { echo 'Cannot read Amnezia FwMark on %s' >&2; exit 1; }
echo '%s expected FwMark %#x, actual' "$actual"
test "$actual" = '%#x' || { echo 'Amnezia transport FwMark mismatch' >&2; exit 1; }
`, OutgoingInterface, OutgoingInterface, OutgoingInterface, contract.TransportMark, contract.TransportMark)
}

func transportProducersScript(sources []LinuxSource) string {
	var b strings.Builder
	b.WriteString(verifyTransportFWMarkScript())
	for _, source := range sources {
		if source.Name == "masque" {
			unit := strings.ReplaceAll(contract.MasqueTransportUnit, "'", "'\\''")
			fmt.Fprintf(&b, "printf '%%s' '%s' | cmp -s - %s || { echo 'MASQUE transport service override is missing or incompatible' >&2; exit 1; }\n", unit, contract.MasqueCascadeDropIn)
			fmt.Fprintf(&b, "%s || { echo 'MASQUE transport socket mark verification failed' >&2; exit 1; }\n", contract.MasqueTransportCheck)
			break
		}
	}
	return b.String()
}

func verifyTransportRouteScript() string {
	return verifyTransportFWMarkScript() + fmt.Sprintf(`endpoints=$(awg show %s endpoints)
endpoint=$(printf '%%s\n' "$endpoints" | awk 'NF == 2 && $2 != "(none)" { print $2 }')
case "$endpoint" in
 \[*\]:*) family=6; destination=${endpoint%%\]*}; destination=${destination#\[} ;;
 *:*) family=4; destination=${endpoint%%:*} ;;
 *) echo 'Amnezia transport endpoint unavailable for route verification' >&2; exit 1 ;;
esac
set --
case "$destination" in
 *%%*) set -- oif "${destination#*%%}"; destination=${destination%%%%%%*} ;;
esac
for mark in %#x %#x; do
 if ! route=$(ip -"$family" route get "$destination" mark "$mark" "$@" 2>/dev/null); then
  echo "IPv$family: no external route for Amnezia transport mark $mark" >&2
  exit 1
 fi
 device=$(printf '%%s\n' "$route" | awk 'NR == 1 {for (i=1;i<NF;i++) if ($i=="dev") {print $(i+1); exit}}')
 case "$device" in
  ""|lo|%s) echo "IPv$family: invalid external transport route via $device" >&2; exit 1 ;;
 esac
 echo "IPv$family Amnezia transport mark $mark uses $device"
done
`, OutgoingInterface, contract.TransportMark, contract.TransportMark|RoutingMarkValue, OutgoingInterface)
}

func verifyTransportHooks() string {
	return fmt.Sprintf(`for bin in iptables ip6tables; do
 "$bin" -w 10 -t mangle -C OUTPUT -j LZC_OUT
 "$bin" -w 10 -t mangle -C LZC_OUT -m mark --mark %s -j RETURN
 "$bin" -w 10 -t filter -C OUTPUT -j LZC_GUARD_OUT
 "$bin" -w 10 -t filter -C LZC_GUARD_OUT -m mark --mark %s -o %s -j DROP
done
`, contract.TransportMarkMatch, contract.TransportMarkMatch, OutgoingInterface)
}
