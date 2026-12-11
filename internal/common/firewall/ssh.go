package firewall

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// ManagementSSHFlow scopes access to the peer, local address and port reported by sshd.
func ManagementSSHFlow(connection string) (Flow, error) {
	fields := strings.Fields(connection)
	if len(fields) != 4 {
		return Flow{}, fmt.Errorf("sshd не вернул адреса и порты управляющего подключения")
	}
	source, sourceErr := netip.ParseAddr(fields[0])
	destination, destinationErr := netip.ParseAddr(fields[2])
	sourcePort, sourcePortErr := strconv.ParseUint(fields[1], 10, 16)
	port, portErr := strconv.ParseUint(fields[3], 10, 16)
	if sourceErr != nil || destinationErr != nil || sourcePortErr != nil || portErr != nil || sourcePort == 0 || port == 0 {
		return Flow{}, fmt.Errorf("некорректные адреса или порты управляющего SSH-подключения")
	}
	source = source.Unmap().WithZone("")
	destination = destination.Unmap().WithZone("")
	if source.Is6() != destination.Is6() {
		return Flow{}, fmt.Errorf("семейства адресов управляющего SSH-подключения не совпадают")
	}
	family := IPv4
	if destination.Is6() {
		family = IPv6
	}
	return Flow{
		Family: family, Direction: Incoming, Transport: TCP, Port: uint16(port),
		Source: netip.PrefixFrom(source, source.BitLen()), Destination: netip.PrefixFrom(destination, destination.BitLen()),
	}, nil
}
