package preflight

import (
	"errors"
	"net/netip"

	"laz/internal/common/protocol/shoes/config"
)

// During installation, automatic HTTPS is checked only after probing Caddy.
// On edits the persisted LocalHTTP binding identifies a shared web server.
func ShoesPorts(v config.Settings, editing bool) []Port {
	ports := []Port{{Protocol: "udp", Number: int(v.Port), Field: "endpoint_port"}}
	if v.Web == nil {
		return ports
	}
	switch v.Web.Mode {
	case "auto":
		if editing && v.LocalHTTP == "" {
			ports = append(ports, Port{Protocol: "tcp", Number: 443})
		}
	case "manual":
		for _, item := range []struct{ addr, field string }{{v.Web.HTTP, "settings.masquerade.listen_http"}, {v.Web.HTTPS, "settings.masquerade.listen_https"}} {
			if ap, err := netip.ParseAddrPort(item.addr); err == nil && ap.Port() != 80 {
				ports = append(ports, Port{Protocol: "tcp", Number: int(ap.Port()), Field: item.field})
			}
		}
	}
	return ports
}

func ShoesPort(v config.Settings, field string, port int) (config.Settings, error) {
	if port < 1 || port > 65535 {
		return v, errors.New("invalid listener port")
	}
	if field == "endpoint_port" {
		v.Port = uint16(port)
	} else {
		if v.Web == nil || v.Web.Mode != "manual" {
			return v, errors.New("fixed website port")
		}
		web := *v.Web
		var bind *string
		switch field {
		case "settings.masquerade.listen_http":
			bind = &web.HTTP
		case "settings.masquerade.listen_https":
			bind = &web.HTTPS
		default:
			return v, errors.New("unknown listener")
		}
		ap, err := netip.ParseAddrPort(*bind)
		if err != nil {
			return v, err
		}
		*bind = netip.AddrPortFrom(ap.Addr(), uint16(port)).String()
		v.Web = &web
	}
	return v, v.Validate()
}
