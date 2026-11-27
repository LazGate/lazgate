package subscriptions

import (
	"net/url"
	"strconv"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func URI(config model.Hysteria2NodeConfig, connectionID util.UUID, password string, title string) string {
	values := url.Values{}
	values.Set("sni", config.EndpointHost)
	values.Set("insecure", "0")
	if config.ObfsEnabled {
		values.Set("obfs", config.ObfsType)
		values.Set("obfs-password", config.ObfsPassword)
	}
	return "hy2://" + url.QueryEscape(connectionID.String()+":"+password) + "@" + config.EndpointHost + ":" + strconv.Itoa(config.EndpointPort) + "/?" + values.Encode() + "#" + url.QueryEscape(title)
}

func NewIssuedConfig(config model.Hysteria2NodeConfig, connectionID util.UUID, password string, title string) model.IssuedConfig {
	return model.IssuedConfig{
		ConnectionID: connectionID,
		Kind:         model.ConfigHy2URI,
		Slug:         "hy2",
		Name:         title,
		Client:       "happ",
		ContentType:  "text/plain; charset=utf-8",
		Config:       URI(config, connectionID, password, title),
	}
}
