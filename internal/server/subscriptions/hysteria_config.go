package subscriptions

import (
	"net"
	"net/url"
	"strconv"
	"strings"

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
	u := url.URL{Scheme: "hy2", User: url.User(connectionID.String() + ":" + password), Host: net.JoinHostPort(strings.Trim(config.EndpointHost, "[]"), strconv.Itoa(config.EndpointPort)), Path: "/", RawQuery: values.Encode(), Fragment: title}
	return u.String()
}
