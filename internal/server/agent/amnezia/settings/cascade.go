package amneziasettings

import (
	"bytes"
	"errors"
	"fmt"

	"gopkg.in/ini.v1"

	contract "laz/internal/common/protocol/cascade"
	"laz/internal/server/common/model"
	"laz/internal/server/subscriptions"
)

// CascadeClient reuses the ordinary protocol renderer, including all AWG 3.1
// fields. Only host routing differs: no resolver changes and no automatic routes.
func CascadeClient(config model.AmneziaWGNodeConfig, material model.AmneziaWGConnectionMaterial) (string, error) {
	config.ClientRouteAllowedIPs = "0.0.0.0/0, ::/0"
	raw, err := subscriptions.RenderClientConf(config, material)
	if err != nil {
		return "", err
	}
	f, err := ini.Load([]byte(raw))
	if err != nil {
		return "", err
	}
	iface, err := f.GetSection("Interface")
	if err != nil {
		return "", err
	}
	if len(f.Sections()) != 3 {
		return "", errors.New("unexpected AWG client sections")
	}
	iface.Key("MTU").Comment = contract.ExitMTUComment + iface.Key("MTU").String()
	iface.DeleteKey("DNS")
	if _, err = iface.NewKey("Table", "off"); err != nil {
		return "", err
	}
	iface.Key("FwMark").SetValue(fmt.Sprintf("%#x", contract.TransportMark))
	peer, err := f.GetSection("Peer")
	if err != nil {
		return "", err
	}
	peer.Key("AllowedIPs").SetValue("0.0.0.0/0, ::/0")
	var out bytes.Buffer
	if _, err = f.WriteTo(&out); err != nil {
		return "", err
	}
	return out.String(), nil
}
