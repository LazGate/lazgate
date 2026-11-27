package subscriptions

import (
	"fmt"
	"net/netip"

	"go4.org/netipx"

	"laz/internal/server/common/model"
)

func Amnezia(config model.AmneziaWGNodeConfig, materials []model.AmneziaWGConnectionMaterial) ([]model.IssuedConfig, error) {
	invalid := func(message string) ([]model.IssuedConfig, error) { return nil, fmt.Errorf("%s", message) }
	server, _ := netip.ParseAddr(config.ServerIPv4)
	network, _ := netip.ParsePrefix(config.ClientIPv4CIDR)
	addressRange := netipx.RangeOfPrefix(network)
	var issued []model.IssuedConfig
	for _, material := range materials {
		address, err := netip.ParseAddr(material.AssignedIPv4)
		if err != nil || !network.Contains(address) || address == server || address == addressRange.From() || address == addressRange.To() {
			return invalid("Новая подсеть или адрес сервера конфликтует с выданными адресами клиентов")
		}
		conf, err := RenderClientConf(config, material)
		if err != nil {
			return invalid(err.Error())
		}
		issued = append(issued, model.IssuedConfig{ConnectionID: material.ConnectionID, Config: conf})
	}
	return issued, nil
}
