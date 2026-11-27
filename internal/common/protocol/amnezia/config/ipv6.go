package awgconfig

import (
	"crypto/sha256"
	"fmt"
	"net/netip"

	"laz/internal/common/util"
)

// TunnelIPv6 gives each node a stable ULA /64 and maps its allocated IPv4
// addresses into distinct IPv6 hosts. No second address allocator is needed.
func TunnelIPv6(nodeID util.UUID, ipv4 string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(ipv4)
	if err != nil || !ip.Is4() || nodeID.IsZero() {
		return netip.Addr{}, fmt.Errorf("invalid IPv6 tunnel identity")
	}
	hash := sha256.Sum256([]byte(nodeID.String()))
	var bytes [16]byte
	bytes[0] = 0xfd
	copy(bytes[1:8], hash[:7])
	v4 := ip.As4()
	copy(bytes[12:], v4[:])
	return netip.AddrFrom16(bytes), nil
}
