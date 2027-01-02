package cascade

import (
	"fmt"
	contract "laz/internal/common/protocol/cascade"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"slices"
	"strings"
)

const tunnelConfigPath = "/etc/amnezia/amneziawg/lz-awg-out.conf"

var managedFiles = []string{
	"/etc/hysteria/config.yaml", "/etc/hysteria/lazgate-cascade-client.yaml", "/etc/systemd/system/hysteria-server.service.d/60-lazgate-cascade.conf",
	tunnelConfigPath, "/etc/lazgate-cascade/conf.json",
	"/etc/lazgate-amnezia-agent/cascade-routing.json", "/etc/lazgate-masque-agent/cascade-routing.json",
	"/etc/lazgate-cascade/awg0.conf", "/etc/lazgate-cascade/masque0.conf",
	"/etc/systemd/system/lazgate-cascade-routing.service",
	"/etc/systemd/system/awg-quick@awg0.service.d/60-lazgate-cascade.conf", "/etc/systemd/system/laz-masque.service.d/60-lazgate-cascade.conf",
	"/etc/systemd/system/lazgate-cascade-utils.service",
	"/etc/systemd/system/lazgate-cascade-utils.timer",
	restartDropInPath("lazgate-cascade-routing"),
	restartDropInPath("awg-quick@awg0"),
	restartDropInPath("laz-masque"), "/etc/shoes/config.yaml",
}

func restartDropInPath(service string) string {
	return "/etc/systemd/system/" + service + ".service.d/" + contract.RestartDropInName
}

func checkRestartDropIn(service, content string) string {
	path := restartDropInPath(service)
	quoted := util.ShellQuote(path)
	dir := util.ShellQuote(path[:strings.LastIndex(path, "/")])
	return "if test -L " + dir + " || test -L " + quoted +
		" || { test -e " + quoted + " && ! printf '%s' " + util.ShellQuote(content) + " | cmp -s - " + quoted +
		"; }; then echo 'Unrecognized cascade restart dependency' >&2; exit 1; fi\n"
}

func writeRestartDropIn(service, content string) string {
	return checkRestartDropIn(service, content) + writeFile(restartDropInPath(service), content)
}

const cascadeLock = "install -d -m 700 /etc/lazgate-cascade\n" + acquireCascadeLock
const acquireCascadeLock = "exec 9>/etc/lazgate-cascade/.lock\nflock -x 9\n"

// Taking a snapshot or checking an unused host must not claim a new
// /etc/lazgate-cascade directory before the installer records ownership.
const existingCascadeLock = "if test -d /etc/lazgate-cascade; then\n" + acquireCascadeLock + "fi\n"

func backupScript(p operations.CascadeUpdate, hy bool) string {
	b := "set -eu\numask 077\nbackup=" + util.ShellQuote(backupDir(p)) + "\ninstall -d -m 700 \"$backup\"\nif test -f \"$backup/ready\"; then exit 0; fi\n"
	if !hy {
		b += existingCascadeLock
	}
	for i, path := range managedFiles {
		if !ownsFile(p, hy, path) {
			continue
		}
		if path == tunnelConfigPath {
			// A later edit can extend the operation to cover another stage.
			// The shared tunnel backup always belongs to the first stage.
			b += fmt.Sprintf(`if ! test -f "$backup/awg-ready"; then
 if test -f %s; then cp -Pp %s "$backup/%d"; fi
 if ip link show lz-awg-out >/dev/null 2>&1; then
  test -f %s || { echo 'Existing lz-awg-out has no managed configuration' >&2; exit 1; }
  ip -o link show dev lz-awg-out | awk '{for (i=1;i<NF;i++) if ($i=="mtu") {print $(i+1); exit}}' > "$backup/awg-mtu"
  test -s "$backup/awg-mtu"
  awg show lz-awg-out fwmark > "$backup/awg-fwmark"
 fi
 touch "$backup/awg-ready"
fi
`, path, path, i, path)
			continue
		}
		b += fmt.Sprintf("if test -e %s || test -L %s; then cp -Pp %s \"$backup/%d\"; fi\n", util.ShellQuote(path), util.ShellQuote(path), util.ShellQuote(path), i)
	}
	if !hy {
		services := p.ActiveServices
		if services == nil {
			services = []string{"awg-quick@awg0", "laz-masque"}
		}
		b += "for service in " + strings.Join(services, " ") + "; do\n if systemctl is-active --quiet \"$service\"; then touch \"$backup/active-$service\"; fi\ndone\n"
	}
	return b + "touch \"$backup/ready\"\n"
}

