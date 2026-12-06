#!/bin/sh
set -eu

# Run inside the disposable Linux VM after recreating its client namespace.
# The endpoint must already respond through the VPN and have a route back
# to the client's underlay source.
if [ "$#" -ne 7 ]; then
    echo "Usage: $0 FAMILY NAMESPACE VPN_IF UNDERLAY_IF UNDERLAY_GATEWAY TARGET_IP TARGET_PORT" >&2
    exit 2
fi

family=$1 namespace=$2 vpn=$3 underlay=$4 gateway=$5 address=$6 port=$7
case "$family" in
    4) prefix="$address/32"; url="http://$address:$port/"; rules=iptables-save ;;
    6) prefix="$address/128"; url="http://[$address]:$port/"; rules=ip6tables-save ;;
    *) exit 2 ;;
esac

probe() {
    ip netns exec "$namespace" curl --noproxy '*' --fail --silent --show-error \
        --max-time 4 --output /dev/null "$url"
}

drops() {
    "$rules" -c -t filter | awk -F '[][ :]' '
        /^:FORWARD DROP \[[0-9]+:[0-9]+\]$/ { print $5; seen = 1 }
        END { if (!seen) exit 1 }
    '
}

restore_vpn() {
    ip -"$family" -n "$namespace" route replace "$prefix" dev "$vpn"
}

boot_id=$(cat /proc/sys/kernel/random/boot_id)
probe
printf 'boot=%s IPv%s VPN path reachable\n' "$boot_id" "$family"
before=$(drops)
trap restore_vpn EXIT
ip -"$family" -n "$namespace" route replace "$prefix" via "$gateway" dev "$underlay"
status=0
probe || status=$?
if [ "$status" -ne 28 ]; then
    printf 'IPv%s underlay probe returned curl status %s (expected timeout)\n' "$family" "$status" >&2
    exit 1
fi
after=$(drops)
if [ "$after" -le "$before" ]; then
    printf 'IPv%s timed out with no increase in FORWARD DROP packets (%s -> %s)\n' "$family" "$before" "$after" >&2
    exit 1
fi
printf 'boot=%s IPv%s unrelated forward blocked (FORWARD DROP packets %s -> %s)\n' \
    "$boot_id" "$family" "$before" "$after"
restore_vpn
trap - EXIT
probe
