package subscriptions

import (
	"laz/internal/common/domainname"
	"net"
	"net/url"
	"strconv"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func URI(config model.Hysteria2NodeConfig, connectionID util.UUID, password string, title string) (string, error) {
	host, err := domainname.Host(config.EndpointHost)
	if err != nil || config.EndpointPort < 1 || config.EndpointPort > 65535 {
		return "", CompatibilityError("Invalid Hysteria endpoint")
	}
	values := url.Values{}
	values.Set("sni", host)
	values.Set("insecure", "0")
	if config.ObfsEnabled {
		values.Set("obfs", config.ObfsType)
		values.Set("obfs-password", config.ObfsPassword)
	}
	u := url.URL{Scheme: "hy2", User: url.User(connectionID.String() + ":" + password), Host: net.JoinHostPort(host, strconv.Itoa(config.EndpointPort)), Path: "/", RawQuery: values.Encode(), Fragment: title}
	return u.String(), nil
}
