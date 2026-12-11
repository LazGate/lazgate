package provisioning

import (
	"errors"
	"github.com/apernet/hysteria/extras/v2/obfs"
	"gopkg.in/yaml.v3"
	"net"
	"strings"
)

// Probe-only settings from the same configuration snapshot as the listener.
// The password stays in memory on the panel, outside the plan and journal.
type hysteriaProbeObfs struct {
	Type       string
	Salamander struct{ Password string }
	Gecko      struct {
		Password      string
		MinPacketSize int `yaml:"minPacketSize"`
		MaxPacketSize int `yaml:"maxPacketSize"`
	}
}

func parseHysteriaProbeObfs(raw string) (hysteriaProbeObfs, error) {
	var cfg struct{ Obfs hysteriaProbeObfs }
	if yaml.Unmarshal([]byte(raw), &cfg) != nil {
		return hysteriaProbeObfs{}, errors.New("invalid installed Hysteria obfuscation settings")
	}
	cfg.Obfs.Type = strings.ToLower(cfg.Obfs.Type)
	switch cfg.Obfs.Type {
	case "", "plain", "salamander", "gecko":
		return cfg.Obfs, nil
	default:
		return hysteriaProbeObfs{}, errors.New("unsupported installed Hysteria obfuscation type")
	}
}

func (o hysteriaProbeObfs) wrap(socket net.PacketConn) (net.PacketConn, error) {
	switch o.Type {
	case "", "plain":
		return socket, nil
	case "salamander":
		return obfs.WrapPacketConnSalamander(socket, []byte(o.Salamander.Password))
	case "gecko":
		return obfs.WrapPacketConnGecko(socket, obfs.GeckoOptions{Password: []byte(o.Gecko.Password), MinPacketSize: o.Gecko.MinPacketSize, MaxPacketSize: o.Gecko.MaxPacketSize})
	default:
		return nil, errors.New("unsupported Hysteria probe transport")
	}
}
