package hysteriasettings

import (
	"errors"
	"net"
	"strconv"

	"gopkg.in/yaml.v3"

	"laz/internal/common/domainname"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// CascadeClient is the complete outgoing client configuration. Both planning
// and application use this renderer so new fields cannot bypass change detection.
func CascadeClient(c model.Hysteria2NodeConfig, id util.UUID, m model.Hysteria2ConnectionMaterial) (string, error) {
	if c.EndpointHost == "" || m.Password == "" {
		return "", errors.New("exit connection configuration is incomplete")
	}
	host, err := domainname.Host(c.EndpointHost)
	if err != nil {
		return "", err
	}
	settings, err := Settings(c)
	if err != nil {
		return "", err
	}
	// The embedded client accepts only the client-side subset of server QUIC.
	// In particular maxIncomingStreams, bandwidth and keepalive are not inherited.
	q := settings.QUIC
	client := map[string]any{
		"server": net.JoinHostPort(host, strconv.Itoa(c.EndpointPort)),
		"auth":   id.String() + ":" + m.Password,
		"lazy":   false,
		"tls":    map[string]any{"sni": host},
		"quic": map[string]any{
			"initStreamReceiveWindow": q.InitStreamReceiveWindow,
			"maxStreamReceiveWindow":  q.MaxStreamReceiveWindow,
			"initConnReceiveWindow":   q.InitConnReceiveWindow,
			"maxConnReceiveWindow":    q.MaxConnReceiveWindow,
			"maxIdleTimeout":          q.MaxIdleTimeout,
			"disablePathMTUDiscovery": q.DisablePathMTUDiscovery,
		},
		"congestion": map[string]any{
			"type":       settings.Congestion.Type,
			"bbrProfile": settings.Congestion.BBRProfile,
		},
	}
	if c.ObfsEnabled {
		typ := c.ObfsType
		if typ == "" {
			typ = "salamander"
		}
		client["obfs"] = map[string]any{"type": typ, typ: map[string]any{"password": c.ObfsPassword}}
	}
	raw, err := yaml.Marshal(client)
	return string(raw), err
}
