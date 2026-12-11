package firewall

import (
	"fmt"
	"net/netip"
	"strings"
)

const InspectNameservers = `set -eu
file=/etc/resolv.conf
if test "$(readlink -f "$file")" = /run/systemd/resolve/stub-resolv.conf; then
 file=/run/systemd/resolve/resolv.conf
fi
test -r "$file"
awk '$1 == "nameserver" { print $2 }' "$file"
`

// ResolverRequirements derives scoped UDP and TCP flows from the host resolver configuration.
func ResolverRequirements(raw string) ([]Requirement, error) {
	var out []Requirement
	var local bool
	for _, value := range strings.Fields(raw) {
		address, err := netip.ParseAddr(value)
		if err != nil {
			return nil, fmt.Errorf("не удалось определить адрес DNS для проверки UFW")
		}
		address = address.Unmap()
		if address.IsLoopback() {
			local = true
			continue
		}
		for _, protocol := range []Transport{UDP, TCP} {
			out = append(out, HostEgress(address, protocol, 53, "системный DNS-резолвер"))
		}
	}
	if len(out) == 0 && !local {
		return nil, fmt.Errorf("адреса системного DNS-резолвера не найдены")
	}
	if len(out) == 0 && local {
		return nil, fmt.Errorf("локальный DNS-резолвер: адреса его внешних серверов неизвестны")
	}
	return out, nil
}

func HostEgress(addr netip.Addr, transport Transport, port uint16, reason string) Requirement {
	family := IPv4
	if addr.Is6() {
		family = IPv6
	}
	var iface string
	if addr.Zone() != "" {
		iface = addr.Zone()
		addr = addr.WithZone("")
	}
	return Requirement{Flow: Flow{Direction: Outgoing, Family: family, Transport: transport, Port: port,
		Destination: netip.PrefixFrom(addr, addr.BitLen()), Output: iface}, Reason: reason}
}