func resumeSources(p operations.CascadeUpdate) string {
	return "flock -u 7\nfor service in awg-quick@awg0 laz-masque; do\n if test -f " + util.ShellQuote(backupDir(p)) + "/active-$service; then systemctl start \"$service\"; systemctl is-active --quiet \"$service\"; fi\ndone\n"
}

const linuxRoutingTeardown = `set -eu
for bin in iptables ip6tables; do
 for spec in 'PREROUTING LZC_IN' 'OUTPUT LZC_OUT'; do
  set -- $spec
  while $bin -w 10 -t mangle -C "$1" -j "$2" 2>/dev/null; do $bin -w 10 -t mangle -D "$1" -j "$2"; done
 done
 for spec in 'POSTROUTING -o LZC_MSS_OUT' 'FORWARD -i LZC_MSS_FWD' 'INPUT -i LZC_MSS_IN'; do
  set -- $spec
  while $bin -w 10 -t mangle -C "$1" "$2" lz-awg-out -j "$3" 2>/dev/null; do
   $bin -w 10 -t mangle -D "$1" "$2" lz-awg-out -j "$3"
  done
 done
 while $bin -w 10 -t nat -C POSTROUTING -o lz-awg-out -m mark --mark 0x20000000/0x20000000 -j MASQUERADE 2>/dev/null; do
  $bin -w 10 -t nat -D POSTROUTING -o lz-awg-out -m mark --mark 0x20000000/0x20000000 -j MASQUERADE
 done
 for chain in LZC_IN LZC_OUT LZC_TUNNEL LZC_S0 LZC_S1 LZC_MSS_OUT LZC_MSS_FWD LZC_MSS_IN; do $bin -w 10 -t mangle -F "$chain" 2>/dev/null || true; done
 for chain in LZC_IN LZC_OUT LZC_TUNNEL LZC_S0 LZC_S1 LZC_MSS_OUT LZC_MSS_FWD LZC_MSS_IN; do $bin -w 10 -t mangle -X "$chain" 2>/dev/null || true; done
done
for set in $(ipset list -name); do
 case "$set" in lzc_[46]_[01]_[0-9]*) ipset destroy "$set" ;; esac
done
for family in 4 6; do
 while ip -$family rule del priority 10123 fwmark 0x20000000/0x20000000 lookup 51823 2>/dev/null; do :; done
 ip -$family route del default dev lz-awg-out metric 10 table 51823 2>/dev/null || true
 ip -$family route del unreachable default metric 32760 table 51823 2>/dev/null || true
done
if test -e /etc/lazgate-cascade/` + contract.TransportOwnerFile + `; then
 /usr/local/bin/lazgate-cascade-utils --lock-fd 9 remove-transport
fi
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
	if path == "/etc/shoes/config.yaml" || p.Shoes {
		return p.Shoes && path == "/etc/shoes/config.yaml" && (p.UpdateTunnel || p.UpdateRouting)
	}
	if hy != strings.Contains(path, "hysteria") {
		return false
	}
	if path == tunnelConfigPath {
		return p.UpdateTunnel || p.UpdateRouting
	}
	tunnel := strings.Contains(path, "lazgate-cascade-client.yaml") || strings.Contains(path, "hysteria-server.service.d")
	return (tunnel && p.UpdateTunnel) || (!tunnel && p.UpdateRouting)
}

func restoreScript(p operations.CascadeUpdate, hy bool) string {
	b := "set -eu\nbackup=" + util.ShellQuote(backupDir(p)) + "\nif test -f \"$backup/restored\"; then exit 0; fi\ntest -f \"$backup/ready\"\n"
	if !p.UpdateTunnel && !p.UpdateRouting {
		return b + "touch \"$backup/restored\"\n"
	}
	if !hy {
		b += existingCascadeLock
	}
	if !hy && p.UpdateRouting {
		for i, path := range managedFiles {
			if path != contract.MasqueCascadeDropIn {
				continue
			}
			b += fmt.Sprintf(`if ! cmp -s "$backup/%d" %s && { test -f "$backup/%d" || test -f %s; }; then
 if systemctl is-active --quiet laz-masque; then systemctl stop laz-masque; fi
