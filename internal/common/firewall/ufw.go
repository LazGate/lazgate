// Package firewall contains shared host firewall inspection and policy.
package firewall

// AmneziaUFWMarker is the root-owned, readable choice made before boot hooks
// and the native agent start generating the installation's network rules.
const AmneziaUFWMarker = "/etc/lazgate-amnezia-ufw"

// InspectUFW reports a stable state without changing the firewall. UFW can
// print a status line and still fail, so check the command before its output.
// Keep rule descriptions out of the installation journal.
const InspectUFW = `inspect_ufw() (
 export LC_ALL=C
 if ! ufw_command=$(command -v ufw); then
  if test -x /usr/sbin/ufw; then
   ufw_command=/usr/sbin/ufw
  else
   printf '%s\n' absent
   exit 0
  fi
 fi
 if test "$(id -u)" = 0; then
  status=$("$ufw_command" status 2>&1) || exit $?
 else
  status=$(LC_ALL=C sudo -n "$ufw_command" status 2>&1) || exit $?
 fi
 case "${status%%'
'*}" in
  'Status: active') printf '%s\n' active ;;
  'Status: inactive') printf '%s\n' inactive ;;
  *) exit 1 ;;
 esac
)
ufw_state=$(inspect_ufw) || {
 ufw_status_code=$?
 printf '%s\n' 'UFW_INSPECTION_FAILED: unable to determine the running firewall state' >&2
 exit "$ufw_status_code"
}
printf 'UFW: %s\n' "$ufw_state"
`

// InspectUFWRuntime is for network helpers running in systemd units with
// ProtectSystem=strict. Unlike "ufw status", it does not open UFW's CLI
// lock for writing. The management-side planner still inspects the full
// live and persistent policy through InspectUFWPolicy.
const InspectUFWRuntime = `ufw_state=absent
if command -v ufw >/dev/null || test -x /usr/sbin/ufw; then
 ufw_enabled=$(awk -F= '/^[[:space:]]*ENABLED[[:space:]]*=/ {gsub(/[[:space:]]/, "", $2);print $2}' /etc/ufw/ufw.conf)
 case "$ufw_enabled" in
  yes) ufw_state=active ;;
  no)
   ufw_live=$(iptables -S INPUT)
   if printf '%s\n' "$ufw_live" | grep -Eq ' -j ufw-(before|after)-'; then
    ufw_state=active
   else
    ufw_state=inactive
   fi ;;
  *) echo 'UFW_INSPECTION_FAILED: unable to determine configured runtime state' >&2; exit 1 ;;
 esac
fi
printf 'UFW: %s\n' "$ufw_state"
`

// RequireInactiveUFW protects installers that still use direct filter rules.
const RequireInactiveUFW = InspectUFW + `if test "$ufw_state" = active; then
 printf '%s\n' 'FIREWALL_CONFIGURATION_FAILED: active UFW requires compatible persistent VPN rules' >&2
 exit 1
fi
`

// RequireDirectMode uses a single-line command suitable for wg-quick
// boot hooks. The native direct rules are only compatible with absent or
// disabled UFW.
const RequireDirectMode = `if test -x /usr/sbin/ufw; then ufw_status=$(LC_ALL=C /usr/sbin/ufw status) || exit $?; case "$ufw_status" in "Status: inactive"*) ;; *) echo "AmneziaWG with active UFW requires a clean LazGate VPN installation" >&2; exit 1 ;; esac; fi`

const MissingNFTMessage = "UFW integration requires the nft command to inspect netfilter hooks"

// CheckStockUFWHooks is used before the listener-only installer appends a
// permission. Other layouts need an effective hook graph to be planned.
const CheckStockUFWHooks = `set -eu
state=$(systemctl show firewalld.service -p ActiveState --value)
case "$state" in
 inactive|failed) ;;
 *) printf '%s\n' 'UFW append unavailable: firewalld is active or transitioning' >&2; exit 1 ;;
esac
manage=$(awk -F= '/^[[:space:]]*MANAGE_BUILTINS[[:space:]]*=/ {gsub(/[[:space:]]/, "", $2);print $2}' /etc/default/ufw)
case "$manage" in no) ;; *)
 printf '%s\n' 'UFW integration requires MANAGE_BUILTINS=no to preserve VPN and cascade hooks' >&2
 exit 1 ;;
esac
packaged=$(dpkg-query -W -f='${Conffiles}' ufw)
for file in before.init after.init before.rules after.rules before6.rules after6.rules; do
 path="/etc/ufw/$file"
 if ! test -e "$path" && ! test -L "$path"; then
  case "$file" in *.init) continue ;; esac
 fi
 if ! test -L "$path"; then
  if cmp -s "/usr/share/ufw/iptables/$file" "$path" || cmp -s "/usr/share/ufw/$file" "$path"; then
   continue
  fi
 fi
 expected=$(printf '%s\n' "$packaged" | awk -v file="$path" '$1 == file && NF == 2 {print $2}')
 if test -n "$expected" && ! test -L "$path"; then
  actual=$(md5sum "$path")
  if test "${actual%% *}" = "$expected"; then continue; fi
 fi
 printf '%s\n' "UFW append unavailable: $path differs from the packaged filter hooks" >&2; exit 1
done
if ! command -v nft >/dev/null; then
 backend=$(iptables --version)
 case "$backend" in *nf_tables*)
  printf '%s\n' '` + MissingNFTMessage + `' >&2
  exit 1 ;;
 esac
else
 nft_rules=$(nft -j -t list ruleset)
 printf '%s\n' "$nft_rules" | python3 -c '
import json
import sys

priorities = {
    "filter": {"input": 0, "forward": 0, "output": 0},
    "nat": {"prerouting": -100, "input": 100, "output": -100, "postrouting": 100},
    "mangle": dict.fromkeys(("prerouting", "input", "forward", "output", "postrouting"), -150),
    "raw": dict.fromkeys(("prerouting", "output"), -300),
    "security": dict.fromkeys(("input", "forward", "output"), 50),
}
for item in json.load(sys.stdin)["nftables"]:
    table = item.get("table")
    if table is not None:
        if table.get("family") not in ("ip", "ip6") or table.get("name") not in priorities or table.get("flags"):
            sys.exit("UFW append unavailable: nonstandard nftables table " + str(table))
    chain = item.get("chain")
    if chain is None or "hook" not in chain:
        continue
    table = chain.get("table")
    hook = chain["hook"]
    kind = "nat" if table == "nat" else "route" if table == "mangle" and hook == "output" else "filter"
    priority = priorities.get(table, {}).get(hook)
    # iptables creates fixed base chains. Additional hooks can run even
    # when they are invisible to the iptables filter-chain traversal.
    if (chain.get("family") not in ("ip", "ip6") or priority is None
            or chain.get("name") != hook.upper() or chain.get("type") != kind
            or chain.get("prio") != priority):
        sys.exit("UFW append unavailable: nonstandard nftables base chain " + str(chain))
'
fi
`
