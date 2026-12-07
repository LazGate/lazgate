package cascade

import (
	"fmt"
	contract "laz/internal/common/protocol/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"strings"
)

var managedFiles = []string{
	"/etc/hysteria/config.yaml", "/etc/hysteria/lazgate-cascade-client.yaml", "/etc/systemd/system/hysteria-server.service.d/60-lazgate-cascade.conf",
	"/etc/amnezia/amneziawg/lz-awg-out.conf", "/etc/lazgate-cascade/conf.json",
	"/etc/lazgate-amnezia-agent/cascade-routing.json", "/etc/lazgate-masque-agent/cascade-routing.json",
	"/etc/lazgate-cascade/awg0.conf", "/etc/lazgate-cascade/masque0.conf",
	"/etc/systemd/system/lazgate-cascade-routing.service",
	"/etc/systemd/system/awg-quick@awg0.service.d/60-lazgate-cascade.conf", "/etc/systemd/system/laz-masque.service.d/60-lazgate-cascade.conf",
	"/etc/systemd/system/lazgate-cascade-utils.service",
	"/etc/systemd/system/lazgate-cascade-utils.timer",
}

const cascadeLock = "install -d -m 700 /etc/lazgate-cascade\nexec 9>/etc/lazgate-cascade/.lock\nflock -x 9\n"

func backupScript(p operations.CascadeUpdate, hy bool) string {
	b := "set -eu\numask 077\nbackup=" + provisioning.ShellQuote(backupDir(p)) + "\ninstall -d -m 700 \"$backup\"\nif test -f \"$backup/ready\"; then exit 0; fi\n"
	if !hy {
		b += cascadeLock
	}
	for i, path := range managedFiles {
		if !ownsFile(p, hy, path) {
			continue
		}
		b += fmt.Sprintf("if test -e %s || test -L %s; then cp -Pp %s \"$backup/%d\"; fi\n", provisioning.ShellQuote(path), provisioning.ShellQuote(path), provisioning.ShellQuote(path), i)
	}
	if !hy {
		if p.UpdateTunnel {
			b += `if ip link show lz-awg-out >/dev/null 2>&1; then
 awg show lz-awg-out fwmark > "$backup/awg-fwmark"
fi
`
		}
		services := p.ActiveServices
		if services == nil {
			services = []string{"awg-quick@awg0", "laz-masque"}
		}
		b += "for service in " + strings.Join(services, " ") + "; do\n if systemctl is-active --quiet \"$service\"; then touch \"$backup/active-$service\"; fi\ndone\n"
	}
	return b + "touch \"$backup/ready\"\n"
}

func resumeSources(p operations.CascadeUpdate) string {
	return "flock -u 7\nfor service in awg-quick@awg0 laz-masque; do\n if test -f " + provisioning.ShellQuote(backupDir(p)) + "/active-$service; then systemctl start \"$service\"; systemctl is-active --quiet \"$service\"; fi\ndone\n"
}

const linuxRoutingTeardown = `set -eu
if test -e /etc/lazgate-cascade/` + contract.TransportOwnerFile + `; then
 /usr/local/bin/lazgate-cascade-utils --lock-fd 9 remove-transport
fi
for bin in iptables ip6tables; do
 for spec in 'PREROUTING LZC_IN' 'OUTPUT LZC_OUT'; do
  set -- $spec
  while $bin -w 10 -t mangle -C "$1" -j "$2" 2>/dev/null; do $bin -w 10 -t mangle -D "$1" -j "$2"; done
 done
 while $bin -w 10 -t nat -C POSTROUTING -o lz-awg-out -m mark --mark 0x20000000/0x20000000 -j MASQUERADE 2>/dev/null; do
  $bin -w 10 -t nat -D POSTROUTING -o lz-awg-out -m mark --mark 0x20000000/0x20000000 -j MASQUERADE
 done
 for chain in LZC_IN LZC_OUT LZC_TUNNEL LZC_S0 LZC_S1; do $bin -w 10 -t mangle -F "$chain" 2>/dev/null || true; done
 for chain in LZC_IN LZC_OUT LZC_TUNNEL LZC_S0 LZC_S1; do $bin -w 10 -t mangle -X "$chain" 2>/dev/null || true; done
done
for set in $(ipset list -name); do
 case "$set" in lzc_[46]_[01]_[0-9]*) ipset destroy "$set" ;; esac
done
for family in 4 6; do
 while ip -$family rule del priority 10123 fwmark 0x20000000/0x20000000 lookup 51823 2>/dev/null; do :; done
 ip -$family route del default dev lz-awg-out metric 10 table 51823 2>/dev/null || true
 ip -$family route del unreachable default metric 32760 table 51823 2>/dev/null || true
done
systemctl disable --now lazgate-cascade-routing.service 2>/dev/null || true
systemctl disable --now lazgate-cascade-utils.timer 2>/dev/null || true
systemctl disable --now lazgate-cascade-utils.service 2>/dev/null || true
rm -f /var/lib/lazgate-cascade/geoip-update.json
`

// The runtime can install guards before recording transport rule ownership.
const linuxGuardTeardown = `for bin in iptables ip6tables; do
 command -v "$bin" >/dev/null || continue
 filter_rules=$("$bin" -w 10 -t filter -S)
 for spec in 'FORWARD LZC_GUARD_IN' 'OUTPUT LZC_GUARD_OUT'; do
  set -- $spec
  if ! printf '%s\n' "$filter_rules" | grep -Fxq -- "-N $2"; then continue; fi
  while "$bin" -w 10 -t filter -C "$1" -j "$2" 2>/dev/null; do
   "$bin" -w 10 -t filter -D "$1" -j "$2"
  done
  "$bin" -w 10 -t filter -F "$2"
  "$bin" -w 10 -t filter -X "$2"
 done
done
`