fi
`, i, util.ShellQuote(path), i, util.ShellQuote(path))
		}
	}
	if !hy && p.UpdateTunnel {
		// Stop a newly created tunnel while awg-quick can still read its file.
		b += fmt.Sprintf(`if ! test -f "$backup/%d" && test -f /etc/amnezia/amneziawg/lz-awg-out.conf; then
 systemctl disable --now awg-quick@lz-awg-out
 if ip link show lz-awg-out >/dev/null 2>&1; then
  awg-quick down /etc/amnezia/amneziawg/lz-awg-out.conf
 fi
 if ip link show lz-awg-out >/dev/null 2>&1; then echo 'New lz-awg-out remains active after rollback' >&2; exit 1; fi
fi
`, slices.Index(managedFiles, tunnelConfigPath))
	}
	for i, path := range managedFiles {
		if !ownsFile(p, hy, path) {
			continue
		}
		b += fmt.Sprintf("rm -f %s\nif test -e \"$backup/%d\" || test -L \"$backup/%d\"; then mkdir -p %s; cp -Pp \"$backup/%d\" %s; fi\n", util.ShellQuote(path), i, i, util.ShellQuote(path[:strings.LastIndex(path, "/")]), i, util.ShellQuote(path))
	}
	b += "systemctl daemon-reload\n"
	if p.Shoes {
		return b + "systemctl restart shoes.service\n" + checkShoes + "touch \"$backup/restored\"\n"
	}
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
fi
`
	}
	if p.UpdateTunnel || p.UpdateRouting {
		b += `if test -s "$backup/awg-mtu"; then
 previous_mtu=$(cat "$backup/awg-mtu")
 ip link set dev lz-awg-out mtu "$previous_mtu"
 actual_mtu=$(ip -o link show dev lz-awg-out | awk '{for (i=1;i<NF;i++) if ($i=="mtu") {print $(i+1); exit}}')
 test "$previous_mtu" = "$actual_mtu" || { echo 'Failed to restore lz-awg-out MTU' >&2; exit 1; }
 echo 'Restored and verified lz-awg-out MTU' "$actual_mtu"
fi
`
	}
	if p.UpdateTunnel || p.UpdateRouting {
		b += `if test -f /etc/lazgate-cascade/conf.json; then
 /usr/local/bin/lazgate-cascade-utils --lock-fd 9 restore /etc/lazgate-cascade/conf.json
 systemctl enable lazgate-cascade-routing.service
else
 if test -f /etc/lazgate-cascade/` + contract.TransportOwnerFile + ` ||
    iptables -w 10 -t mangle -S LZC_IN >/dev/null 2>&1 ||
    ip6tables -w 10 -t mangle -S LZC_IN >/dev/null 2>&1 ||
    iptables -w 10 -t mangle -S LZC_MSS_OUT >/dev/null 2>&1 ||
    ip6tables -w 10 -t mangle -S LZC_MSS_OUT >/dev/null 2>&1; then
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

// A running systemd process can still be waiting for its QUIC listener or certificate.
const checkShoes = `set -eu
for i in $(seq 1 15); do
 if systemctl is-active --quiet shoes.service && curl --unix-socket /run/shoes/management.sock --max-time 1 -fsS http://localhost/health >/dev/null 2>&1; then break; fi
 test "$i" -lt 15 || exit 1
 sleep 1
done
`
