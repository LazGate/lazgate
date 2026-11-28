package subscriptions

import (
	"errors"
	"net/netip"

	"go4.org/netipx"

	"laz/internal/server/common/model"
)

func ValidateAmneziaAddresses(config model.AmneziaWGNodeConfig, materials []model.AmneziaWGConnectionMaterial) error {
	server, _ := netip.ParseAddr(config.ServerIPv4)
	network, _ := netip.ParsePrefix(config.ClientIPv4CIDR)
	addressRange := netipx.RangeOfPrefix(network)
	for _, material := range materials {
		address, err := netip.ParseAddr(material.AssignedIPv4)
		if err != nil || !network.Contains(address) || address == server || address == addressRange.From() || address == addressRange.To() {
			return errors.New("The new subnet or server address conflicts with assigned client addresses")
		}
	}
	return nil
}