const linuxTeardown = linuxRoutingTeardown + linuxGuardTeardown

func ownsFile(p operations.CascadeUpdate, hy bool, path string) bool {
	if hy != strings.Contains(path, "hysteria") {
		return false
	}
	tunnel := path == "/etc/amnezia/amneziawg/lz-awg-out.conf" || strings.Contains(path, "lazgate-cascade-client.yaml") || strings.Contains(path, "hysteria-server.service.d")
	return (tunnel && p.UpdateTunnel) || (!tunnel && p.UpdateRouting)
}

func restoreScript(p operations.CascadeUpdate, hy bool) string {
	b := "set -eu\nbackup=" + provisioning.ShellQuote(backupDir(p)) + "\nif test -f \"$backup/restored\"; then exit 0; fi\ntest -f \"$backup/ready\"\n"
	if !p.UpdateTunnel && !p.UpdateRouting {
		return b + "touch \"$backup/restored\"\n"
	}
	if !hy {
		b += cascadeLock
	}
	if !hy && p.UpdateRouting {
		for i, path := range managedFiles {
			if path != contract.MasqueCascadeDropIn {
				continue
			}
			b += fmt.Sprintf(`if ! cmp -s "$backup/%d" %s && { test -f "$backup/%d" || test -f %s; }; then
 if systemctl is-active --quiet laz-masque; then systemctl stop laz-masque; fi
fi
`, i, provisioning.ShellQuote(path), i, provisioning.ShellQuote(path))
		}
	}
	for i, path := range managedFiles {
		if !ownsFile(p, hy, path) {
			continue
		}
		b += fmt.Sprintf("rm -f %s\nif test -e \"$backup/%d\" || test -L \"$backup/%d\"; then mkdir -p %s; cp -Pp \"$backup/%d\" %s; fi\n", provisioning.ShellQuote(path), i, i, provisioning.ShellQuote(path[:strings.LastIndex(path, "/")]), i, provisioning.ShellQuote(path))
	}
	b += "systemctl daemon-reload\n"
	if hy {
		return b + "systemctl restart hysteria-server\nsystemctl is-active --quiet hysteria-server\ntouch \"$backup/restored\"\n"
	}
	if p.UpdateTunnel {
		b += "if test -f /etc/amnezia/amneziawg/lz-awg-out.conf; then\n" + syncTunnelScript + `if test -s "$backup/awg-fwmark"; then
 previous_mark=$(cat "$backup/awg-fwmark")
 awg set lz-awg-out fwmark "$previous_mark"
 actual=$(awg show lz-awg-out fwmark)
 test "$previous_mark" = "$actual" || { echo 'Failed to restore Amnezia FwMark' >&2; exit 1; }
 echo 'Restored lz-awg-out FwMark' "$actual"
fi
else
systemctl disable --now awg-quick@lz-awg-out
fi
`
	}
	if p.UpdateRouting {
		b += `if test -f /etc/lazgate-cascade/conf.json; then
 /usr/local/bin/lazgate-cascade-utils --lock-fd 9 apply /etc/lazgate-cascade/conf.json
 systemctl enable lazgate-cascade-routing.service
else
 if test -f /etc/lazgate-cascade/` + contract.TransportOwnerFile + `; then
` + linuxRoutingTeardown + " fi\n" + linuxGuardTeardown + "fi\n"
	}
	return b + "flock -u 9\nif test -f /etc/systemd/system/lazgate-cascade-utils.service; then systemctl enable lazgate-cascade-utils.service; systemctl restart --no-block lazgate-cascade-utils.service; else systemctl disable --now lazgate-cascade-utils.timer 2>/dev/null || true; systemctl stop lazgate-cascade-utils.service 2>/dev/null || true; fi\n" + resumeSources(p) + "touch \"$backup/restored\"\n"
}

const geoIPUnit = `[Unit]
Description=LazGate cascade country database updates
Wants=network-online.target
After=network-online.target lazgate-cascade-routing.service
[Service]
Type=oneshot
ExecStart=/usr/local/bin/lazgate-cascade-utils refresh
TimeoutStartSec=10min
Restart=on-failure
RestartSec=60
UMask=0077
[Install]
WantedBy=multi-user.target
`

const routingUnit = `[Unit]
Description=LazGate shared Amnezia cascade routing
Requires=awg-quick@lz-awg-out.service
After=network-online.target awg-quick@lz-awg-out.service
Before=awg-quick@awg0.service laz-masque.service
[Service]
Type=oneshot
ExecStart=/usr/local/bin/lazgate-cascade-utils apply /etc/lazgate-cascade/conf.json
RemainAfterExit=yes
[Install]
WantedBy=multi-user.target
`

// Add snapshots only for previously untouched resources. The original ready
// marker and captured configuration remain unchanged, including absent files.
func extendedBackupScript(p operations.CascadeUpdate, hy bool, tunnel bool) string {
	p.UpdateTunnel, p.UpdateRouting = tunnel, !tunnel
	suffix := "routing"
	if tunnel {
		suffix = "tunnel"
	}
	return strings.ReplaceAll(backupScript(p, hy), "$backup/ready", "$backup/ready-edit-"+suffix)
}
