package subscriptions

import (
	"laz/internal/server/common/model"
)

func Hysteria(node model.Node, c model.Hysteria2NodeConfig, sources []model.Hysteria2ConfigSource) []model.IssuedConfig {
	var issued []model.IssuedConfig
	for _, source := range sources {
		issued = append(issued, NewIssuedConfig(c, source.ConnectionID, source.Password, ConfigName(node, source.Name)))
	}
	return issued
}
