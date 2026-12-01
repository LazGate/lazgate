package native

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"

	parameters "laz/internal/common/protocol/amnezia/config"
	config "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
)

func InitialConfiguration(c model.AmneziaWGNodeConfig) (string, error) {
	if err := config.ValidateNodeConfig(c); err != nil {
		return "", err
	}
	pool, err := netip.ParsePrefix(c.ClientIPv4CIDR)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(&out, "[Interface]\nPrivateKey = %s\nHeaderProtectionKey = %s\nAddress = %s/%d\nListenPort = %d\nMTU = %d\n", c.ServerPrivateKey, c.HeaderProtectionKey, c.ServerIPv4, pool.Bits(), c.ListenPort, c.MTU)
	for _, item := range []struct {
		name  string
		value int
	}{{"Jc", c.JC}, {"Jmin", c.JMin}, {"Jmax", c.JMax}, {"S1", c.S1}, {"S2", c.S2}, {"S3", c.S3}, {"S4", c.S4}} {
		fmt.Fprintf(&out, "%s = %d\n", item.name, item.value)
	}
	for _, item := range []struct{ name, value string }{{"H1", c.H1}, {"H2", c.H2}, {"H3", c.H3}, {"H4", c.H4}, {"I1", c.I1}, {"I2", c.I2}, {"I3", c.I3}, {"I4", c.I4}, {"I5", c.I5}, {"ContentPaddingAddition", c.ContentPaddingAddition}, {"RandomTrailers", parameters.FormatBool(c.RandomTrailers)}, {"DisableCookies", parameters.FormatBool(c.DisableCookies)}} {
		if item.value != "" {
			fmt.Fprintf(&out, "%s = %s\n", item.name, item.value)
		}
	}
	var timings map[string]string
	if c.TimingsJSON != "" {
		if err = json.Unmarshal([]byte(c.TimingsJSON), &timings); err != nil {
			return "", err
		}
	}
	for _, name := range parameters.Timings {
		if value := timings[name]; value != "" {
			fmt.Fprintf(&out, "%s = %s\n", name, value)
		}
	}
	return out.String(), nil
}

func (d ConfigurationDocument) VerifyInitial(c model.AmneziaWGNodeConfig) error {
	raw, err := InitialConfiguration(c)
	if err != nil {
		return err
	}
	expected, err := DecodeConfiguration(raw)
	if err != nil {
		return err
	}
	for key, value := range expected.values {
		if d.values[key] != value {
			return fmt.Errorf("installed AWG configuration differs at %s", key)
		}
	}
	return nil
}
